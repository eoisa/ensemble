package core

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

func issuedGroup(t *testing.T, s *Store, p Principal) (string, []Job, []Outcome) {
	t.Helper()
	id := forkMany(t, s, p, 100, "analyst", "researcher", "builder", "analyst")
	pricing := func(Scope, Mission, Task) (Quote, error) {
		return Quote{Provider: "mock/check", Account: "group", MaxCost: 10, Tokens: 500, RequestsPerMinute: 20, TokensPerMinute: 4000, Concurrent: 6}, nil
	}
	jobs, err := s.ClaimBatch(t.Context(), p.Scope, pricing, MaxBatch)
	if err != nil || len(jobs) != 4 {
		t.Fatal(err)
	}
	out := make([]Outcome, len(jobs))
	for i, j := range jobs {
		out[i] = Outcome{Action: Action{Kind: "report", Text: fmt.Sprint("finding ", i)}, Reference: "ref-" + j.Task.ID, Charge: int64(i + 1), Input: 110 + i, Output: 40 + i}
	}
	return id, jobs, out
}

func TestGroupedReturns(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id, jobs, out := issuedGroup(t, s, p)
	ctx := t.Context()
	if err := s.RenewBatch(ctx, jobs); err != nil {
		t.Fatal(err)
	}
	d := inspect(t, s, p, id)
	var deadline time.Time
	for _, j := range jobs {
		i := slices.IndexFunc(d.Tasks, func(x Task) bool { return j.Task.ID == x.ID })
		if i < 0 || !d.Tasks[i].Until.After(j.Task.Until) || (!deadline.IsZero() && !deadline.Equal(d.Tasks[i].Until)) {
			t.Fatal("renewal not atomic")
		}
		deadline = d.Tasks[i].Until
	}
	if err := s.CompleteReports(ctx, jobs[:2], out[:2]); err != nil {
		t.Fatal(err)
	}
	d = inspect(t, s, p, id)
	if d.Mission.Held != 20 || d.Mission.Spent != 3 || d.Counts.Ready != 0 || d.Counts.Accepted != 2 || d.Counts.Leased != 2 || len(d.Artifacts) != 2 {
		t.Fatal("partial completion", d.Counts, d.Mission.Held, d.Mission.Spent)
	}
	if err := s.CompleteReports(ctx, jobs, out); !errors.Is(err, ErrStale) {
		t.Fatal("overlap with settled", err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for range 8 {
		wg.Go(func() { results <- s.CompleteReports(ctx, jobs[2:], out[2:]) })
	}
	wg.Wait()
	close(results)
	accepted := 0
	for err := range results {
		if err == nil {
			accepted++
		} else if !errors.Is(err, ErrStale) {
			t.Fatal(err)
		}
	}
	if accepted != 1 {
		t.Fatal("duplicate receipts", accepted)
	}
	d = inspect(t, s, p, id)
	if d.Mission.Held != 0 || d.Mission.Spent != 10 || d.Counts.Ready != 1 || d.Counts.Accepted != 4 || d.Counts.Leased != 0 || len(d.Artifacts) != 4 {
		t.Fatal("completion accounting", d.Counts, d.Mission.Held, d.Mission.Spent)
	}
	for i, j := range jobs {
		if !slices.ContainsFunc(d.Expenses, func(e Expense) bool {
			return e.State == "settled" && e.ID == j.Task.Attempt && e.Reference == out[i].Reference && e.Charged == out[i].Charge && e.Input == out[i].Input && e.Output == out[i].Output
		}) {
			t.Fatal("missing individual receipt")
		}
		if !slices.ContainsFunc(d.Artifacts, func(a Artifact) bool {
			return a.Author == j.Task.Attempt && a.Body == out[i].Action.Text && a.Task == j.Task.ID && a.Hash == fingerprint(a.Body)
		}) {
			t.Fatal("wrong report")
		}
		for _, kind := range []string{"artifact.finding", "task.accepted"} {
			if !slices.ContainsFunc(d.Events, func(e Event) bool { return e.Actor == j.Task.Attempt && e.Kind == kind }) {
				t.Fatal("missing audit event", kind)
			}
		}
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		u := tx.usage("group")
		if u.Active != 0 || u.Requests != 4 || u.Tokens != 2000 || tx.Workspace.Held != 0 || tx.Workspace.Spent != 10 {
			t.Fatal("workspace ledger", u)
		}
		return nil
	})
	lead := take(t, s, p, 0)
	if lead.Task.Role != "lead" || len(lead.Children) != 4 {
		t.Fatal("parent did not resume")
	}
}

func TestGroupedRollback(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id, jobs, out := issuedGroup(t, s, p)
	ctx := t.Context()
	original := inspect(t, s, p, id)
	for _, mutate := range []func([]Job, []Outcome){
		func(a []Job, b []Outcome) { a[3].Scope.Tenant = "different" },
		func(a []Job, b []Outcome) { a[3].Mission.ID = "different" },
		func(a []Job, b []Outcome) { a[3] = a[1] },
		func(a []Job, b []Outcome) { a[3].Task.ID = ID("missing") },
		func(a []Job, b []Outcome) { a[3].Task.Attempt = ID("missing") },
		func(a []Job, b []Outcome) { a[3].Task.Attempt = a[1].Task.Attempt },
		func(a []Job, b []Outcome) { a[3].Task.Goal = "forged" },
		func(a []Job, b []Outcome) { a[3].Task.Epoch++ },
		func(a []Job, b []Outcome) { a[3].Reservation++ },
		func(a []Job, b []Outcome) { a[3].Snapshot.Brief = "forged" },
		func(a []Job, b []Outcome) { b[3].Charge = 11 },
		func(a []Job, b []Outcome) { b[3].Charge = -1 },
		func(a []Job, b []Outcome) { b[3].Uncertain = true },
		func(a []Job, b []Outcome) { b[3].Action.Kind = "deliver" },
		func(a []Job, b []Outcome) { b[3].Action.Text = "   " },
		func(a []Job, b []Outcome) { b[3].Failure = "upstream failed" },
	} {
		a, b := slices.Clone(jobs), slices.Clone(out)
		mutate(a, b)
		if err := s.CompleteReports(ctx, a, b); err == nil {
			t.Fatal("bad group accepted")
		}
		d := inspect(t, s, p, id)
		if d.Mission.Held != 40 || d.Mission.Spent != 0 || d.Counts != original.Counts || len(d.Artifacts) != 0 || len(d.Events) != len(original.Events) {
			t.Fatal("partial group applied")
		}
	}
	runCommand(t, s, p, id, Control{Action: "pause"})
	if err := s.RenewBatch(ctx, jobs); !errors.Is(err, ErrStale) || !errors.Is(err, ErrGroupStale) {
		t.Fatal("renewal after pause", err)
	}
	if _, err := s.CheckIn(ctx, jobs); !errors.Is(err, ErrGroupStale) {
		t.Fatal("preflight after pause", err)
	}
	if err := s.CompleteReports(ctx, jobs, out); !errors.Is(err, ErrStale) || errors.Is(err, ErrGroupStale) {
		t.Fatal("completion after pause", err)
	}
	for i, j := range jobs {
		if err := s.Complete(ctx, j, out[i]); !errors.Is(err, ErrStale) {
			t.Fatal(err)
		}
	}
	d := inspect(t, s, p, id)
	if d.Mission.Held != 0 || d.Mission.Spent != 10 || d.Counts.Accepted != 0 || len(d.Artifacts) != 0 || d.Mission.State != "paused" {
		t.Fatal("late receipt accepted work or lost charges")
	}
}

func TestStaleGenerationBatch(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	_, jobs, _ := issuedGroup(t, s, p)
	old := slices.Clone(jobs)
	for i := range old {
		old[i].Mission.Generation++
	}
	if err := s.RenewBatch(t.Context(), old); !errors.Is(err, ErrGroupStale) {
		t.Fatal("all outside current generation", err)
	}
	old[0] = jobs[0]
	if err := s.RenewBatch(t.Context(), old); !errors.Is(err, ErrStale) || errors.Is(err, ErrGroupStale) {
		t.Fatal("a mixed batch must allow individual retries", err)
	}
	if err := s.Renew(t.Context(), old[0]); err != nil {
		t.Fatal(err)
	}
}
