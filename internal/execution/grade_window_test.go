package execution

import (
	"context"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/workset"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

func TestGradeWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := Engine{Slots: 1400}
		j := core.Job{Scope: core.Scope{Tenant: "first", Space: "space"}, Mission: core.Mission{Mode: core.Evaluation}, Matrix: &workset.Matrix{}, Task: core.Task{Pack: &workset.Entry{}}}
		out := core.Outcome{Action: core.Action{Kind: "grade"}, Grade: &workset.Grade{}}
		var allowed []func()
		for range submittingGrades {
			leave := e.admitGrade(t.Context(), j, out)
			if leave == nil {
				t.Fatal("ineligible")
			}
			allowed = append(allowed, leave)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		waiting := make(chan func(), 1)
		go func() { waiting <- e.admitGrade(ctx, j, out) }()
		synctest.Wait()
		if len(waiting) > 0 {
			t.Fatal("over-admitted")
		}
		peer := j
		peer.Scope.Tenant = "second"
		other := e.admitGrade(t.Context(), peer, out)
		if other == nil {
			t.Fatal("peer blocked")
		}
		other()
		cancel()
		if release := <-waiting; release != nil {
			t.Fatal("cancellation took a slot")
		}
		cancelNow, stop := context.WithCancel(t.Context())
		stop()
		if e.admitGrade(cancelNow, j, out) != nil {
			t.Fatal("cancelled job admitted")
		}
		var wg sync.WaitGroup
		var active, finished atomic.Int32
		active.Store(submittingGrades)
		for range e.Slots {
			wg.Go(func() {
				done := e.admitGrade(t.Context(), j, out)
				if done == nil {
					t.Error("missing permit")
					return
				}
				if active.Add(1) > submittingGrades {
					t.Error("overflow")
				}
				active.Add(-1)
				done()
				finished.Add(1)
			})
		}
		synctest.Wait()
		if finished.Load() != 0 {
			t.Fatal("leaked permits")
		}
		for _, release := range allowed {
			active.Add(-1)
			release()
		}
		wg.Wait()
		if len(e.grades.lanes) != 0 || active.Load() != 0 || int(finished.Load()) != e.Slots {
			t.Fatal("unfinished")
		}
	})
}

func TestGradeEligibility(t *testing.T) {
	j := core.Job{Scope: core.Scope{Tenant: "first", Space: "space"}, Mission: core.Mission{Mode: core.Evaluation}, Matrix: &workset.Matrix{}, Task: core.Task{Pack: &workset.Entry{}}}
	out := core.Outcome{Action: core.Action{Kind: "grade"}, Grade: &workset.Grade{}}
	for i, change := range []func(*core.Job, *core.Outcome, *Engine){
		func(x *core.Job, _ *core.Outcome, _ *Engine) { x.Matrix = nil },
		func(x *core.Job, _ *core.Outcome, _ *Engine) { x.Task.Pack = nil },
		func(x *core.Job, _ *core.Outcome, _ *Engine) { x.Request = &core.ModelRequest{} },
		func(x *core.Job, _ *core.Outcome, _ *Engine) { x.Reservation = 1 },
		func(x *core.Job, _ *core.Outcome, _ *Engine) { x.Mission.Mode = core.Connected },
		func(_ *core.Job, r *core.Outcome, _ *Engine) { r.Charge = 1 },
		func(_ *core.Job, r *core.Outcome, _ *Engine) { r.Uncertain = true },
		func(_ *core.Job, r *core.Outcome, _ *Engine) { r.Failure = "stop" },
		func(_ *core.Job, r *core.Outcome, _ *Engine) { r.Grade = nil },
		func(_ *core.Job, r *core.Outcome, _ *Engine) { r.Action.Kind = "report" },
		func(_ *core.Job, _ *core.Outcome, e *Engine) { e.Slots = submittingGrades },
	} {
		x, r, e := j, out, &Engine{Slots: 1400}
		change(&x, &r, e)
		if e.admitGrade(t.Context(), x, r) != nil {
			t.Fatalf("queue affected unrelated job %d", i)
		}
	}
}
