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

// The first tenant has many workspaces and enough long calls to occupy the
// process. A quiet customer must still be able to start one urgent job without
// waiting for any of the first customer's calls to return.
func TestCustomerReserve(t *testing.T) {
	for _, blockPicker := range []bool{false, true} {
		t.Run(fmt.Sprintf("blocked-pickers-%v", blockPicker), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				const slots = 12
				var scopes []core.Scope
				for i := range 18 {
					scopes = append(scopes, core.Scope{Tenant: "busy", Space: fmt.Sprint(i)})
				}
				quiet := core.Scope{Tenant: "quiet", Space: "one"}
				scopes = append(scopes, quiet)
				hints := make(chan core.Scope, 100)
				var occupied, completed atomic.Int32
				var issue atomic.Bool
				go runPool(ctx, scopes, slots, nil, hints, func(ctx context.Context, s core.Scope, n int) ([]func() error, error) {
					if s == quiet {
						if issue.Swap(false) {
							return []func() error{func() error { completed.Add(1); return nil }}, nil
						}
						return nil, core.ErrIdle
					}
					if n != 1 {
						t.Errorf("reservation size %d", n)
					}
					if blockPicker {
						occupied.Add(1)
						<-ctx.Done()
						return nil, ctx.Err()
					}
					return []func() error{func() error {
						occupied.Add(1)
						<-ctx.Done()
						return nil
					}}, nil
				})
				synctest.Wait()
				expected := int32(slots - 1)
				if blockPicker {
					expected = 7
				}
				if n := occupied.Load(); n != expected {
					t.Fatalf("busy tenant occupied %d, want %d", n, expected)
				}
				for i := range 20 {
					issue.Store(true)
					for _, s := range scopes {
						hints <- s
					}
					synctest.Wait()
					if completed.Load() != int32(i+1) || occupied.Load() != expected {
						t.Fatal("customer could not use its reservation", occupied.Load(), completed.Load())
					}
				}
			})
		})
	}
}

func TestWorkerSamples(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		a := core.Scope{Tenant: "a", Space: "space"}
		b := core.Scope{Tenant: "b", Space: "space"}
		samples := make(chan processSample, 1)
		release := make(chan struct{})
		var first atomic.Bool
		var polls atomic.Int32
		go runWithSamples(ctx, []core.Scope{a, b}, 4, nil, nil, func(_ context.Context, s core.Scope, n int) ([]func() error, error) {
			if s == b {
				polls.Add(1)
			}
			if s != a || !first.CompareAndSwap(false, true) {
				return nil, core.ErrIdle
			}
			return []func() error{func() error { <-release; return nil }}, nil
		}, samples)
		synctest.Wait()
		initial := <-samples
		if initial.assigned[a] != 0 || initial.assigned[b] != 0 {
			t.Fatal("wrong startup", initial)
		}
		// Leave one process sample uncollected. Healthy pickers must keep
		// polling and must not report database reservations as active work.
		time.Sleep(23 * time.Second)
		synctest.Wait()
		during := <-samples
		if during.assigned[a] != 1 || during.assigned[b] != 0 || polls.Load() < 15 {
			t.Fatal("blocked scheduler or wrong scope", during, polls.Load())
		}
		close(release)
		synctest.Wait()
		time.Sleep(3 * time.Second)
		synctest.Wait()
		end := <-samples
		if end.assigned[a] != 0 || end.assigned[b] != 0 || !end.at.After(during.at) {
			t.Fatal("stale worker", end)
		}
	})
}
