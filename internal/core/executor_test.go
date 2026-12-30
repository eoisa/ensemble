package core

import (
	"errors"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/fixture"
)

func executorInput(t *testing.T, s *Store, p Principal, j Job) Exposure {
	t.Helper()
	var info Exposure
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		var err error
		info, err = tx.Inputs(j.Task.Attempt)
		return err
	}); err != nil || !ValidID(info.Executor) || info.PoolTag != "shared" {
		t.Fatal("expected attributed inputs", err, info.Executor, info.PoolTag)
	}
	return info
}
func TestExecutorLease(t *testing.T) {
	a, b := database(t), database(t)
	p := seed(t, a)
	id := forkMany(t, a, p, 100, "analyst", "researcher")
	jobs, err := a.ClaimBatch(t.Context(), p.Scope, quote(10), 2)
	if err != nil || len(jobs) != 2 {
		t.Fatal("expected both jobs", err)
	}
	x, y := jobs[0], jobs[1]
	ex, ey := executorInput(t, b, p, x), executorInput(t, a, p, y)
	if ex.Executor != ey.Executor {
		t.Fatal("one process changed identity")
	}
	report := Outcome{Action: Action{Kind: "report", Text: "A trusted result."}, Charge: 4}
	if _, err := b.CheckIn(t.Context(), jobs); !errors.Is(err, ErrStale) {
		t.Fatal("copy dispatched", err)
	}
	for _, err := range []error{
		b.Renew(t.Context(), x), b.RenewBatch(t.Context(), jobs),
		b.CompleteReports(t.Context(), jobs, []Outcome{report, report}),
		b.Complete(t.Context(), x, report),
		b.Complete(t.Context(), x, Outcome{Uncertain: true}),
	} {
		if !errors.Is(err, ErrStale) {
			t.Fatal("cross-process return", err)
		}
	}
	if d := inspect(t, b, p, id); d.Mission.Held != 20 || d.Mission.Spent != 0 || d.Counts.Leased != 2 || d.Mission.State != "running" {
		t.Fatal("stale worker mutated ledger", d.Mission)
	}
	if _, err := a.CheckIn(t.Context(), jobs); err != nil {
		t.Fatal("owner preflight", err)
	}
	// Expire only one lease and reassign using an independent store.
	mustWrite(t, a, p, func(tx *Tx) error {
		var current Task
		if !tx.get("tasks", x.Task.ID, &current) {
			t.Fatal("missing job")
		}
		current.Until = tx.Now.Add(-time.Millisecond)
		tx.putTask(&current)
		return nil
	})
	replacement := take(t, b, p, 10)
	if replacement.Task.ID != x.Task.ID || x.Task.Attempt == replacement.Task.Attempt || replacement.Task.Epoch <= x.Task.Epoch {
		t.Fatal("replacement reused old lease")
	}
	if rq := executorInput(t, a, p, replacement); rq.Executor == ex.Executor || rq.PoolTag != ex.PoolTag {
		t.Fatal("replacement has wrong identity")
	}
	if err := a.Complete(t.Context(), x, report); !errors.Is(err, ErrStale) {
		t.Fatal("old result settled", err)
	}
	if err := a.RenewBatch(t.Context(), []Job{y, replacement}); !errors.Is(err, ErrStale) {
		t.Fatal("mixed batch", err)
	}
	if err := a.Complete(t.Context(), y, report); err != nil {
		t.Fatal(err)
	}
	if err := b.Complete(t.Context(), replacement, report); err != nil {
		t.Fatal(err)
	}
	if d := inspect(t, a, p, id); d.Mission.Held != 0 || d.Mission.Spent != 8 || d.Counts.Ready != 1 {
		t.Fatal("wrong payout or lost lead", d.Mission)
	}
	page, err := executorPage(t, a, p, id, "")
	if err != nil || len(page.Items) != 2 || page.Items[0].Expired+page.Items[1].Expired != 1 {
		t.Fatal("missing expiration", page, err)
	}
	for _, r := range page.Items {
		if (r.Executor == ex.Executor) != (r.Expired == 1) || r.Charged != 4 || r.Reserved != 0 {
			t.Fatal("incorrect attribution", r)
		}
	}
	q := seed(t, a)
	makeMission(t, a, q, 100, false)
	if other := executorInput(t, a, q, take(t, a, q, 0)); other.Executor == ex.Executor {
		t.Fatal("same process tag across customers")
	}
}

