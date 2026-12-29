package execution

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
)

type Engine struct {
	Store   *core.Store
	Scopes  []core.Scope
	Slots   int
	Pricing core.Pricing
	Perform func(context.Context, core.Job) core.Outcome
	Publish func(context.Context, core.Dispatch) core.Result
	Delay   time.Duration
	Signal  chan struct{}
}

func (e *Engine) Wake() {
	select {
	case e.Signal <- struct{}{}:
	default:
	}
}
func (e *Engine) price(scope core.Scope, m core.Mission, x core.Task) (core.Quote, error) {
	if m.Mode == core.Local && m.LocalModel == "" {
		return LocalPricing(scope, m, x)
	}
	if e.Pricing == nil {
		return core.Quote{}, core.ErrDenied
	}
	return e.Pricing(scope, m, x)
}

// Run uses Postgres as the authority. Queue deliveries are hints. Losing a
// notification increases latency by at most the reconciliation interval.
func (e *Engine) Run(ctx context.Context) {
	if e.Slots < 1 {
		e.Slots = 4
	}
	slots := make(chan struct{}, e.Slots)
	var wg sync.WaitGroup
	defer wg.Wait()
	poll := time.NewTicker(1200 * time.Millisecond)
	defer poll.Stop()
	next := 0
	e.Wake()
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.Signal:
		case <-poll.C:
		}
		for len(slots) < cap(slots) && ctx.Err() == nil {
			anyWork := false
			for range e.Scopes {
				scope := e.Scopes[next%len(e.Scopes)]
				next++
				limit := min(core.MaxBatch, cap(slots)-len(slots), max(1, e.Slots/len(e.Scopes)))
				batch, err := e.pick(ctx, scope, limit)
				if err != nil {
					if !errors.Is(err, core.ErrIdle) && ctx.Err() == nil {
						slog.Error("scheduler failed", "error", err)
					}
					continue
				}
				for _, launch := range batch {
					slots <- struct{}{}
					wg.Go(func() {
						defer func() { <-slots; e.Wake() }()
						if err := launch(); err != nil && !errors.Is(err, core.ErrStale) && ctx.Err() == nil {
							slog.Error("turn failed", "error", err)
						}
					})
				}
				anyWork = true
				break
			}
			if !anyWork {
				break
			}
		}
	}
}
func (e *Engine) pick(ctx context.Context, scope core.Scope, limit int) ([]func() error, error) {
	d, err := e.Store.NextEffect(ctx, scope)
	if err == nil {
		return []func() error{func() error {
			call, cancel := context.WithTimeout(ctx, 60*time.Second)
			defer cancel()
			var r core.Result
			if d.Mission.Mode == core.Local {
				r = LocalPublish(d)
			} else if e.Publish != nil {
				r = e.Publish(call, d)
			} else {
				r = core.Result{Failed: true, Detail: "External publication is disabled"}
			}
			end, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer done()
			return e.Store.Confirm(end, d, r)
		}}, nil
	}
	if !errors.Is(err, core.ErrIdle) {
		return nil, err
	}
	jobs, err := e.Store.ClaimBatch(ctx, scope, e.price, limit)
	if err != nil {
		return nil, err
	}
	result := make([]func() error, len(jobs))
	for i, job := range jobs {
		result[i] = func() error { return e.turn(ctx, job) }
	}
	return result, nil
}
func (e *Engine) Step(ctx context.Context, scope core.Scope) error {
	f, err := e.pick(ctx, scope, 1)
	if err != nil {
		return err
	}
	return f[0]()
}
func (e *Engine) turn(ctx context.Context, j core.Job) error {
	call, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	if err := e.Store.Renew(call, j); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(core.Lease / 3)
		defer ticker.Stop()
		for {
			select {
			case <-call.Done():
				return
			case <-ticker.C:
				if e.Store.Renew(call, j) != nil {
					cancel()
					return
				}
			}
		}
	}()
	var out core.Outcome
	if j.Mission.Mode == core.Local && j.Mission.LocalModel == "" {
		if e.Delay > 0 {
			select {
			case <-time.After(e.Delay):
			case <-call.Done():
			}
		}
		out = Local(call, j)
	} else if e.Perform != nil {
		out = e.Perform(call, j)
	} else {
		out = core.Outcome{Failure: "No approved provider"}
	}
	cancel()
	<-done
	end, finish := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer finish()
	return e.Store.Complete(end, j, out)
}
