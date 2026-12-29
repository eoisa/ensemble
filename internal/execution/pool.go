package execution

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
)

type picker func(context.Context, core.Scope, int) ([]func() error, error)
type lane struct {
	scope                  core.Scope
	queued, picking, again bool
}
type update struct {
	lane   *lane
	free   int
	picked bool
	more   bool
}

// At most one picker per workspace. A slow workspace or a frozen database
// row must not serialize the other customers in this process. Reserve a
// bounded share of the process slots before entering the database. Return
// unused reservations at once and recycle each busy slot independently.
func runPool(ctx context.Context, scopes []core.Scope, slots int, signal <-chan struct{}, hints <-chan core.Scope, pick picker) {
	if len(scopes) == 0 || slots <= 0 {
		return
	}
	lanes := make(map[core.Scope]*lane, len(scopes))
	for _, scope := range scopes {
		lanes[scope] = &lane{scope: scope}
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
	available, picking := slots, 0
	scan()
	for ctx.Err() == nil {
		for available > 0 && len(queue) > 0 && picking < maxPickers && ctx.Err() == nil {
			l := queue[0]
			queue = queue[1:]
			l.queued = false
			l.picking = true
			picking++
			n := min(burst, available)
			available -= n
			wg.Go(func() {
				work, err := pick(ctx, l.scope, n)
				if err != nil && !errors.Is(err, core.ErrIdle) && ctx.Err() == nil {
					slog.Error("scheduler failed", "error", err)
				}
				send(update{lane: l, free: n - len(work), picked: true, more: len(work) > 0})
				for _, launch := range work {
					wg.Go(func() {
						if err := launch(); err != nil && !errors.Is(err, core.ErrStale) && ctx.Err() == nil {
							slog.Error("turn failed", "error", err)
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
		case u := <-updates:
			available += u.free
			if u.picked {
				u.lane.picking = false
				picking--
				u.more = u.more || u.lane.again
				u.lane.again = false
			}
			if u.more {
				schedule(u.lane)
			}
		}
	}
}
