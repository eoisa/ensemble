package execution

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/servicelog"
)

type picker func(context.Context, core.Scope, int) ([]func() error, error)
type lane struct {
	scope                  core.Scope
	assigned               int
	queued, picking, again bool
}
type update struct {
	lane   *lane
	free   int
	start  int
	picked bool
	more   bool
}

// A shared pool with enough capacity keeps one place per customer. A
// customer can spend its own place on any workspace and borrow all surplus,
// but never the final free place of an idle peer. Capacity smaller than the
// number of customers must use queue rotation alone.
type places struct {
	free, idle int
	held       map[string]int
}

func newPlaces(limit, customers int) places {
	p := places{free: limit}
	if customers > 1 && limit >= customers {
		p.idle = customers
		p.held = make(map[string]int, customers)
	}
	return p
}
func (p places) available(tenant string) int {
	n := p.free - p.idle
	if p.held != nil && p.held[tenant] == 0 {
		n++
	}
	return n
}
func (p *places) take(tenant string, n int) {
	p.free -= n
	if p.held != nil {
		if p.held[tenant] == 0 {
			p.idle--
		}
		p.held[tenant] += n
	}
}
func (p *places) release(tenant string, n int) {
	if n == 0 {
		return
	}
	p.free += n
	if p.held != nil {
		p.held[tenant] -= n
		if p.held[tenant] == 0 {
			p.idle++
		}
	}
}

// At most one picker per workspace. A slow workspace or a frozen database
// row must not serialize the other customers in this process. Reserve a
// bounded share of the process slots before entering the database. Return
// unused reservations at once and recycle each busy slot independently.
func runPool(ctx context.Context, scopes []core.Scope, slots int, signal <-chan struct{}, hints <-chan core.Scope, pick picker) {
	runWithSamples(ctx, scopes, slots, signal, hints, pick, nil)
}
func runWithSamples(ctx context.Context, scopes []core.Scope, slots int, signal <-chan struct{}, hints <-chan core.Scope, pick picker, reports chan<- processSample) {
	if len(scopes) == 0 || slots <= 0 {
		return
	}
	tenants := make(map[string]struct{})
	lanes := make(map[core.Scope]*lane, len(scopes))
	for _, scope := range scopes {
		lanes[scope] = &lane{scope: scope}
		tenants[scope.Tenant] = struct{}{}
	}
	queue := make([]*lane, 0, len(lanes))
	schedule := func(l *lane) {
		if l == nil || l.queued {
			return
		}
		if l.picking {
			l.again = true
			return
		}
		l.queued = true
		queue = append(queue, l)
	}
	scan := func() {
		for _, scope := range scopes {
			schedule(lanes[scope])
		}
	}
	const maxPickers = 8
	burst := min(core.MaxBatch, max(1, slots/len(lanes)))
	updates := make(chan update, slots+maxPickers)
	send := func(u update) {
		select {
		case updates <- u:
		case <-ctx.Done():
		}
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	poll := time.NewTicker(1200 * time.Millisecond)
	defer poll.Stop()
	workers := newPlaces(slots, len(tenants))
	pickers := newPlaces(maxPickers, len(tenants))
	var nextReport time.Time
	sample := func() {
		if reports == nil {
			return
		}
		now := time.Now()
		if now.Before(nextReport) {
			return
		}
		// Keep the receiver off the scheduling path. Never deliver a backlog
		// of old capacity reports after a stall.
		current := processSample{at: now, assigned: make(map[core.Scope]int, len(lanes))}
		for scope, l := range lanes {
			current.assigned[scope] = l.assigned
		}
		select {
		case reports <- current:
			nextReport = now.Add(8 * time.Second)
		default:
		}
	}
	scan()
	sample()
	for ctx.Err() == nil {
		for workers.free > 0 && len(queue) > 0 && pickers.free > 0 && ctx.Err() == nil {
			// Leave saturated tenants in place. A later eligible workspace can use
			// its own reserve immediately without reordering other entries.
			i := 0
			for i < len(queue) {
				tenant := queue[i].scope.Tenant
				if workers.available(tenant) > 0 && pickers.available(tenant) > 0 {
					break
				}
				i++
			}
			if i == len(queue) {
				break
			}
			l := queue[i]
			if i == 0 {
				queue = queue[1:]
			} else {
				queue = append(queue[:i], queue[i+1:]...)
			}
			l.queued = false
			l.picking = true
			tenant := l.scope.Tenant
			n := min(burst, workers.available(tenant))
			pickers.take(tenant, 1)
			workers.take(tenant, n)
			wg.Go(func() {
				work, err := pick(ctx, l.scope, n)
				if err != nil && !errors.Is(err, core.ErrIdle) && ctx.Err() == nil {
					slog.Error("scheduler failed", "cause", servicelog.Cause(err))
				}
				send(update{lane: l, free: n - len(work), start: len(work), picked: true, more: len(work) > 0})
				for _, launch := range work {
					wg.Go(func() {
						if err := launch(); err != nil && !errors.Is(err, core.ErrStale) && ctx.Err() == nil {
							slog.Error("turn failed", "cause", servicelog.Cause(err))
						}
						send(update{lane: l, free: 1, more: true})
					})
				}
			})
		}
		select {
		case <-ctx.Done():
			return
		case <-signal:
			scan()
		case scope := <-hints:
			schedule(lanes[scope])
		case <-poll.C:
			scan()
			sample()
		case u := <-updates:
			tenant := u.lane.scope.Tenant
			workers.release(tenant, u.free)
			if u.picked {
				u.lane.assigned += u.start
				u.lane.picking = false
				pickers.release(tenant, 1)
				u.more = u.more || u.lane.again
				u.lane.again = false
			} else {
				u.lane.assigned -= u.free
			}
			if u.more {
				schedule(u.lane)
			}
		}
	}
}
