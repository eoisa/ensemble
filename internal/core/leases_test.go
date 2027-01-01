package core

import (
	"errors"
	"testing"
	"time"
)

// Deadlines remain part of the task the caller sees. A heartbeat may
// extend the same attempt, never rewrite its inputs or another tenant's row.
func TestLeaseStorage(t *testing.T) {
	s := database(t)
	p, q := seed(t, s), seed(t, s)
	id, jobs, _ := issuedGroup(t, s, p)
	j := jobs[0]
	ctx := t.Context()
	var initial string
	version := func(tx *Tx) string {
		var v string
		if !tx.read("SELECT xmin::text FROM ensemble.tasks WHERE id=$1", &v, j.Task.ID) {
			t.Fatal(tx.failure)
		}
		return v
	}
	mustWrite(t, s, p, func(tx *Tx) error { initial = version(tx); return tx.failure })
	if err := s.RenewBatch(ctx, jobs); err != nil {
		t.Fatal(err)
	}
	var live Task
	mustWrite(t, s, p, func(tx *Tx) error {
		if version(tx) != initial || !tx.get("tasks", j.Task.ID, &live) || !live.Until.After(j.Task.Until) || !j.matches(j.Mission, live) {
			t.Fatal("renewal changed assignment or failed to advance", tx.failure)
		}
		expired := func(at time.Time) bool {
			for _, x := range list[Task](tx, "SELECT * FROM ensemble.expired_tasks($1,$2,$3,$4)", p.Tenant, p.Space, id, at) {
				if x.ID == j.Task.ID {
					return true
				}
			}
			return false
		}
		if expired(j.Task.Until) || !expired(live.Until) {
			t.Fatal("wrong deadline boundary", tx.failure)
		}
		return tx.failure
	})
	if err := s.View(ctx, q, func(tx *Tx) error {
		for _, table := range []string{"live_tasks", "live_leases"} {
			var n int
			if !tx.read("SELECT count(*) FROM ensemble."+table+" WHERE tenant=$1", &n, p.Tenant) || n != 0 {
				t.Fatal("foreign lease", table, n, tx.failure)
			}
		}
		return tx.failure
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Renew(ctx, j); err != nil {
		t.Fatal(err)
	}
	runCommand(t, s, p, id, Control{Action: "pause"})
	mustWrite(t, s, p, func(tx *Tx) error {
		var n int
		if !tx.read("SELECT count(*) FROM ensemble.live_leases WHERE mission=$1", &n, id) || n != 0 {
			t.Fatal("lease survived invalidation", n)
		}
		return tx.failure
	})
	if err := s.RenewBatch(ctx, jobs); !errors.Is(err, ErrGroupStale) {
		t.Fatal(err)
	}
}

func TestInconsistentLeaseRejected(t *testing.T) {
	for _, stmt := range []string{
		"DELETE FROM ensemble.live_leases WHERE id=$1",
		"UPDATE ensemble.live_leases SET epoch=epoch+1 WHERE id=$1",
		"UPDATE ensemble.live_leases SET attempt='foreign' WHERE id=$1",
		"UPDATE ensemble.live_leases SET mission='foreign' WHERE id=$1",
	} {
		s := database(t)
		p := seed(t, s)
		_, jobs, _ := issuedGroup(t, s, p)
		mustWrite(t, s, p, func(tx *Tx) error { tx.exec(stmt, jobs[1].Task.ID); return tx.failure })
		if err := s.RenewBatch(t.Context(), jobs); !errors.Is(err, ErrStale) {
			t.Fatal("invalid clock", stmt, err)
		}
		if _, err := s.CheckIn(t.Context(), jobs[1:2]); !errors.Is(err, ErrStale) {
			t.Fatal("invalid preflight", stmt, err)
		}
		if err := s.Renew(t.Context(), jobs[0]); err != nil {
			t.Fatal("valid sibling", err)
		}
	}
}

// Simulate a conflicting attempt after input validation. The first
// update would be valid alone. An error on any member must roll back
// the whole batch and return a usable connection to the pool.
func TestLeaseUpdateAtomic(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	_, jobs, _ := issuedGroup(t, s, p)
	tasks := make([]Task, len(jobs))
	for i, j := range jobs {
		tasks[i] = j.Task
	}
	tasks[1].Attempt += "_replaced"
	err := s.Write(t.Context(), p, func(tx *Tx) error {
		return tx.extendLeases(tasks)
	})
	if !errors.Is(err, ErrStale) {
		t.Fatalf("mismatched attempt returned %v", err)
	}
	if err = s.View(t.Context(), p, func(tx *Tx) error {
		for _, j := range jobs {
			var current Task
			if !tx.get("tasks", j.Task.ID, &current) || !current.Until.Equal(j.Task.Until) || current.Partial != j.Task.Partial {
				t.Fatal("rolled back batch changed a lease", j.Task.ID, tx.failure)
			}
		}
		return tx.failure
	}); err != nil {
		t.Fatal(err)
	}
	if err = s.RenewBatch(t.Context(), jobs); err != nil {
		t.Fatal(err)
	}
}
