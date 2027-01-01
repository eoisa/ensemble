package execution

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/observed"
	"github.com/eoisa/isa-harness/internal/sandbox"
	"github.com/eoisa/isa-harness/internal/workset"
)

// Exercise real preflight, settlement and re-admission. Hold the workspace
// writer across a scheduled heartbeat. In the exhaustion trial, combine
// an injected read timeout with a separate blocked renewal.
func TestMatrixHostRecovery(t *testing.T) {
	module, db := os.Getenv("ISA_TEST_INVITE_MODULE"), os.Getenv("ISA_DATABASE_URL")
	if module == "" || db == "" || testing.Short() {
		t.Skip("make checker")
	}
	wasm, err := os.ReadFile(module)
	if err != nil {
		t.Fatal(err)
	}
	runner, err := sandbox.OpenEvaluator(t.Context(), config.Evaluator{Module: module, Digest: core.Digest(wasm)})
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	f, err := os.Open("../../web/public/invitation-matrix.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	set, err := workset.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	s, err := core.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Pool.Close()
	for _, tc := range []struct {
		name    string
		exhaust bool
	}{{"recover", false}, {"exhaust", true}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
			defer cancel()
			p := core.Principal{Scope: core.Scope{Tenant: core.ID("flight"), Space: "product"}, User: "owner"}
			if err := s.Provision(ctx, p.Scope, core.Workspace{ID: p.Space, Name: "Example", Budget: 5_000_000, MaxWorkers: 32}, []core.Member{{ID: p.User, Name: "Owner", Role: "admin"}}); err != nil {
				t.Fatal(err)
			}
			var mid string
			if err := s.Write(ctx, p, func(tx *core.Tx) error {
				src, err := tx.ImportCorpus(set)
				if err != nil {
					return err
				}
				r, err := tx.Create(core.NewMission{Mode: core.Evaluation, Binding: "test-profile", Goal: "Evaluate every invitation", Evaluator: runner.Digest(), Snapshot: src.ID, MatrixID: set.Manifest().Digest, MatrixLimits: workset.MatrixLimits{Cases: 1536, JobSeconds: 30, WorkerSeconds: 150}})
				mid = r.ID
				return err
			}); err != nil {
				t.Fatal(err)
			}

			var first, restart core.Job
			e := Engine{Store: s, Pricing: func(_ core.Scope, m core.Mission, x core.Task) (core.Quote, error) { return m.CorpusQuote(x) }}
			e.Dispatch = func(call context.Context, j core.Job, approve core.DispatchGate) core.Outcome {
				if j.Task.Pack == nil || first.Task.ID != "" && first.Task.ID != j.Task.ID {
					return runner.Run(call, j, approve)
				}
				retry := first.Task.ID != ""
				if retry {
					if restart.Task.ID != "" || j.Task.Epoch != first.Task.Epoch+1 || j.Task.Attempt == first.Task.Attempt || *j.Task.Pack != *first.Task.Pack || j.Mission.MatrixRetries != 1 || j.Task.Failures != 1 {
						t.Fatal("unexpected restart", j.Task.Epoch, j.Mission.MatrixRetries, j.Task.Failures)
					}
					if err := s.Renew(ctx, first); !errors.Is(err, core.ErrStale) {
						t.Fatal("old attempt renewed", err)
					}
					restart = j
					if !tc.exhaust {
						began := time.Now()
						out := runner.Run(call, j, approve)
						if out.Grade == nil {
							t.Fatalf("replacement failed: %s", out.Failure)
						}
						observeReplacement(t, call, s, p, j, began)
						return out
					}
				} else {
					first = j
				}
				if !tc.exhaust {
					return runner.Run(call, j, func(r *core.ModelRequest) error {
						if err := approve(r); err != nil {
							return err
						}
						return stallHeartbeat(t, ctx, call, s, p)
					})
				}
				current, stop := context.WithCancelCause(call)
				defer stop(nil)
				out := runner.Run(current, j, func(r *core.ModelRequest) error {
					if err := approve(r); err != nil {
						return err
					}
					reason := observed.ErrControlTimeout
					if retry {
						reason = s.Write(ctx, p, func(*core.Tx) error { return e.persist(current, j, nil, nil) })
						if reason != observed.ErrRenewalTimeout {
							t.Errorf("renewal returned %T %v", reason, reason)
						}
					}
					stop(reason)
					return nil
				})
				if out.Retryable == retry || out.Failure == "" || out.Grade != nil || !out.Tests[0].Empty() {
					t.Fatalf("invalid interrupted outcome %+v", out)
				}
				return out
			}
			var d core.Detail
			for {
				err := e.Step(ctx, p.Scope)
				if err != nil && !errors.Is(err, core.ErrIdle) {
					t.Fatal(err)
				}
				if err := s.View(ctx, p, func(tx *core.Tx) error {
					var read error
					d, read = tx.Detail(mid)
					return read
				}); err != nil {
					t.Fatal(err)
				}
				if d.Mission.State != "running" {
					break
				}
				if errors.Is(err, core.ErrIdle) {
					time.Sleep(50 * time.Millisecond)
				}
			}
			m := d.Mission
			if restart.Task.ID == "" || m.MatrixRetries != 1 || m.Partial != nil || m.Held != 0 || m.Spent != 0 || d.Counts.Leased != 0 || len(d.Effects) != 0 {
				t.Fatal(m.State, m.MatrixRetries, d.Counts, m.Partial)
			}
			if tc.exhaust {
				if m.State != "blocked" || d.Counts.Accepted > 3 {
					t.Fatal(m.State, m.Tally, d.Counts)
				}
				if err := e.Step(ctx, p.Scope); !errors.Is(err, core.ErrIdle) {
					t.Fatal("allowed more work", err)
				}
				// A blocked mission may still be reviewed. The owner ends it
				// before exporting intervals, which require a terminal state.
				if err := s.Write(ctx, p, func(tx *core.Tx) error {
					if _, err := tx.CommandMission(mid, core.Control{Action: "stop"}); err != nil {
						return err
					}
					current, err := tx.Mission(mid)
					if current.State != "cancelled" || current.MatrixRetries != 1 {
						return core.ErrInvalid
					}
					m = current
					return err
				}); err != nil {
					t.Fatal(err)
				}
				t.Log("Blocked after exhausting one retry. Owner stopped the mission for inspection.")
			} else {
				want := workset.Tally{Jobs: 4, Passing: 1, Cases: 1536, Passed: 1506}
				if m.State != "delivered" || m.Tally == nil || *m.Tally != want || d.Counts.Accepted != 5 {
					t.Fatal(m.State, m.Tally, d.Counts)
				}
			}
			checkRecoveryLedger(t, ctx, s, p, m, first, restart, tc.exhaust)
		})
	}
}

