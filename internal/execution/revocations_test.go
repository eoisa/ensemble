package execution

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/observed"
)

// One process has 500 workers for a customer and one for another.
// Delaying a check must not hold the map lock or cancel replacement
// calls even when the customer and generation are identical.
func TestWatchCoalescing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := core.Scope{Tenant: "alpha", Space: "home"}
		b := core.Scope{Tenant: "beta", Space: "home"}
		m := core.Mission{ID: "first", Revision: 1, Generation: 3}
		var w watchers
		barrier := make(chan struct{})
		probed := make(chan struct{})
		var ac, bc atomic.Int32
		check := func(ctx context.Context, s core.Scope, keys []core.Watch) ([]core.Watch, error) {
			if len(keys) != 1 || keys[0].Mission != m.ID || keys[0].Generation != 3 {
				t.Error("wrong watches", keys)
			}
			if s == b {
				bc.Add(1)
				return nil, nil
			}
			if ac.Add(1) == 1 {
				close(probed)
				<-barrier
				return keys, nil
			}
			<-ctx.Done()
			return nil, ctx.Err()
		}
		other, stop := context.WithCancelCause(t.Context())
		defer stop(nil)
		leaveB := w.join(b, m, false, stop, check)
		var calls []context.Context
		var exits []func()
		for range 500 {
			ctx, cancel := context.WithCancelCause(t.Context())
			calls = append(calls, ctx)
			exits = append(exits, w.join(a, m, false, cancel, check))
		}
		<-probed
		replacement, cancel := context.WithCancelCause(t.Context())
		defer cancel(nil)
		leave := w.join(a, m, false, cancel, check)
		close(barrier)
		synctest.Wait()
		for i, call := range calls {
			if context.Cause(call) != observed.ErrRevoked {
				t.Fatalf("missed cancellation %d", i)
			}
			exits[i]()
		}
		if replacement.Err() != nil || other.Err() != nil || ac.Load() != 1 || bc.Load() != 1 {
			t.Fatal("crossed poll boundary", ac.Load(), bc.Load(), other.Err(), replacement.Err())
		}
		time.Sleep(watchPeriod + 2*time.Second)
		synctest.Wait()
		if context.Cause(replacement) != observed.ErrControlTimeout || other.Err() != nil {
			t.Fatal("failed read did not cancel its own group only")
		}
		leave()
		leaveB()
		synctest.Wait()
		if len(w.groups) != 0 {
			t.Fatal("poller leaked")
		}
	})
}

// A timed-out driver can still return a late success. Both a late reply
// and a read failure have to fence calls without forwarding any DB text.
func TestWatchReadFailures(t *testing.T) {
	for _, late := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			var w watchers
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			scope := core.Scope{Tenant: "alpha", Space: "home"}
			check := func(read context.Context, _ core.Scope, _ []core.Watch) ([]core.Watch, error) {
				if late {
					<-read.Done()
					return nil, nil
				}
				return nil, errors.New("private driver text")
			}
			leave := w.join(scope, core.Mission{ID: "first", Revision: 1, Generation: 1}, false, cancel, check)
			defer leave()
			time.Sleep(watchPeriod + 2*time.Second)
			synctest.Wait()
			want := observed.ErrControlRead
			if late {
				want = observed.ErrControlTimeout
			}
			if context.Cause(ctx) != want {
				t.Fatalf("watch failure %v, want %v", context.Cause(ctx), want)
			}
		})
	}
}

