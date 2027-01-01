package core

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/capacity"
)

func reviewFixture(t *testing.T, threshold, jobs, reported, accountSlots int, budget int64) (*Store, Principal, string, Pricing) {
	t.Helper()
	d := deployment()
	q := Quote{Account: "pilot", Provider: "test/model", MaxCost: 10, Tokens: 32, RequestsPerMinute: 1000, TokensPerMinute: 100000, Concurrent: accountSlots}
	d.Prices = map[string]Quote{"lead": q, "analyst": q}
	s := install(t, database(t), d, false)
	p := Principal{d.Scope, "admin"}
	price := func(_ Scope, _ Mission, x Task) (Quote, error) { return d.Prices[x.Role], nil }
	if reported != 0 {
		if err := s.ReportWorker(t.Context(), p.Scope, reported, 0); err != nil {
			t.Fatal(err)
		}
	}
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		r, err := tx.Create(NewMission{Mode: Connected, Binding: d.Binding, Goal: "Compare invite policies", Budget: budget, Deliverable: "report", Measurement: &capacity.Request{Target: 25000, After: 10, Seconds: 1800}, ReviewSlots: threshold, ReviewLarge: threshold > 1000})
		id = r.ID
		return err
	})
	lead, err := s.Claim(t.Context(), p.Scope, price)
	if err != nil {
		t.Fatal(err)
	}
	var team []Assignment
	for i := range jobs {
		team = append(team, Assignment{Name: fmt.Sprintf("worker %d", i), Role: "analyst", Goal: fmt.Sprintf("Inspect case %d", i)})
	}
	complete(t, s, lead, Action{Kind: "fork", Team: team}, 0)
	workers, err := s.ClaimBatch(t.Context(), p.Scope, price, 32)
	if err != nil || len(workers) != 16 {
		t.Fatal("initial cap", err, len(workers))
	}
	return s, p, id, price
}

func idleReview(t *testing.T, s *Store, p Principal, price Pricing) {
	t.Helper()
	_, err := s.Claim(t.Context(), p.Scope, price)
	if !errors.Is(err, ErrIdle) {
		t.Errorf("unapproved dispatch: %v", err)
	}
}

func TestScaleReviewGuard(t *testing.T) {
	for _, test := range []struct {
		name                         string
		target, jobs, reported, rate int
		limit                        int64
	}{
		{"not enabled", 0, 40, 64, 100, 2000},
		{"not enough work", 24, 23, 64, 100, 2000},
		{"account", 24, 40, 64, 23, 2000},
		{"budget", 24, 40, 64, 100, 239},
		{"no reports", 24, 40, 0, 100, 2000},
		{"reported slots", 24, 40, 23, 100, 2000},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, p, id, price := reviewFixture(t, test.target, test.jobs, test.reported, test.rate, test.limit)
			idleReview(t, s, p, price)
			d := inspect(t, s, p, id)
			if len(d.Decisions) != 0 || d.Mission.Slots != 16 || d.Counts.Leased != 16 || d.Mission.Held != 160 {
				t.Fatal("spurious review or changed ceiling", d.Decisions, d.Mission.Slots, d.Counts)
			}
		})
	}
}

