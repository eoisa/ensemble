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
		if err := w.enter(t.Context(), a, false); err != nil {
			t.Fatal(err)
		}
		result := make(chan string, 12)
		request := func(ctx context.Context, id string, command bool) {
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
		request(t.Context(), "worker-1", false)
		request(ctx, "cancelled", true)
		request(t.Context(), "worker-2", false)
		for _, id := range []string{"stop", "2", "3", "4", "5", "6"} {
			request(t.Context(), id, true)
		}
		cancel()
		synctest.Wait()
		if len(result) != 0 {
			t.Fatal("overlapping workspace writes")
		}
		if err := w.enter(t.Context(), b, false); err != nil {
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
		if err := w.enter(ctx, scope, false); err != nil {
			t.Fatal(err)
		}
		for i := range 32 {
			group.Go(func() {
				job := ctx
				if i%3 == 0 {
					job = t.Context()
				}
				if err := w.enter(job, scope, i%2 == 0); err != nil {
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