// Control comes through a second DB pool. No notification is sent.
// The adapter returns a real charge after cancellation. Discard its
// finding while settling the bill exactly once.
func TestInFlightRecall(t *testing.T) {
	engine, p, previous := start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	control, err := core.Open(ctx, os.Getenv("ISA_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer control.Pool.Close()
	var id string
	if err = control.Write(ctx, p, func(tx *core.Tx) error {
		if _, err := tx.CommandMission(previous, core.Control{Action: "stop"}); err != nil {
			return err
		}
		r, err := tx.Create(core.NewMission{Mode: core.Connected, Goal: "Inspect current onboarding", Deliverable: "report", Roles: []string{"lead", "analyst"}})
		id = r.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	engine.Pricing = func(scope core.Scope, m core.Mission, x core.Task) (core.Quote, error) {
		return core.Quote{Provider: "mock/check", Account: "billing", MaxCost: 100, Tokens: 500, RequestsPerMinute: 20, TokensPerMinute: 4000, Concurrent: 6}, nil
	}
	entered := make(chan error, 1)
	engine.Dispatch = func(call context.Context, j core.Job, authorize core.DispatchGate) core.Outcome {
		if err := authorize(nil); err != nil {
			entered <- err
			return core.Outcome{}
		}
		entered <- nil
		<-call.Done()
		return core.Outcome{Action: core.Action{Kind: "report", Text: "discard me"}, Reference: j.Task.Attempt, Charge: 60}
	}
	end := make(chan error, 1)
	go func() { end <- engine.Step(ctx, p.Scope) }()
	select {
	case err = <-entered:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("dispatch never started")
	}
	if err = control.Write(ctx, p, func(tx *core.Tx) error {
		_, err := tx.CommandMission(id, core.Control{Action: "pause"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	from := time.Now()
	select {
	case err = <-end:
		if !errors.Is(err, core.ErrStale) {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("call continued after pause")
	}
	t.Log("pause commit to discarded result and settled receipt", time.Since(from))
	if err = control.View(ctx, p, func(tx *core.Tx) error {
		d, err := tx.Detail(id)
		if err != nil {
			return err
		}
		if d.Mission.State != "paused" || d.Mission.Spent != 60 || d.Mission.Held != 0 || len(d.Artifacts) != 0 || d.Counts.Accepted != 0 || len(d.Expenses) != 1 || d.Expenses[0].State != "settled" {
			return errors.New("stale dispatch moved mission or lost receipt")
		}
		r, err := tx.Recall(id, 0, "")
		if err != nil {
			return err
		}
		if r.Assigned != 1 || r.Returned != 1 || r.UnknownBills != 0 || r.AtRisk != 0 || r.LastResolution == nil || r.LastReturn == nil || r.Maximum != 0 || len(r.Work.Items) != 1 || r.Work.Items[0].Resolution != "worker" {
			return errors.New("missing worker return or charge resolution")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWatchDenialOutranksTimeout(t *testing.T) {
	for _, declared := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			var w watchers
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			scope := core.Scope{Tenant: "alpha", Space: "home"}
			check := func(read context.Context, _ core.Scope, keys []core.Watch) ([]core.Watch, error) {
				<-read.Done()
				if declared {
					return keys, nil
				}
				return nil, core.ErrDenied
			}
			leave := w.join(scope, core.Mission{ID: "first", Revision: 1, Generation: 1}, false, cancel, check)
			defer leave()
			time.Sleep(watchPeriod + 2*time.Second)
			synctest.Wait()
			want := observed.ErrControlRead
			if declared {
				want = observed.ErrRevoked
			}
			if context.Cause(ctx) != want {
				t.Fatalf("watch cause %v, want %v", context.Cause(ctx), want)
			}
		})
	}
}

func TestHostDeadline(t *testing.T) {
	d := context.DeadlineExceeded
	for _, tc := range []struct {
		err      error
		timedOut bool
	}{
		{nil, true},
		{d, true},
		{fmt.Errorf("read: %w", fmt.Errorf("driver: %w", d)), true},
		{errors.Join(d, core.ErrDenied), false},
		{fmt.Errorf("composite: %w", errors.Join(core.ErrStale, d)), false},
		{core.ErrGroupStale, false},
		{core.ErrDenied, false},
		{context.Canceled, false},
		{errors.New(d.Error()), false},
	} {
		if hostDeadline(d, tc.err) != tc.timedOut || hostDeadline(nil, tc.err) || hostDeadline(context.Canceled, tc.err) {
			t.Fatalf("incorrect timeout classification for %T", tc.err)
		}
	}
}

func TestWidePolicyRevocations(t *testing.T) {
	for _, fail := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			var w watchers
			const total = core.MaxPolicySlots
			var checked int
			first := map[string]bool{}
			later := map[string]bool{}
			scope := core.Scope{Tenant: "alpha", Space: "home"}
			check := func(ctx context.Context, s core.Scope, items []core.Watch) ([]core.Watch, error) {
				if len(items) != core.MaxPoolSlots || s != scope {
					t.Fatal("unbounded revocation read")
				}
				checked++
				if checked == 1 {
					for _, k := range items {
						first[k.Mission] = true
					}
					return items, nil
				}
				if fail {
					return nil, core.ErrDenied
				}
				for _, k := range items {
					later[k.Mission] = true
				}
				return items, nil
			}
			calls := map[string]context.Context{}
			for i := range total {
				m := core.Mission{ID: fmt.Sprintf("job%d", i), Revision: 1, Generation: 1}
				request, cancel := context.WithCancelCause(t.Context())
				defer cancel(nil)
				calls[m.ID] = request
				defer w.join(scope, m, false, cancel, check)()
			}
			time.Sleep(watchPeriod)
			synctest.Wait()
			if fail && checked != 2 || !fail && (checked != total/core.MaxPoolSlots || len(first)+len(later) != total) {
				t.Fatal("missing or duplicate reads", checked)
			}
			for id, c := range calls {
				want := observed.ErrRevoked
				if fail && !first[id] {
					want = observed.ErrControlRead
				}
				if context.Cause(c) != want {
					t.Fatalf("call %s: %v, want %v", id, context.Cause(c), want)
				}
			}
		})
	}
}

func TestStopSnapshotReportsOnlyItsOwnLiveCalls(t *testing.T) {
	var w watchers
	key := core.Watch{Mission: "one", Generation: 1, Revision: 1}
	calls := make([]*watchedCall, core.MaxReturnBatch+1)
	g := &watchGroup{calls: map[core.Watch]map[*watchedCall]struct{}{key: {}}}
	for i := range calls {
		calls[i] = &watchedCall{}
		g.calls[key][calls[i]] = struct{}{}
	}
	// One finished during the poll. A replacement has the same watch key.
	delete(g.calls[key], calls[0])
	replacement := &watchedCall{}
	g.calls[key][replacement] = struct{}{}
	w.trackStop(g, key, calls)
	d := calls[1].drain
	w.trackStop(g, key, calls)
	if d == nil || d.count != core.MaxReturnBatch || calls[0].drain != nil || replacement.drain != nil {
		t.Fatal("wrong snapshot")
	}
	for i, c := range calls[1:] {
		if c.drain != d || d.left() != (i == core.MaxReturnBatch-1) {
			t.Fatal("missing or duplicate return")
		}
	}
	if d.pending != 0 {
		t.Fatal("missing return")
	}
}
