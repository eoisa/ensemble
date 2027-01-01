package core

import (
	"errors"
	"strings"
	"sync"
	"testing"
)

func reviewExample(t *testing.T, s *Store, p Principal) (string, []Job) {
	t.Helper()
	id := forkMany(t, s, p, 500, "researcher", "analyst", "researcher")
	jobs, err := s.ClaimBatch(t.Context(), p.Scope, quote(40), 3)
	if err != nil || len(jobs) != 3 {
		t.Fatal(err, len(jobs))
	}
	runCommand(t, s, p, id, Control{Action: "pause"})
	return id, jobs
}

func reviewPage(t *testing.T, s *Store, p Principal, id string) ExpenseReview {
	t.Helper()
	var r ExpenseReview
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		var err error
		r, err = tx.ExpenseReview(id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return r
}

func acceptReview(r ExpenseReview) ExpenseAcceptance {
	return ExpenseAcceptance{Revision: r.Revision, Generation: r.Generation, Count: r.Count, Maximum: r.Maximum, Digest: r.Digest, Reason: "Checked the billing export", AcceptMaximum: true}
}

func commitReview(t *testing.T, s *Store, p Principal, id, key string, in ExpenseAcceptance) error {
	t.Helper()
	return s.Write(t.Context(), p, func(tx *Tx) error {
		rec, err := tx.Command(key, "expense-review/"+id, in, func() (Receipt, error) { return tx.ReconcileExpenses(id, in) })
		if err == nil && (rec.State != "settled" || rec.ID != in.Digest) {
			return ErrInvalid
		}
		return err
	})
}
func TestExpenseReview(t *testing.T) {
	a, b := database(t), database(t)
	p := seed(t, a)
	other := seed(t, a)
	id, jobs := reviewExample(t, a, p)
	before := inspect(t, a, p, id).Mission
	page := reviewPage(t, b, p, id)
	if page.Count != 3 || page.More || page.Maximum != 120 || len(page.Entries) != 3 || len(page.Digest) != 64 || page.Revision != 1 || page.Generation != 2 {
		t.Fatal(page)
	}
	check := acceptReview(page)
	for _, who := range []Principal{{p.Scope, "sam"}, {p.Scope, "zoe"}, {p.Scope, "bot"}, other} {
		want := ErrDenied
		if who == other {
			want = ErrMissing
		}
		if err := b.View(t.Context(), who, func(tx *Tx) error { _, err := tx.ExpenseReview(id); return err }); !errors.Is(err, want) {
			t.Fatal(who, err)
		}
		if err := commitReview(t, b, who, id, ID("review"), check); !errors.Is(err, want) {
			t.Fatal(who, err)
		}
	}
	for _, change := range []func(*ExpenseAcceptance){
		func(v *ExpenseAcceptance) { v.Count-- }, func(v *ExpenseAcceptance) { v.Maximum++ },
		func(v *ExpenseAcceptance) { v.Generation++ }, func(v *ExpenseAcceptance) { v.Revision++ },
		func(v *ExpenseAcceptance) { v.Digest = strings.Repeat("x", 64) },
		func(v *ExpenseAcceptance) { v.AcceptMaximum = false }, func(v *ExpenseAcceptance) { v.Reason = " " },
	} {
		c := check
		change(&c)
		err := commitReview(t, b, p, id, ID("review"), c)
		if !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrConflict) {
			t.Fatal("altered confirmation", err)
		}
	}
	if err := a.Complete(t.Context(), jobs[0], Outcome{Charge: 12}); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	if err := commitReview(t, b, p, id, ID("review"), check); !errors.Is(err, ErrConflict) {
		t.Fatal("used stale review", err)
	}
	page = reviewPage(t, b, p, id)
	if page.Count != 2 || page.Maximum != 80 || page.Digest == check.Digest {
		t.Fatal(page)
	}
	check = acceptReview(page)
	key := ID("review")
	for range 2 {
		if err := commitReview(t, b, p, id, key, check); err != nil {
			t.Fatal(err)
		}
	}
	edited := check
	edited.Reason = "New reason"
	if err := commitReview(t, b, p, id, key, edited); !errors.Is(err, ErrConflict) {
		t.Fatal("replaced existing note", err)
	}
	if err := commitReview(t, b, p, id, ID("review"), check); !errors.Is(err, ErrConflict) {
		t.Fatal("accepted twice", err)
	}
	after := inspect(t, a, p, id)
	if m := after.Mission; m.Spent != before.Spent+92 || m.Held != 0 || m.Budget != before.Budget || m.Generation != before.Generation || m.State != "paused" {
		t.Fatal("mission authority changed", m.Spent, m.Held, m.Budget, m.State)
	}
	if p2 := reviewPage(t, b, p, id); p2.Count != 0 || p2.Maximum != 0 {
		t.Fatal(p2)
	}
	matches := 0
	for _, e := range after.Expenses {
		if e.Reference == "Maximum "+page.Digest && e.Charged == 40 && e.State == "settled" {
			matches++
		}
	}
	if matches != 2 {
		t.Fatal("missing expense references", matches)
	}
	for _, who := range []Principal{p, {p.Scope, "sam"}, {p.Scope, "zoe"}} {
		if err := a.View(t.Context(), who, func(tx *Tx) error {
			notes, settlements := 0, 0
			for _, e := range tx.Events(id, 0, 500) {
				if e.Kind == "expense.group_reconciled" {
					settlements++
					if e.Private || e.Subject != page.Digest || e.Actor != p.User {
						t.Fatal("wrong public audit receipt")
					}
				}
				if strings.Contains(e.Detail, check.Reason) || e.Kind == "expense.review_note" {
					if who != p || e.Kind != "expense.review_note" || e.Actor != p.User || e.Subject != page.Digest || !e.Private || e.Detail != check.Reason {
						t.Fatal("review note visibility", who)
					}
					notes++
				}
			}
			if settlements != 1 || who == p && notes != 1 {
				t.Fatal("missing or duplicate audit records", who, notes, settlements)
			}
			return tx.failure
		}); err != nil {
			t.Fatal(err)
		}
	}
	stop := stopRecord(t, a, p, id, 2, "")
	if stop.Returned != 1 || stop.UnknownBills != 0 || stop.Maximum != 2 || stop.AtRisk != 0 {
		t.Fatal(stop)
	}
	if err := a.Complete(t.Context(), jobs[1], Outcome{Charge: 4}); !errors.Is(err, ErrStale) {
		t.Fatal("stale worker", err)
	}
	stop = stopRecord(t, a, p, id, 2, "")
	if stop.Returned != 2 || stop.Maximum != 2 || inspect(t, a, p, id).Mission.Spent != after.Mission.Spent {
		t.Fatal("late worker adjusted charge or missed return", stop)
	}
}

