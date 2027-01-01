package execution

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/capacity"
	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/sandbox"
	"github.com/eoisa/isa-harness/internal/workset"
)

// Exercise PostgreSQL check-ins and revocation while finished results
// wait for admission. This test reserves permits directly. It cannot
// contribute to a capacity measurement.
func TestGradeBacklog(t *testing.T) {
	db := os.Getenv("ISA_DATABASE_URL")
	if db == "" || os.Getenv("ISA_GRADE_BACKLOG") != "yes" || testing.Short() {
		t.Skip("use make grade-backlog")
	}
	const workers = 96
	const total = 512_000
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	s, err := core.Open(ctx, db)
	must(err)
	defer s.Pool.Close()
	raw, err := os.ReadFile("../../web/public/private-policy.ndjson")
	must(err)
	expanded := strings.NewReplacer(`"jobs":16`, `"jobs":96`, `"cases":4096`, `"cases":512000`, `"range":[1,4]`, `"range":[1,20]`).Replace(string(raw))
	set, err := workset.Parse(strings.NewReader(expanded))
	must(err)
	if set.Manifest().Jobs != workers {
		t.Fatal("different job count")
	}
	digest, err := sandbox.PolicyDigest()
	must(err)
	runner, err := sandbox.OpenEvaluator(ctx, config.Evaluator{Engine: workset.PolicyEngine, Digest: digest})
	must(err)
	defer runner.Close()
	for _, pause := range []bool{false, true} {
		label := "complete"
		if pause {
			label = "pause"
		}
		t.Run(label, func(t *testing.T) {
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			p := core.Principal{Scope: core.Scope{Tenant: core.ID("returns"), Space: "product"}, User: "owner"}
			must(s.Provision(ctx, p.Scope, core.Workspace{ID: p.Space, Name: "Example", Budget: 5_000_000, MaxWorkers: workers}, []core.Member{{ID: p.User, Name: "Example owner", Role: "admin"}}))
			var mid string
			must(s.Write(ctx, p, func(tx *core.Tx) error {
				source, err := tx.ImportCorpus(set)
				if err != nil {
					return err
				}
				r, err := tx.Create(core.NewMission{Mode: core.Evaluation, Binding: "test-profile", Goal: "Check access", Snapshot: source.ID, Evaluator: digest, EvaluationEngine: workset.PolicyEngine, MatrixID: set.Manifest().Digest, MatrixLimits: workset.MatrixLimits{Cases: total, JobSeconds: 60, WorkerSeconds: workers * 60}})
				mid = r.ID
				return err
			}))
			var request string
			must(s.Write(ctx, p, func(tx *core.Tx) error {
				r, err := tx.CommandMission(mid, core.Control{Action: "scale", Revision: 1, Generation: 1, Proposed: workers, OptIn: true, Text: "Bounded result queue test"})
				request = r.ID
				return err
			}))
			must(s.Write(ctx, p, func(tx *core.Tx) error {
				d, err := tx.Detail(mid)
				if err != nil {
					return err
				}
				if len(d.Decisions) != 1 || d.Decisions[0].ID != request {
					return core.ErrInvalid
				}
				_, err = tx.Respond(request, core.Response{Accept: true, Digest: d.Decisions[0].Digest})
				return err
			}))
			// Bracket each real check before admitGrade can wait for a permit.
			var elapsed sync.Map
			runCheck := func(ctx context.Context, j core.Job, approve core.DispatchGate) core.Outcome {
				start := time.Now()
				out := runner.Run(ctx, j, approve)
				elapsed.Store(j.Task.ID, time.Since(start))
				return out
			}
			e := Engine{Store: s, Slots: workers, Scopes: []core.Scope{p.Scope}, Dispatch: runCheck, Pricing: func(_ core.Scope, m core.Mission, x core.Task) (core.Quote, error) { return m.CorpusQuote(x) }}
			queue := func() int {
				e.grades.mu.Lock()
				defer e.grades.mu.Unlock()
				if l := e.grades.lanes[p.Scope]; l != nil {
					return l.entrants - submittingGrades
				}
				return -submittingGrades
			}
			var held []func()
			for range submittingGrades {
				held = append(held, e.grades.acquire(ctx, p.Scope))
			}
			release := func() {
				for _, done := range held {
					done()
				}
				held = nil
			}
			run, stop := context.WithCancel(ctx)
			done := make(chan struct{})
			go func() { defer close(done); e.Run(run) }()
			defer func() { stop(); release(); <-done }()
			until := func(reason string, limit time.Duration, check func() bool) {
				t.Helper()
				end := time.Now().Add(limit)
				for !check() {
					if time.Now().After(end) || ctx.Err() != nil {
						t.Fatalf("%s, waiting %d", reason, queue())
					}
					time.Sleep(50 * time.Millisecond)
				}
			}
			until("completion queue did not fill", 30*time.Second, func() bool { return queue() == workers })
			deadlines := func() map[string]time.Time {
				values := map[string]time.Time{}
				must(s.View(ctx, p, func(tx *core.Tx) error {
					m, err := tx.Mission(mid)
					if err != nil {
						return err
					}
					after := ""
					for {
						page, err := tx.Tasks(m, after, "running")
						if err != nil {
							return err
						}
						for _, x := range page.Items {
							if x.Pack != nil {
								values[x.ID] = x.Until
							}
						}
						if page.Next == "" {
							break
						}
						after = page.Next
					}
					return nil
				}))
				return values
			}
			// With every worker in the queue, take a database reading before
			// the mandatory hold. The exported spans use this clock too.
			var fullAt time.Time
			must(s.View(ctx, p, func(tx *core.Tx) error { fullAt = tx.Now; return nil }))
			before := deadlines()
			if len(before) != workers {
				t.Fatalf("expected %d live results, got %d", workers, len(before))
			}
			snapshot := func() core.Detail {
				var d core.Detail
				must(s.View(ctx, p, func(tx *core.Tx) error { var err error; d, err = tx.Detail(mid); return err }))
				return d
			}
			if pause {
				start := time.Now()
				must(s.Write(ctx, p, func(tx *core.Tx) error {
					_, err := tx.CommandMission(mid, core.Control{Action: "pause"})
					return err
				}))
				until("revoked work still waiting", 6*time.Second, func() bool {
					if queue() != 0 {
						return false
					}
					var r core.Recall
					must(s.View(ctx, p, func(tx *core.Tx) error { var err error; r, err = tx.Recall(mid, 0, ""); return err }))
					return r.Assigned == workers && r.Returned == workers && r.UnknownBills == 0 && r.AtRisk == 0 && r.UnknownEffects == 0
				})
				rev := snapshot()
				if rev.Mission.State != "paused" || rev.Counts.Leased != 0 || rev.Mission.Tally != nil && rev.Mission.Tally.Jobs != 0 {
					t.Fatal("late acceptance", rev.Counts, rev.Mission.State)
				}
				t.Logf("Pause removed %d queued checks in %s without releasing submission permits", workers, time.Since(start))
				return
			}
			start := time.Now()
			until("lease check missing", 24*time.Second, func() bool {
				if time.Since(start) < 8*time.Second {
					return false
				}
				live := deadlines()
				for id, at := range before {
					if !live[id].After(at) {
						return false
					}
				}
				return true
			})
			waited := time.Since(start)
			if pending := snapshot().Mission.Tally; waited < 8*time.Second || pending != nil && pending.Jobs != 0 || queue() != workers {
				t.Fatal("premature grade")
			}
			release()
			until("no terminal receipt", 30*time.Second, func() bool { return snapshot().Mission.Terminal() })
			d := snapshot()
			if d.Mission.State != "delivered" || d.Mission.Tally == nil || d.Mission.Tally.Jobs != workers || d.Mission.Tally.Passed != total ||
				d.Mission.Spent != 0 || d.Mission.Held != 0 || d.Counts.Leased != 0 || d.Mission.MatrixRetries != 0 {
				t.Fatal("incorrect settlement", d.Mission.State, d.Mission.Tally)
			}
			n, long := 0, 0
			var longest, latest time.Duration
			full := fullAt.Sub(d.Mission.Created)
			must(s.View(ctx, p, func(tx *core.Tx) error {
				after := ""
				for {
					page, err := tx.Intervals(d.Mission, after)
					if err != nil {
						return err
					}
					for _, job := range page.Items {
						for _, attempt := range job.Attempts {
							for _, span := range attempt.Spans {
								v, ok := elapsed.Load(job.ID)
								if !ok || !beforeGradeWait(span, v.(time.Duration), full) {
									t.Fatalf("span %+v includes time outside check (duration %v, full queue at %v)", span, v, full)
								}
								dur := time.Duration(span.EndNS - span.StartNS)
								longest = max(longest, dur)
								latest = max(latest, time.Duration(span.EndNS-*span.UncertaintyNS))
								if dur >= waited/2 {
									long++
								}
								n++
							}
						}
					}
					if page.Next == "" {
						return nil
					}
					after = page.Next
				}
			}))
			if n < 1 {
				t.Fatal("no execution record to audit")
			}
			t.Logf("%d grades held for %v, %d intervals. Longest %v, %d at least half the hold. Latest credited end %v, full queue %v", workers, waited, n, longest, long, latest, full)
		})
	}
}

