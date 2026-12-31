package execution

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/observed"
)

// One poll per busy workspace per process, with one entry per generation
// regardless of fan-out. A missed notification must not keep an external
// call running until its next lease renewal.
const watchPeriod = 750 * time.Millisecond

type checkWatches func(context.Context, core.Scope, []core.Watch) ([]core.Watch, error)

type watchers struct {
	mu     sync.Mutex
	groups map[core.Scope]*watchGroup
}
type watchGroup struct {
	stop  context.CancelFunc
	calls map[core.Watch]map[*watchedCall]struct{}
}
type watchedCall struct {
	cancel context.CancelCauseFunc
	drain  *watchDrain
}

// Track only a large, already observed group. The resulting local timing
// is diagnostic. It cannot change a fence, authorize work or settle a bill.
// A second poll never counts the same client twice, even if it is slow to exit.
type watchDrain struct {
	started        time.Time
	count, pending int
}

func (w *watchers) trackStop(g *watchGroup, key core.Watch, calls []*watchedCall) {
	if len(calls) < core.MaxReturnBatch {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	batch := &watchDrain{started: time.Now()}
	for _, c := range calls {
		if _, ok := g.calls[key][c]; ok && c.drain == nil {
			c.drain = batch
			batch.count++
		}
	}
	batch.pending = batch.count
}

func (d *watchDrain) left() bool {
	if d == nil {
		return false
	}
	d.pending--
	return d.pending == 0 && d.count >= core.MaxReturnBatch
}

func (d *watchDrain) report() {
	end := time.Now()
	slog.Info("interrupted calls returned locally", "calls", d.count, "signalUs", d.started.UnixMicro(), "leftUs", end.UnixMicro(), "elapsedUs", end.Sub(d.started).Microseconds())
}

func (w *watchers) join(scope core.Scope, m core.Mission, publishing bool, cancel context.CancelCauseFunc, check checkWatches) func() {
	key := core.Watch{Mission: m.ID, Generation: m.Generation, Revision: m.Revision, Publishing: publishing}
	c := &watchedCall{cancel: cancel}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.groups == nil {
		w.groups = map[core.Scope]*watchGroup{}
	}
	g := w.groups[scope]
	if g == nil {
		ctx, stop := context.WithCancel(context.Background())
		g = &watchGroup{stop: stop, calls: map[core.Watch]map[*watchedCall]struct{}{}}
		w.groups[scope] = g
		go w.run(ctx, scope, g, check)
	}
	if g.calls[key] == nil {
		g.calls[key] = map[*watchedCall]struct{}{}
	}
	g.calls[key][c] = struct{}{}
	return func() {
		w.mu.Lock()
		if _, ok := g.calls[key][c]; w.groups[scope] != g || !ok {
			w.mu.Unlock()
			return
		}
		drain := c.drain
		report := drain.left()
		delete(g.calls[key], c)
		if len(g.calls[key]) == 0 {
			delete(g.calls, key)
		}
		if len(g.calls) == 0 {
			delete(w.groups, scope)
			g.stop()
		}
		w.mu.Unlock()
		if report {
			drain.report()
		}
	}
}

func (w *watchers) run(ctx context.Context, scope core.Scope, g *watchGroup, check checkWatches) {
	ticker := time.NewTicker(watchPeriod)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.poll(ctx, scope, g, check)
		}
	}
}

func (w *watchers) poll(ctx context.Context, scope core.Scope, g *watchGroup, check checkWatches) {
	w.mu.Lock()
	keys := make([]core.Watch, 0, len(g.calls))
	batches := make(map[core.Watch][]*watchedCall, len(g.calls))
	for k, calls := range g.calls {
		keys = append(keys, k)
		list := make([]*watchedCall, 0, len(calls))
		for call := range calls {
			list = append(list, call)
		}
		batches[k] = list
	}
	w.mu.Unlock()
	if len(keys) == 0 {
		return
	}
	// A broken read path is not a reason to continue spending. Limit the
	// timeout to a single check and settle all late responses independently.
	read, stop := context.WithTimeout(ctx, 2*time.Second)
	// The watcher API bounds each query independently. A large
	// policy pool still has one time limit across all of its missions.
	var revoked []core.Watch
	var err error
	for len(keys) > 0 {
		n := min(core.MaxPoolSlots, len(keys))
		var page []core.Watch
		page, err = check(read, scope, keys[:n])
		revoked = append(revoked, page...)
		if err != nil || read.Err() != nil {
			break
		}
		keys = keys[n:]
	}
	readErr := read.Err()
	stop()
	if ctx.Err() != nil {
		return
	}
	// An explicit revocation has priority over a simultaneous timeout.
	// Only signal the exact calls in the snapshot. A replacement using
	// the same mission key may already be live by the time the read ends.
	for _, key := range revoked {
		w.trackStop(g, key, batches[key])
		for _, c := range batches[key] {
			c.cancel(observed.ErrRevoked)
		}
		delete(batches, key)
	}
	if err == nil && readErr == nil {
		return
	}
	reason := observed.ErrControlRead
	if hostDeadline(readErr, err) {
		reason = observed.ErrControlTimeout
	}
	for _, calls := range batches {
		for _, c := range calls {
			c.cancel(reason)
		}
	}
}