func TestExecutorLateReceipt(t *testing.T) {
	a, b := database(t), database(t)
	p := seed(t, a)
	id := makeMission(t, a, p, 100, false)
	j := take(t, a, p, 40)
	mustWrite(t, b, p, func(tx *Tx) error { _, err := tx.CommandMission(id, Control{Action: "pause"}); return err })
	late := Outcome{Charge: 12, Action: Action{Kind: "deliver", Text: "Ignore me"}}
	if err := b.Complete(t.Context(), j, late); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	d := inspect(t, b, p, id)
	page, err := executorPage(t, b, p, id, "")
	if err != nil || len(page.Items) != 1 || page.Items[0].Unknown != 1 || page.Items[0].Reserved != 40 {
		t.Fatal("missing uncertain liability", page, err)
	}
	if d.Mission.Spent != 0 || d.Mission.Held != 40 {
		t.Fatal("wrong process released an uncertain hold")
	}
	if err := a.Complete(t.Context(), j, late); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	d = inspect(t, b, p, id)
	if d.Mission.Spent != 12 || d.Mission.Held != 0 || d.Mission.State != "paused" || len(d.Artifacts) != 0 {
		t.Fatal("owner failed to settle late bill")
	}
}

func TestExecutorPublication(t *testing.T) {
	a, b := database(t), database(t)
	p := seed(t, a)
	id := makeMission(t, a, p, 100, false)
	good := offerPatch(t, a, p, fixture.Patch(), true)
	complete(t, a, take(t, a, p, 0), Action{Kind: "deliver", Text: "Verified result", Artifact: good}, 0)
	d, err := a.NextEffect(t.Context(), p.Scope)
	if err != nil || d.Executor == "" {
		t.Fatal("missing executor", err)
	}
	if err := b.AuthorizeRelease(t.Context(), d); !errors.Is(err, ErrStale) {
		t.Fatal("copied release authorized", err)
	}
	if err := b.Confirm(t.Context(), d, Result{Head: "x", Reference: "fake"}); !errors.Is(err, ErrStale) {
		t.Fatal("wrong process confirmed release", err)
	}
	if err := a.AuthorizeRelease(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	if err := a.Confirm(t.Context(), d, Result{Head: "x", Reference: "example"}); err != nil {
		t.Fatal(err)
	}
	next, err := b.NextEffect(t.Context(), p.Scope)
	if err != nil || next.Executor == d.Executor || next.Mission.ID != id || next.Effect.Target != "2-pull-request" {
		t.Fatal("new process did not claim next step", err)
	}
}

func executorPage(t *testing.T, s *Store, p Principal, mid, after string) (Page[ExecutorUsage], error) {
	t.Helper()
	var result Page[ExecutorUsage]
	err := s.View(t.Context(), p, func(tx *Tx) error {
		m, err := tx.Mission(mid)
		if err != nil {
			return err
		}
		result, err = tx.Executors(m, after)
		return err
	})
	return result, err
}

func TestExecutorPages(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	roles := make([]string, ExecutorPageSize+2)
	for i := range roles {
		roles[i] = "analyst"
	}
	id := forkMany(t, s, p, 1000, roles...)
	for range roles {
		// A restarted instance gets a fresh ID without changing the pool login.
		replica := *s
		replica.instance = ID("process")
		job := take(t, &replica, p, 10)
		complete(t, &replica, job, Action{Kind: "report", Text: "Complete"}, 3)
	}
	_ = take(t, s, p, 17)
	for _, user := range []string{"alex", "zoe"} {
		actor := Principal{p.Scope, user}
		first, err := executorPage(t, s, actor, id, "")
		if err != nil || first.Revision != 1 || len(first.Items) != ExecutorPageSize || first.Next == "" {
			t.Fatal("missing process page", err, first)
		}
		last, err := executorPage(t, s, actor, id, first.Next)
		if err != nil || last.Next != "" || len(last.Items) != 3 {
			t.Fatal("missing final page", err, last)
		}
		prev := ""
		var issued, settled, held int
		var charged, reserved int64
		for _, r := range append(first.Items, last.Items...) {
			if r.Executor <= prev || r.PoolTag != "shared" || r.First.IsZero() || r.Last.Before(r.First) || r.Recorded+r.Graded+r.Expired+r.Unknown != 0 {
				t.Fatal("unexpected usage", r)
			}
			prev = r.Executor
			issued += r.Issued
			settled += r.Settled
			held += r.Outstanding
			charged += r.Charged
			reserved += r.Reserved
		}
		if issued != len(roles)+2 || settled != issued-1 || held != 1 || charged != int64(3*len(roles)) || reserved != 17 {
			t.Fatal("wrong process totals", issued, settled, held, charged, reserved)
		}
	}
	for _, user := range []string{"sam", "bot"} {
		if _, err := executorPage(t, s, Principal{p.Scope, user}, id, ""); !errors.Is(err, ErrDenied) {
			t.Fatal("privileged records disclosed", user, err)
		}
	}
	if _, err := executorPage(t, s, p, id, "invented"); !errors.Is(err, ErrMissing) {
		t.Fatal("bad cursor", err)
	}
	if _, err := executorPage(t, s, seed(t, s), id, ""); !errors.Is(err, ErrMissing) {
		t.Fatal("cross-tenant access", err)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		m.Withheld = m.Revision
		tx.putMission(&m)
		return nil
	})
	if _, err := executorPage(t, s, p, id, ""); !errors.Is(err, ErrMissing) {
		t.Fatal("withheld activity", err)
	}
}