// The raw duration must fit within the measured dispatch. Capacity
// accounting also removes the clock guard from both ends of a span.
func beforeGradeWait(span capacity.Span, dispatch, full time.Duration) bool {
	return span.Evidence == "test_progress" && span.StartNS >= 0 && span.EndNS > span.StartNS &&
		span.UncertaintyNS != nil && *span.UncertaintyNS >= 0 && *span.UncertaintyNS < (span.EndNS-span.StartNS+1)/2 &&
		span.EndNS-span.StartNS <= int64(dispatch) && span.EndNS-*span.UncertaintyNS <= int64(full)
}

func TestGradeWaitEdges(t *testing.T) {
	guard := int64(time.Millisecond)
	span := capacity.Span{Evidence: "test_progress", StartNS: int64(time.Second), EndNS: int64(7 * time.Second), UncertaintyNS: &guard}
	if !beforeGradeWait(span, 6*time.Second, 7*time.Second-time.Millisecond) {
		t.Fatal("valid long check")
	}
	if beforeGradeWait(span, 6*time.Second-1, 7*time.Second) {
		t.Fatal("longer than dispatch")
	}
	span.StartNS += int64(time.Second)
	span.EndNS += int64(time.Second)
	if beforeGradeWait(span, 6*time.Second, 7*time.Second) {
		t.Fatal("shifted into queue wait")
	}
	span.StartNS = span.EndNS - int64(2*time.Millisecond)
	if beforeGradeWait(span, 6*time.Second, 8*time.Second) {
		t.Fatal("no credited work after guards")
	}
}