func TestExpenseReviewRace(t *testing.T) {
	a, b := database(t), database(t)
	p := seed(t, a)
	id, _ := reviewExample(t, a, p)
	second := Principal{p.Scope, "reviewer"}
	mustWrite(t, a, p, func(tx *Tx) error {
		tx.save("members", second.User, Member{ID: second.User, Name: "Second admin", Role: "admin"})
		return nil
	})
	first := acceptReview(reviewPage(t, a, p, id))
	next := acceptReview(reviewPage(t, b, second, id))
	if err := commitReview(t, b, second, id, ID("other"), first); !errors.Is(err, ErrConflict) {
		t.Fatal("shared review", err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	wg.Go(func() { results <- commitReview(t, a, p, id, ID("one"), first) })
	wg.Go(func() { results <- commitReview(t, b, second, id, ID("two"), next) })
	wg.Wait()
	close(results)
	approved, stale := 0, 0
	for err := range results {
		if err == nil {
			approved++
		} else if errors.Is(err, ErrConflict) {
			stale++
		} else {
			t.Fatal(err)
		}
	}
	if approved != 1 || stale != 1 || stopRecord(t, a, p, id, 0, "").Maximum != 3 {
		t.Fatal("wrong number accepted", approved, stale)
	}
}

func TestExpenseReviewRejectsMissingBacking(t *testing.T) {
	a := database(t)
	p := seed(t, a)
	id, jobs := reviewExample(t, a, p)
	preview := reviewPage(t, a, p, id)
	before := inspect(t, a, p, id).Mission
	// A reservation without a historical assignment invalidates the whole
	// review, even when it has zero cost. Never silently skip the affected
	// row and approve a different set instead.
	mustWrite(t, a, p, func(tx *Tx) error {
		key := ID("attempt")
		tx.exec(`INSERT INTO ensemble.expenses(tenant,space,id,mission,data)
  VALUES($1,$2,$3,$4,$5)`, p.Tenant, p.Space, key, id, Expense{
			ID: key, Attempt: key, Mission: id, Task: jobs[1].Task.ID, Provider: "test/other", At: tx.Now, State: "unknown",
		})
		return tx.failure
	})
	if err := a.View(t.Context(), p, func(tx *Tx) error {
		r, err := tx.ExpenseReview(id)
		if len(r.Entries) != 0 || r.Digest != "" {
			t.Fatal("returned partial confirmation")
		}
		return err
	}); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if err := commitReview(t, a, p, id, ID("review"), acceptReview(preview)); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if current := inspect(t, a, p, id).Mission; current.Held != before.Held || current.Spent != before.Spent {
		t.Fatal("uncertain commitments changed", current.Spent, current.Held)
	}
}
