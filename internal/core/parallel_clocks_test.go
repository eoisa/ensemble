package core

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

// A control writer cannot pass a live clock transaction. An independent
// clock may finish, including the first public progress event.
func TestConcurrentMatrixBarrier(t *testing.T) {
	a, b := database(t), database(t)
	p := seed(t, a)
	id, _ := registerMatrix(t, a, p)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	jobs, err := b.ClaimBatch(ctx, p.Scope, evaluationPrice, 2)
	if err != nil || len(jobs) != 2 {
		t.Fatal(err)
	}
	if _, err = b.CheckIn(ctx, jobs); err != nil {
		t.Fatal(err)
	}
	jobs[0].PageCases = 96
	if err = a.RenewBatch(ctx, jobs); !errors.Is(err, ErrStale) {
		t.Fatal("different executor", err)
	}
	err = a.run(ctx, Principal{Scope: p.Scope}, txMatrixRenew, func(tx *Tx) error {
		key1, key2 := p.Scope.writerLane()
		var exclusive bool
		if err := b.Pool.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock($1::int,$2::int)", key1, key2).Scan(&exclusive); err != nil || exclusive {
			t.Fatalf("workspace writer bypassed renewal %v %v", exclusive, err)
		}
		if _, err := b.NextEffect(ctx, p.Scope); !errors.Is(err, ErrIdle) {
			t.Fatalf("idle publication check required exclusive lock: %v", err)
		}
		if _, err := b.CheckIn(ctx, jobs); !errors.Is(err, ErrInvalid) {
			t.Fatal("gate admitted a progress sample", err)
		}
		if _, err := b.CheckIn(ctx, jobs[1:]); err != nil {
			t.Fatalf("free matrix gate required exclusive lock: %v", err)
		}
		if err := b.RenewBatch(ctx, jobs); err != nil {
			return err
		}
		// Accidentally writing workspace data here would violate the
		// shared lock. Require this transaction to fail closed.
		tx.Workspace.Budget++
		return nil
	})
	if !errors.Is(err, ErrDenied) {
		t.Fatal("shared transaction", err)
	}
	if got := inspect(t, a, p, id).Mission.Partial; got == nil || got.Jobs != 1 || got.Cases != 96 {
		t.Fatal("lost progress", got)
	}
	mustWrite(t, a, p, func(tx *Tx) error {
		if tx.Workspace.Budget != 100_000_000 {
			t.Fatal("budget changed")
		}
		_, err := tx.CommandMission(id, Control{Action: "pause"})
		return err
	})
	if err = b.RenewBatch(ctx, jobs); !errors.Is(err, ErrStale) {
		t.Fatal("pause did not fence renewal", err)
	}
	if _, err = b.CheckIn(ctx, jobs[1:]); !errors.Is(err, ErrStale) {
		t.Fatal("pause did not fence the gate")
	}
}

func TestConcurrentMatrixDeltas(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id, _ := registerMatrix(t, s, p)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	workers := make([]*Store, 4)
	jobs := make([]Job, len(workers))
	for i := range workers {
		w := *s
		w.writers = &writers{}
		w.instance = ID("process")
		workers[i] = &w
		batch, err := w.ClaimBatch(ctx, p.Scope, evaluationPrice, 1)
		if err != nil || len(batch) != 1 {
			t.Fatal(err)
		}
		jobs[i] = batch[0]
		if _, err = w.CheckIn(ctx, batch); err != nil {
			t.Fatal(err)
		}
	}
	var last time.Time
	for step := 1; step <= 3; step++ {
		begin := make(chan struct{})
		done := make(chan error, len(workers))
		for i, w := range workers {
			jobs[i].PageCases = step * 96
			go func() { <-begin; done <- w.Renew(ctx, jobs[i]) }()
		}
		close(begin)
		for range workers {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		got := inspect(t, s, p, id).Mission
		if got.Tally != nil || got.Partial == nil || got.Partial.Jobs != len(workers) || got.Partial.Cases != step*96*len(workers) || got.Partial.At.Before(last) {
			t.Fatal("wrong sum", got.Partial)
		}
		last = got.Partial.At
	}
	if err := s.View(ctx, p, func(tx *Tx) error {
		var n int
		if !tx.read("SELECT count(*) FROM ensemble.events WHERE mission=$1 AND data->>'kind'='evaluation.progress'", &n, id) || n != 1 {
			t.Fatal("unexpected events", n)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentMatrixDuplicate(t *testing.T) {
	a := database(t)
	p := seed(t, a)
	id, _ := registerMatrix(t, a, p)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	jobs, err := a.ClaimBatch(ctx, p.Scope, evaluationPrice, 4)
	if err != nil || len(jobs) != 4 {
		t.Fatal(err)
	}
	if _, err = a.CheckIn(ctx, jobs); err != nil {
		t.Fatal(err)
	}
	// Deliberately replay the exact same process identity on another
	// connection in reverse order. A retried batch may succeed after
	// observing the first commit or lose its compare-and-set race.
	b := *a
	b.writers = &writers{}
	for step := 1; step <= 3; step++ {
		for i := range jobs {
			jobs[i].PageCases = step * 96
		}
		other := slices.Clone(jobs)
		slices.Reverse(other)
		result := make(chan error, 2)
		go func() { result <- a.RenewBatch(ctx, jobs) }()
		go func() { result <- b.RenewBatch(ctx, other) }()
		ok := false
		for range 2 {
			err := <-result
			if err == nil {
				ok = true
			} else if !errors.Is(err, ErrStale) {
				t.Fatal(err)
			}
		}
		if !ok {
			t.Fatal("no renewal accepted")
		}
		got := inspect(t, a, p, id).Mission.Partial
		if got == nil || got.Jobs != 4 || got.Cases != 4*96*step {
			t.Fatal("repeated progress", got)
		}
	}
}
