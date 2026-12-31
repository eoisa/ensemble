package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

func stopRecord(t *testing.T, s *Store, p Principal, id string, generation int, after string) Recall {
	t.Helper()
	var got Recall
	err := s.View(t.Context(), p, func(tx *Tx) error {
		var err error
		got, err = tx.Recall(id, generation, after)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestRecallLedger(t *testing.T) {
	a, b := database(t), database(t)
	p := seed(t, a)
	other := seed(t, a)
	ctx := t.Context()
	id := forkMany(t, a, p, 500, "analyst", "researcher", "analyst")
	denied := func(who Principal, generation int, after string, want error) {
		t.Helper()
		err := a.View(ctx, who, func(tx *Tx) error { _, err := tx.Recall(id, generation, after); return err })
		if !errors.Is(err, want) {
			t.Fatalf("got %v want %v", err, want)
		}
	}
	denied(p, 0, "", ErrMissing)
	jobs, err := a.ClaimBatch(ctx, p.Scope, quote(40), 3)
	if err != nil || len(jobs) != 3 {
		t.Fatal(err, len(jobs))
	}
	if err = a.ReturnRecalled(ctx, jobs); !errors.Is(err, ErrStale) {
		t.Fatal("no stop", err)
	}
	// A member cannot inspect another owner's record. A named security
	// operator can stop and inspect, even if a different replica handled it.
	zoe := Principal{p.Scope, "zoe"}
	runCommand(t, b, zoe, id, Control{Action: "pause"})
	denied(Principal{p.Scope, "sam"}, 0, "", ErrDenied)
	denied(other, 0, "", ErrMissing)
	denied(p, 1, "", ErrMissing)
	denied(p, 2, ID("attempt"), ErrMissing)
	denied(p, 0, jobs[0].Task.Attempt, ErrInvalid)
	r := stopRecord(t, a, zoe, id, 0, "")
	if r.Generation != 2 || r.Revision != 1 || r.State != "paused" || r.Mission != id || r.Actor != "zoe" || r.Assigned != 3 || r.Returned != 0 || r.LastReturn != nil || r.Maximum != 0 || r.UnknownBills != 3 || r.AtRisk != 120 || r.LastResolution != nil || r.StartedAt.After(r.LockedAt) || r.LockedAt.After(r.FencedAt) || len(r.Work.Items) != 3 {
		t.Fatalf("initial receipt: %+v", r)
	}
	if err = b.ReturnRecalled(ctx, jobs); !errors.Is(err, ErrStale) {
		t.Fatal("another process acknowledged my work", err)
	}
	forged := slices.Clone(jobs)
	forged[1].Task.Goal = "Different input"
	if err = a.ReturnRecalled(ctx, forged); !errors.Is(err, ErrStale) {
		t.Fatal("edited batch", err)
	}
	if err = a.ReturnRecalled(ctx, []Job{jobs[0], jobs[0]}); !errors.Is(err, ErrInvalid) {
		t.Fatal("duplicate", err)
	}
	if err = b.Complete(ctx, jobs[1], Outcome{Charge: 3}); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	if got := stopRecord(t, a, p, id, 2, ""); got.Returned != 0 || got.AtRisk != 120 {
		t.Fatal("forged return recorded", got)
	}
	if err = a.Complete(ctx, jobs[0], Outcome{Uncertain: true}); err != nil {
		t.Fatal(err)
	}
	late := Outcome{Charge: 12, Action: Action{Kind: "report", Text: "Must never be accepted"}}
	if err = a.Complete(ctx, jobs[1], late); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	r = stopRecord(t, b, p, id, 2, "")
	if r.Returned != 2 || r.AtRisk != 80 || r.UnknownBills != 2 || r.LastReturn == nil || r.LastReturn.Before(r.FencedAt) || r.LastResolution == nil || r.Maximum != 0 {
		t.Fatal(r)
	}
	before := *r.LastReturn
	mustWrite(t, b, p, func(tx *Tx) error { _, err := tx.ReconcileExpense(jobs[2].Task.Attempt, "accept maximum"); return err })
	r = stopRecord(t, b, p, id, 0, "")
	if r.Returned != 2 || r.Maximum != 1 || r.UnknownBills != 1 || r.AtRisk != 40 || !r.LastReturn.Equal(before) {
		t.Fatal("accounting was mistaken for a worker return", r)
	}
	runCommand(t, a, p, id, Control{Action: "stop"})
	second := stopRecord(t, a, p, id, 0, "")
	if second.Previous != 2 || second.Assigned != 0 || second.State != "cancelled" || second.UnknownBills != 1 || second.EarlierMissing != 1 {
		t.Fatal(second)
	}
	if err = a.ReturnRecalled(ctx, jobs); err != nil {
		t.Fatal(err)
	}
	final := stopRecord(t, a, p, id, 2, "")
	if final.Returned != 3 || final.Maximum != 1 || final.AtRisk != 40 || final.UnknownBills != 1 {
		t.Fatal(final)
	}
	if err = a.ReturnRecalled(ctx, jobs); err != nil {
		t.Fatal(err)
	}
	if err = a.Complete(ctx, jobs[2], late); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	if got := stopRecord(t, b, p, id, 2, ""); !got.LastReturn.Equal(*final.LastReturn) || !got.LastResolution.Equal(*final.LastResolution) || got.AtRisk != 40 {
		t.Fatal("revised receipt", got)
	}
	if d := inspect(t, b, p, id); d.Mission.Spent != 52 || d.Mission.Held != 40 || d.Counts.Accepted != 0 {
		t.Fatal("late result changed mission")
	}
}

func TestRecallPages(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := forkMany(t, s, p, 500, "coordinator", "coordinator")
	approveWorkers(t, s, p, id, 100)
	a, b := take(t, s, p, 0), take(t, s, p, 0)
	for n, j := range []Job{a, b} {
		team := make([]Assignment, 34)
		for i := range team {
			team[i] = Assignment{fmt.Sprintf("analyst-%d-%d", n, i), "analyst", "Check records"}
		}
		complete(t, s, j, Action{Kind: "fork", Team: team}, 0)
	}
	var jobs []Job
	for len(jobs) < 68 {
		next, err := s.ClaimBatch(t.Context(), p.Scope, func(Scope, Mission, Task) (Quote, error) { return Quote{Provider: "local/tool"}, nil }, MaxBatch)
		if err != nil || len(next) == 0 {
			t.Fatal(err)
		}
		jobs = append(jobs, next...)
	}
	runCommand(t, s, p, id, Control{Action: "pause"})
	r := stopRecord(t, s, p, id, 0, "")
	if r.Assigned != 68 || r.Returned != 0 || r.UnknownBills != 0 || len(r.Work.Items) != 64 || r.Work.Next == "" {
		t.Fatal("first page", r.Assigned, r.Returned, r.UnknownBills, len(r.Work.Items))
	}
	if err := s.View(t.Context(), p, func(tx *Tx) error { _, err := tx.ReturnPage(id, r.Generation, ""); return err }); err != ErrConflict {
		t.Fatal("exported incomplete stop", err)
	}
	runCommand(t, s, p, id, Control{Action: "resume"})
	replacement := take(t, s, p, 0)
	runCommand(t, s, p, id, Control{Action: "pause"})
	// A forged item at the far end of a multi-page batch must fail
	// atomically. No attempt from the intervening generation is covered.
	forged := slices.Clone(jobs)
	forged[len(forged)-1].Task.Goal = "Not the issued task"
	if err := s.ReturnRecalled(t.Context(), forged); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	if got := stopRecord(t, s, p, id, r.Generation, ""); got.Returned != 0 {
		t.Fatal(got.Returned)
	}
	if err := s.ReturnRecalled(t.Context(), make([]Job, MaxReturnBatch+1)); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	other := database(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := other.run(ctx, Principal{Scope: p.Scope}, txReturn, func(tx *Tx) error {
		a, b := p.Scope.writerLane()
		var exclusive bool
		if err := s.Pool.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock($1::int,$2::int)", a, b).Scan(&exclusive); err != nil || exclusive {
			t.Fatal("exclusive writer bypass", err)
		}
		return s.ReturnRecalled(ctx, jobs)
	}); err != nil {
		t.Fatal("independent return could not complete", err)
	}
	firstAll := stopRecord(t, s, p, id, r.Generation, "")
	if firstAll.Returned != len(jobs) || firstAll.LastReturn == nil {
		t.Fatal("missing initial returns")
	}
	for part := range slices.Chunk(jobs, MaxBatch) {
		if err := s.ReturnRecalled(t.Context(), part); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		all, err := tx.ReturnPage(id, r.Generation, "")
		if err == nil && (all.Generation != r.Generation || len(all.Work.Items) != 68 || all.Work.Next != "" || all.Returned != 68) {
			t.Fatal("wrong return batch", all.Generation, len(all.Work.Items))
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	last := stopRecord(t, s, p, id, r.Generation, r.Work.Next)
	if last.Returned != 68 || last.LastReturn == nil || !last.LastReturn.Equal(*firstAll.LastReturn) || last.Work.Next != "" || len(last.Work.Items) != 4 {
		t.Fatal(last)
	}
	for _, x := range last.Work.Items {
		if x.Attempt <= r.Work.Next || x.ReturnedAt == nil || x.Bill != "settled" || x.ResolvedAt != nil {
			t.Fatal(x)
		}
	}
	newer := stopRecord(t, s, p, id, 0, "")
	if newer.EarlierMissing != 0 || newer.Returned != 0 || newer.Previous != r.Generation || newer.Assigned != 1 || newer.Work.Items[0].Attempt != replacement.Task.Attempt {
		t.Fatal("old return marked replacement", newer)
	}
}

func TestRecallFromWorker(t *testing.T) {
	for _, condition := range []string{"block", "uncertain"} {
		t.Run(condition, func(t *testing.T) {
			s := database(t)
			p := seed(t, s)
			id := makeMission(t, s, p, 500, false)
			j := take(t, s, p, 30)
			out := Outcome{Action: Action{Kind: "block", Text: "This decision needs the owner."}, Charge: 18}
			if condition == "uncertain" {
				out = Outcome{Uncertain: true}
			}
			if err := s.Complete(t.Context(), j, out); err != nil {
				t.Fatal(err)
			}
			got := stopRecord(t, s, p, id, 0, "")
			if condition == "block" {
				// A deliberate block ends the lead's own lease before closing
				// admission. No pending lease can be inferred from its bill.
				if got.Assigned != 0 || got.Returned != 0 || got.LastReturn != nil || len(got.Work.Items) != 0 || got.State != "blocked" || got.AtRisk != 0 || inspect(t, s, p, id).Mission.Spent != 18 {
					t.Fatal("already returned lead was captured again", got)
				}
				return
			}
			// A missing bill closes admission while the worker is still leased.
			// Its return is observed before the transaction commits.
			if got.Assigned != 1 || got.Returned != 1 || len(got.Work.Items) != 1 || got.Work.Items[0].Attempt != j.Task.Attempt ||
				got.LastReturn == nil || got.LastReturn.Before(got.FencedAt) {
				t.Fatalf("missing initiating worker's own return: %+v", got)
			}
			if got.State != "paused" || got.AtRisk != 30 || got.Work.Items[0].Bill != "unknown" {
				t.Fatal(got)
			}
		})
	}
}
