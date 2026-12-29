package execution

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
)

func TestBlockedPicker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		a, b := core.Scope{Tenant: "a", Space: "space"}, core.Scope{Tenant: "b", Space: "space"}
		hints := make(chan core.Scope, 16)
		var blocked, completed atomic.Int32
		var issue atomic.Bool
		go runPool(ctx, []core.Scope{a, b}, 2, nil, hints, func(ctx context.Context, s core.Scope, n int) ([]func() error, error) {
			if n != 1 {
				t.Errorf("unfair reservation %d", n)
			}
			switch s {
			case a:
				blocked.Add(1)
				<-ctx.Done()
			case b:
				if issue.Swap(false) {
					return []func() error{func() error { completed.Add(1); return nil }}, nil
				}
			default:
				t.Errorf("unconfigured tenant selected")
			}
			return nil, core.ErrIdle
		})
		synctest.Wait()
		issue.Store(true)
		hints <- core.Scope{Tenant: "unknown", Space: "space"}
		hints <- a
		hints <- a
		hints <- b
		synctest.Wait()
		if blocked.Load() != 1 || completed.Load() != 1 {
			t.Fatal("blocked customer starved a second customer or got a second concurrent picker")
		}
	})
}

func TestPoolSlotAccounting(t *testing.T) {
	for _, slots := range []int{1, 7, 32, 151} {
		t.Run(fmt.Sprint(slots), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, stop := context.WithCancel(t.Context())
				defer stop()
				var scopes []core.Scope
				type counter struct {
					picking    atomic.Bool
					left, done atomic.Int32
				}
				counters := map[core.Scope]*counter{}
				const assignments = 91
				for i := range 17 {
					s := core.Scope{Tenant: fmt.Sprint(i), Space: "space"}
					scopes = append(scopes, s)
					counters[s] = &counter{}
					counters[s].left.Store(assignments)
				}
				var running atomic.Int32
				go runPool(ctx, scopes, slots, nil, nil, func(ctx context.Context, s core.Scope, n int) ([]func() error, error) {
					c := counters[s]
					if c.picking.Swap(true) {
						t.Error("two picks for a workspace")
					}
					defer c.picking.Store(false)
					if n < 1 || n > core.MaxBatch || running.Add(int32(n)) > int32(slots) {
						t.Errorf("invalid reservation %d", n)
					}
					time.Sleep(time.Microsecond)
					size := min(n, int(c.left.Load()), 1+int(c.left.Load())%5)
					c.left.Add(-int32(size))
					running.Add(int32(size - n))
					work := make([]func() error, size)
					for i := range work {
						work[i] = func() error {
							time.Sleep(time.Duration(i+1) * time.Microsecond)
							running.Add(-1)
							c.done.Add(1)
							return nil
						}
					}
					return work, nil
				})
				time.Sleep(time.Second)
				synctest.Wait()
				for _, c := range counters {
					if c.left.Load() != 0 || c.done.Load() != assignments {
						t.Fatal("work did not drain before reconciliation")
					}
				}
				if running.Load() != 0 {
					t.Fatal("reservation leak")
				}
			})
		})
	}
}
