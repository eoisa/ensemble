package core

import (
	"testing"
	"time"
)

// Deliberately pass the first tenant's keys to every lookup while
// authenticated as the second. Invoker policies still govern these reads.
func TestQueueLookupScope(t *testing.T) {
	s := database(t)
	p, q := seed(t, s), seed(t, s)
	id := makeMission(t, s, p, Micro, false)
	lead := take(t, s, p, 0)
	complete(t, s, lead, Action{Kind: "fork", Team: []Assignment{{"Lead source", "analyst", "Read the counts"}, {"Verify source", "researcher", "Review the figures"}}}, 0)
	working := take(t, s, p, 0)
	var at time.Time
	mustWrite(t, s, p, func(tx *Tx) error {
		at = tx.Now.Truncate(time.Second).Add(350 * time.Millisecond)
		tx.save("expenses", "window_first", Expense{ID: "window_first", Attempt: "window_first", State: "settled", Mission: id, At: at.Add(time.Microsecond), Tokens: 32, Account: "one"}, id)
		return tx.failure
	})
	for _, caller := range []Principal{p, q, p} {
		err := s.View(t.Context(), caller, func(tx *Tx) error {
			tx.exec("SET LOCAL plan_cache_mode=force_generic_plan")
			future := working.Task.Until.Add(time.Minute)
			var before, after string
			tx.read("SHOW enable_sort", &before)
			pending := false
			tx.read(pendingSibling, &pending, id, lead.Task.ID, p.Tenant, p.Space)
			ready := list[Task](tx, readyBatch, id, 1, future, MaxBatch, p.Tenant, p.Space)
			children := list[Task](tx, corpusChildren, p.Tenant, p.Space, id, lead.Task.ID)
			expired := list[Task](tx, "SELECT * FROM ensemble.expired_tasks($1,$2,$3,$4)", p.Tenant, p.Space, id, future)
			var receipts int
			tx.read("SELECT r FROM ensemble.window_edge($1,$2,$3,$4)", &receipts, p.Tenant, p.Space, "one", at)
			tx.read("SHOW enable_sort", &after)
			if tx.failure != nil {
				return tx.failure
			}
			if before != after {
				t.Fatal("setting escaped function", before, after)
			}
			if caller == q {
				if len(ready)+len(children)+len(expired)+receipts != 0 || pending {
					t.Fatal("foreign queue result", len(ready), len(children), len(expired), pending, receipts)
				}
			} else if len(ready) != 1 || len(children) != 2 || len(expired) != 1 || expired[0].ID != working.Task.ID || !pending || receipts != 1 {
				t.Fatal("wrong owner projection", len(ready), len(children), len(expired), pending, receipts)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
