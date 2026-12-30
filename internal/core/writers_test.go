package core

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

func TestWriteQueueFairness(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var w writers
		a, b := Scope{"a", "shared"}, Scope{"b", "shared"}
		if err := w.enter(t.Context(), a, txWorker); err != nil {
			t.Fatal(err)
		}
		result := make(chan string, 12)
		request := func(ctx context.Context, id string, command txMode) {
			go func() {
				if err := w.enter(ctx, a, command); err != nil {
					if id != "cancelled" || !errors.Is(err, context.Canceled) {
						t.Errorf("unexpected error %v", err)
					}
					return
				}
				result <- id
				w.leave(a)
			}()
			synctest.Wait()
		}
		ctx, cancel := context.WithCancel(t.Context())
		request(t.Context(), "worker-1", txWorker)
		request(ctx, "cancelled", txCommand)
		request(t.Context(), "worker-2", txWorker)
		for _, id := range []string{"stop", "2", "3", "4", "5", "6"} {
			request(t.Context(), id, txCommand)
		}
		cancel()
		synctest.Wait()
		if len(result) != 0 {
			t.Fatal("overlapping workspace writes")
		}
		if err := w.enter(t.Context(), b, txWorker); err != nil {
			t.Fatal(err)
		}
		w.leave(b)
		w.leave(a)
		synctest.Wait()
		for _, id := range []string{"stop", "2", "3", "4", "worker-1", "5", "6", "worker-2"} {
			if got := <-result; got != id {
				t.Fatalf("expected %s, got %s", id, got)
			}
		}
		if len(result) != 0 || len(w.active) != 0 {
			t.Fatal("retained completed scope")
		}
	})
}

func TestWriteQueueCancellationRaces(t *testing.T) {
	var w writers
	scope := Scope{"test", "space"}
	var running atomic.Int32
	for range 50 {
		var group sync.WaitGroup
		ctx, cancel := context.WithCancel(t.Context())
		if err := w.enter(ctx, scope, txWorker); err != nil {
			t.Fatal(err)
		}
		for i := range 32 {
			group.Go(func() {
				job := ctx
				if i%3 == 0 {
					job = t.Context()
				}
				if err := w.enter(job, scope, []txMode{txWorker, txIntervention, txCommand}[i%3]); err != nil {
					if !errors.Is(err, context.Canceled) || i%3 == 0 {
						t.Errorf("wrong error %v", err)
					}
					return
				}
				if running.Add(1) != 1 {
					t.Error("two entrants")
				}
				running.Add(-1)
				w.leave(scope)
			})
		}
		group.Go(cancel)
		w.leave(scope)
		group.Wait()
		if len(w.active) > 0 {
			t.Fatal("leaked scope")
		}
	}
}

func TestReplicaWriterLane(t *testing.T) {
	s, other := database(t), database(t)
	p, q := seed(t, s), seed(t, s)
	probe := func(scope Scope, want bool) {
		t.Helper()
		a, b := scope.writerLane()
		var got bool
		if err := other.Pool.QueryRow(t.Context(), "SELECT pg_try_advisory_xact_lock($1::int,$2::int)", a, b).Scan(&got); err != nil || got != want {
			t.Fatalf("other connection for %v got lane=%t, want %t: %v", scope, got, want, err)
		}
	}
	check := func(*Tx) error {
		probe(p.Scope, false)
		probe(q.Scope, true)
		probe(Scope{p.Tenant, "another"}, true)
		return nil
	}
	mustWrite(t, s, p, check)
	probe(p.Scope, true)
	rollback := errors.New("test rollback")
	if err := s.system(t.Context(), p.Scope, func(tx *Tx) error {
		if err := check(tx); err != nil {
			return err
		}
		return rollback
	}); !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	probe(p.Scope, true)
	if err := s.View(t.Context(), p, func(*Tx) error { probe(p.Scope, true); return nil }); err != nil {
		t.Fatal(err)
	}
}

func TestInterventionFairness(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var w writers
		key := Scope{"one", "space"}
		if err := w.enter(t.Context(), key, txWorker); err != nil {
			t.Fatal(err)
		}
		order := make(chan string, 16)
		add := func(id string, mode txMode) {
			go func() {
				if err := w.enter(t.Context(), key, mode); err != nil {
					t.Error(err)
					return
				}
				order <- id
				w.leave(key)
			}()
			synctest.Wait()
		}
		for _, name := range []string{"post", "create", "search", "question"} {
			add(name, txCommand)
		}
		add("renew", txWorker)
		add("settle", txWorker)
		for _, name := range []string{"pause", "freeze", "stop", "suspend", "pause2", "stop2", "stop3"} {
			add(name, txIntervention)
		}
		w.leave(key)
		synctest.Wait()
		for _, want := range []string{"pause", "freeze", "post", "stop", "renew", "suspend", "create", "pause2", "stop2", "settle", "search", "stop3", "question"} {
			select {
			case got := <-order:
				if want != got {
					t.Fatalf("expected %s, got %s", want, got)
				}
			default:
				t.Fatalf("missing %s", want)
			}
		}
		if len(w.active) != 0 || len(order) != 0 {
			t.Fatal("writer leak")
		}
	})
}