func checkRecoveryLedger(t *testing.T, ctx context.Context, s *core.Store, p core.Principal, m core.Mission, first, restart core.Job, exhaust bool) {
	t.Helper()
	if err := s.View(ctx, p, func(tx *core.Tx) error {
		a, err := tx.Activity(m)
		if err != nil {
			return err
		}
		page, err := tx.Intervals(m, "")
		if err != nil {
			return err
		}
		var total workset.Tally
		found := false
		for _, item := range page.Items {
			if item.Job == nil {
				continue
			}
			if item.Job.Number == first.Task.Pack.Number {
				found = true
				if exhaust {
					if item.Job.Passed != nil || item.Job.Attempt != "" || len(item.Attempts) != 0 {
						t.Fatal("interruption credited", item)
					}
					continue
				}
				if item.Job.Passed == nil || item.Job.Attempt != restart.Task.Attempt || item.Job.Generation != restart.Task.Epoch {
					t.Fatal("wrong grade identity", item.Job)
				}
			}
			if item.Job.Passed == nil {
				if len(item.Attempts) != 0 || item.Job.Attempt != "" {
					t.Fatal("unfinished job credited", item)
				}
				continue
			}
			if item.Job.Attempt == first.Task.Attempt {
				t.Fatal("wrong attempt", item.Job)
			}
			total.Add(workset.Grade{Entry: item.Job.Entry, Passed: *item.Job.Passed}.Tally())
		}
		if !found || total.Jobs == 0 && m.Tally != nil || total.Jobs > 0 && (m.Tally == nil || *m.Tally != total) {
			t.Fatal("grade discrepancy", found, total, m.Tally)
		}
		if a.Summary.Coverage == nil || a.Summary.Coverage.Finished != total || a.Summary.Coverage.Complete == exhaust || a.Settled != 3+total.Jobs || a.Recorded > total.Jobs {
			t.Fatalf("unexpected accounting %+v", a)
		}
		t.Logf("%s, %d settled attempts, %d accepted grades, %d of %d cases passed, one replacement", m.State, a.Settled, total.Jobs, total.Passed, total.Cases)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func stallHeartbeat(t *testing.T, ctx, call context.Context, s *core.Store, p core.Principal) error {
	t.Helper()
	// Start halfway to the ten-second heartbeat to stay well inside
	// PostgreSQL's fifteen-second idle transaction limit.
	time.Sleep(core.Lease / 6)
	return s.Write(ctx, p, func(*core.Tx) error {
		select {
		case <-call.Done():
			if context.Cause(call) != observed.ErrRenewalTimeout {
				t.Errorf("scheduled renewal stopped for %v", context.Cause(call))
			}
			return nil
		case <-time.After(13 * time.Second):
			return errors.New("scheduled renewal did not interrupt the checker")
		}
	})
}

// Withhold the replacement's completed grade from the engine. A real
// checker page should be visible before the ordinary ten-second renewal.
// The rest of the test verifies settlement clears this provisional count.
func observeReplacement(t *testing.T, call context.Context, s *core.Store, p core.Principal, j core.Job, start time.Time) {
	t.Helper()
	until := start.Add(core.Lease / 3)
	ctx, cancel := context.WithDeadline(call, until)
	defer cancel()
	poll := time.NewTicker(100 * time.Millisecond)
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatal("no early progress for replacement", ctx.Err())
		case <-poll.C:
			var found bool
			if err := s.View(ctx, p, func(tx *core.Tx) error {
				m, err := tx.Mission(j.Mission.ID)
				if err != nil || m.Partial == nil {
					return err
				}
				pace, err := tx.MatrixPace(m)
				if err != nil {
					return err
				}
				prior := 0
				if j.Mission.Tally != nil {
					prior = j.Mission.Tally.Jobs
				}
				if m.Partial.Jobs != 1 || !j.Task.Pack.PageBoundary(m.Partial.Cases) ||
					pace.Reported != m.Partial.Cases || pace.Unexpired != 1 || pace.NoPage != 0 ||
					pace.Graded != prior || !reflect.DeepEqual(m.Tally, j.Mission.Tally) {
					return errors.New("replacement progress or grading mismatch")
				}
				current, err := tx.Tasks(m, "", "running")
				if err != nil {
					return err
				}
				if len(current.Items) != 1 {
					return errors.New("expected only the replacement to be running")
				}
				x := current.Items[0]
				if x.ID != j.Task.ID || x.Attempt != j.Task.Attempt || x.Epoch != j.Task.Epoch ||
					x.Partial != m.Partial.Cases || x.Tally != nil {
					return errors.New("replacement task or checkpoint mismatch")
				}
				found = true
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if found {
				t.Logf("replacement progress visible after %v, accepted grades unchanged", time.Since(start))
				return
			}
		}
	}
}