func TestScaleReviewDecision(t *testing.T) {
	for _, outcome := range []string{"accept", "decline", "pause", "expire", "cancel", "other"} {
		t.Run(outcome, func(t *testing.T) {
			s, p, id, price := reviewFixture(t, 24, 40, 48, 100, 2000)
			var wg sync.WaitGroup
			for range 8 {
				wg.Go(func() { idleReview(t, s, p, price) })
			}
			wg.Wait()
			d := inspect(t, s, p, id)
			if len(d.Decisions) != 1 || d.Mission.Slots != 16 || d.Mission.Held != 160 || d.Counts.Leased != 16 {
				t.Fatal("duplicate or silent authority", d.Decisions, d.Mission.Slots)
			}
			a := d.Decisions[0]
			if a.Requester != "ensemble-system" || a.Proposed != 24 || a.ReviewThrough != 24 || a.State != "pending" || a.Forecast == nil || a.Forecast.Leased != 16 || a.Forecast.Fits != 8 || a.Forecast.Reserve != 80 || d.Mission.ScaleReview.Pending != a.ID {
				t.Fatalf("terms %+v", a)
			}
			respond := func(p Principal, digest string, approve bool, elapsed time.Duration) error {
				return s.Write(t.Context(), p, func(tx *Tx) error {
					tx.Now = tx.Now.Add(elapsed)
					_, err := tx.Respond(a.ID, Response{Accept: approve, Digest: digest})
					return err
				})
			}
			if !errors.Is(respond(Principal{p.Scope, "security"}, a.Digest, true, 0), ErrDenied) || !errors.Is(respond(p, "wrong", true, 0), ErrConflict) {
				t.Fatal("bad authority or digest")
			}
			switch outcome {
			case "accept":
				if err := respond(p, a.Digest, true, 0); err != nil {
					t.Fatal(err)
				}
				next, err := s.ClaimBatch(t.Context(), p.Scope, price, 32)
				if err != nil || len(next) != 8 {
					t.Fatal("wrong increment", len(next), err)
				}
				after := inspect(t, s, p, id)
				if err := s.View(t.Context(), p, func(tx *Tx) error {
					result, err := tx.PlannedActivity(after.Mission)
					if err != nil {
						return err
					}
					if result.Summary.Window.Plan != *d.Mission.Measurement || result.Summary.Window.Target != 25000 {
						t.Fatal("scale approval moved the window")
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
				if after.Counts.Leased != 24 || after.Mission.Held != 240 || after.Mission.Budget != 2000 || after.Mission.ScaleReview != nil {
					t.Fatal("wrong settlement", after.Mission)
				}
			case "decline":
				if err := respond(p, a.Digest, false, 0); err != nil {
					t.Fatal(err)
				}
				idleReview(t, s, p, price)
			case "expire":
				if !errors.Is(respond(p, a.Digest, true, 16*time.Minute), ErrConflict) {
					t.Fatal("expired decision")
				}
				mustWrite(t, s, p, func(tx *Tx) error {
					tx.Actor = Member{ID: "ensemble-system", Role: "system"}
					tx.Now = tx.Now.Add(16 * time.Minute)
					tx.considerScale(d.Mission)
					return tx.failure
				})
				if len(inspect(t, s, p, id).Decisions) != 1 {
					t.Fatal("renewed an expired decision")
				}
				return
			case "pause":
				runCommand(t, s, p, id, Control{Action: "pause"})
			case "cancel":
				runCommand(t, s, p, id, Control{Action: "end_scale_reviews"})
			case "other":
				runCommand(t, s, p, id, Control{Action: "budget", Text: "Authorize more exact checks", Proposed: 2500})
				for _, other := range inspect(t, s, p, id).Decisions {
					if other.Kind == "budget" {
						mustWrite(t, s, p, func(tx *Tx) error {
							_, err := tx.Respond(other.ID, Response{Accept: true, Digest: other.Digest})
							return err
						})
					}
				}
			}
			if !errors.Is(respond(p, a.Digest, true, 0), ErrConflict) {
				t.Fatal("replayed decision")
			}
			last := inspect(t, s, p, id)
			if last.Mission.ScaleReview != nil || slices.ContainsFunc(last.Decisions, func(x Decision) bool { return x.State == "pending" }) || outcome != "accept" && last.Mission.Slots != 16 {
				t.Fatal("changed authority", last.Mission.Slots, last.Decisions)
			}
		})
	}
}

func TestScaleReviewOptIn(t *testing.T) {
	d := deployment()
	s := install(t, database(t), d, false)
	for _, c := range []struct {
		user   string
		review int
		opt    bool
		model  string
		want   error
	}{
		{"member", 24, false, "", ErrDenied}, {"admin", 24, true, "", ErrDenied}, {"admin", 16, false, "", ErrLimit},
		{"admin", 1001, false, "", ErrDenied}, {"admin", 2001, true, "", ErrLimit}, {"admin", 24, false, DeviceModel, ErrDenied},
		{"admin", 1800, true, "", nil},
	} {
		err := s.Write(t.Context(), Principal{d.Scope, c.user}, func(tx *Tx) error {
			r, err := tx.Create(NewMission{Goal: "Inventory all files", Budget: 100, ReviewSlots: c.review, ReviewLarge: c.opt, LocalModel: c.model, Binding: "test"})
			if err == nil {
				m, err := tx.Mission(r.ID)
				if err != nil || m.Slots != 16 || m.ScaleReview.Through != c.review {
					t.Fatal(m, err)
				}
			}
			return err
		})
		if !errors.Is(err, c.want) {
			t.Errorf("%+v got %v", c, err)
		}
	}
}

func TestScaleReviewBands(t *testing.T) {
	if os.Getenv("ENSEMBLE_SCALE_TEST") != "yes" {
		t.Skip("use make review-bands")
	}
	ctx := t.Context()
	d := deployment()
	d.Policy.MaxWorkers = 35000
	d.Policy.Budget = 100 * Micro
	d.Digest = fingerprint(d)
	s := install(t, database(t), d, false)
	p := Principal{d.Scope, "admin"}
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		r, err := tx.Create(NewMission{Goal: "Price independent test groups", ReviewSlots: 35000, ReviewLarge: true, Budget: Micro})
		id = r.ID
		return err
	})
	seedTree(t, s, p, id, "ready")
	// Only the queue and capacity inputs are synthetic. Request, approve,
	// admit and stop through the same operations as the running service.
	for i := range 70 {
		worker := *s
		worker.instance = fmt.Sprintf("review-report-%d", i)
		if err := worker.ReportWorker(ctx, p.Scope, 500, 0); err != nil {
			t.Fatal(err)
		}
	}
	began := time.Now()
	current := 16
	taken := 0
	price := func(Scope, Mission, Task) (Quote, error) { return Quote{Provider: "local/drill"}, nil }
	for _, next := range []int{100, 1000, 5000, 10000, 25000, 35000, 0} {
		for taken < current {
			jobs, err := s.ClaimBatch(ctx, p.Scope, price, MaxBatch)
			if err != nil || len(jobs) == 0 || taken+len(jobs) > current {
				t.Fatal("wrong admission", taken, len(jobs), current, err)
			}
			taken += len(jobs)
		}
		idleReview(t, s, p, price)
		var m Mission
		var counts Counts
		var reviews []Decision
		if err := s.View(ctx, p, func(tx *Tx) error {
			var err error
			m, err = tx.Mission(id)
			counts = tx.counts(m)
			reviews = list[Decision](tx, `SELECT data FROM ensemble.decisions WHERE mission=$1 AND data->>'state'='pending'`, id)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if counts.Leased != current || m.Slots != current || m.Held+m.Spent != 0 {
			t.Fatal(counts, current, m.Slots)
		}
		if next == 0 {
			if m.ScaleReview != nil || len(reviews) != 0 {
				t.Fatal("extra proposals", m.ScaleReview, reviews)
			}
			break
		}
		if len(reviews) != 1 {
			t.Fatal("wrong pending count", next, len(reviews), m.ScaleReview)
		}
		a := reviews[0]
		if a.Proposed != int64(next) || a.Forecast == nil || a.Forecast.Fits != next-current || a.ReviewThrough != 35000 {
			t.Fatal("wrong band", a)
		}
		t.Logf("%d synthetic leases · a separate owner decision for %d (+%d fit)", current, next, a.Forecast.Fits)
		mustWrite(t, s, p, func(tx *Tx) error { _, err := tx.Respond(a.ID, Response{Accept: true, Digest: a.Digest}); return err })
		current = next
	}
	t.Log("35,000 synthetic admissions through six proposals in", time.Since(began))
	runCommand(t, s, p, id, Control{Action: "stop"})
	after := inspect(t, s, p, id)
	if after.Mission.State != "cancelled" || after.Counts.Leased != 0 || len(after.Decisions) != 6 {
		t.Fatal("failed stop", after.Counts)
	}
}
