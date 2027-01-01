package core

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/workset"
)

func TestMatrixHeartbeat(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id, _ := registerMatrix(t, s, p)
	ctx := t.Context()
	jobs, err := s.ClaimBatch(ctx, p.Scope, evaluationPrice, 4)
	if err != nil || len(jobs) != 4 {
		t.Fatal(err)
	}
	stamp, err := s.CheckIn(ctx, jobs)
	if err != nil {
		t.Fatal(err)
	}
	checkPace := func(ungraded, provisional, graded, noPage int) {
		t.Helper()
		err := s.View(ctx, p, func(tx *Tx) error {
			m, err := tx.Mission(id)
			if err != nil {
				return err
			}
			result, err := tx.MatrixPace(m)
			if err != nil {
				return err
			}
			if result.Unexpired != ungraded || result.NoPage != noPage || result.Reported != provisional || result.Graded != graded || result.Jobs != 4 || result.Expired != 0 || result.Unassigned != 0 || result.Assessed != 0 || result.Behind != 0 || result.Progress == nil || result.Mission != id || result.Generation != m.Generation {
				t.Fatal("wrong coverage", result)
			}
			if provisional == 672 && (result.Progress.Low != 2500 || result.Progress.Median != 2500 || result.Progress.High != 7500) {
				t.Fatal(result.Progress)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	checkPace(4, 0, 0, 4)
	next := slices.Clone(jobs)
	next[0].PageCases = 96
	next[1].PageCases = 192
	next[2].PageCases = 288
	if _, err := s.CheckIn(ctx, next); !errors.Is(err, ErrInvalid) {
		t.Fatal("preflight counted", err)
	}
	for _, bad := range []int{-1, 17, 95, 384, 385, 768} {
		next[3].PageCases = bad
		if err := s.RenewBatch(ctx, next); !errors.Is(err, ErrInvalid) {
			t.Fatal("invalid checkpoint accepted", bad, err)
		}
		if inspect(t, s, p, id).Mission.Partial != nil {
			t.Fatal("rollback missed earlier jobs")
		}
	}
	next[3].PageCases = 96
	if err := s.RenewBatch(ctx, next); err != nil {
		t.Fatal(err)
	}
	d := inspect(t, s, p, id)
	if d.Mission.Partial == nil || d.Mission.Partial.Jobs != 4 || d.Mission.Partial.Cases != 672 || d.Mission.Tally != nil || d.Counts.Accepted != 0 {
		t.Fatal(d.Mission)
	}
	checkPace(4, 672, 0, 0)
	if err := s.RenewBatch(ctx, next); err != nil {
		t.Fatal(err)
	}
	next[0].PageCases = 288
	next[1].PageCases = 96
	if err := s.RenewBatch(ctx, next); !errors.Is(err, ErrInvalid) {
		t.Fatal("accepted regression", err)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		if m.Partial.Cases != 672 || !m.Partial.At.Equal(d.Mission.Partial.At) {
			t.Fatal("duplicate count")
		}
		var n int
		if !tx.read("SELECT count(*) FROM ensemble.events WHERE mission=$1 AND data->>'kind'='evaluation.progress'", &n, id) || n != 1 {
			t.Fatal("events", n)
		}
		summary, _ := tx.answer(m, "How many cases are in progress?")
		if !strings.Contains(summary, "672") || !strings.Contains(summary, "unfinished") {
			t.Fatal(summary)
		}
		activity, err := tx.Activity(m)
		if err != nil || activity.Summary.Peak != 0 || activity.Summary.Coverage == nil || activity.Summary.Coverage.Finished.Jobs != 0 {
			t.Fatal("ungraded work credited", activity, err)
		}
		return nil
	})
	settle := func(j Job) Outcome {
		o := Outcome{Clock: stamp, Action: Action{Kind: "grade"}, Grade: &workset.Grade{Entry: *j.Task.Pack, Checker: j.Mission.Corpus.Checker, Passed: 374}}
		for range j.Task.Pack.Count {
			o.Tests[0].Output(time.Now())
		}
		return o
	}
	if err := s.CompleteGrades(ctx, jobs[:2], []Outcome{settle(jobs[0]), settle(jobs[1])}); err != nil {
		t.Fatal(err)
	}
	if err := s.Complete(ctx, jobs[2], settle(jobs[2])); err != nil {
		t.Fatal(err)
	}
	d = inspect(t, s, p, id)
	checkPace(1, 96, 3, 0)
	if d.Mission.Partial == nil || d.Mission.Partial.Cases != 96 || d.Mission.Partial.Jobs != 1 || d.Mission.Tally.Cases != 1152 {
		t.Fatal(d.Mission)
	}
	runCommand(t, s, p, id, Control{Action: "pause"})
	if err := s.RenewBatch(ctx, next[3:]); !errors.Is(err, ErrStale) {
		t.Fatal("resurrection", err)
	}
	d = inspect(t, s, p, id)
	if d.Mission.Partial != nil || d.Mission.Tally.Cases != 1152 {
		t.Fatal(d.Mission)
	}
	for _, x := range d.Tasks {
		if x.Partial != 0 {
			t.Fatal("stale worker", x.ID)
		}
	}
	runCommand(t, s, p, id, Control{Action: "resume"})
	j, err := s.Claim(ctx, p.Scope, evaluationPrice)
	if err != nil || j.Task.Partial != 0 {
		t.Fatal(err)
	}
	if _, err := s.CheckIn(ctx, []Job{j}); err != nil {
		t.Fatal(err)
	}
	h := j
	h.PageCases = 96
	if err := s.Renew(ctx, h); err != nil {
		t.Fatal(err)
	}
	if err := s.Complete(ctx, j, Outcome{Failure: "incomplete job"}); err != nil {
		t.Fatal(err)
	}
	d = inspect(t, s, p, id)
	if d.Mission.Partial != nil || d.Mission.State != "blocked" || d.Mission.Tally.Cases != 1152 {
		t.Fatal(d.Mission)
	}
}

func TestMatrixHeartbeatExpiry(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id, _ := registerMatrix(t, s, p)
	j, err := s.Claim(t.Context(), p.Scope, evaluationPrice)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckIn(t.Context(), []Job{j}); err != nil {
		t.Fatal(err)
	}
	j.PageCases = 192
	if err := s.Renew(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		var x Task
		if !tx.get("tasks", j.Task.ID, &x) || x.Partial != 192 {
			t.Fatal("task sample")
		}
		x.Until = tx.Now.Add(-time.Millisecond)
		tx.putTask(&x)
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		tx.expire(&m)
		if m.Partial != nil || m.Tally != nil {
			t.Fatal("stale count")
		}
		return nil
	})
	if err := s.Renew(t.Context(), j); !errors.Is(err, ErrStale) {
		t.Fatal("stale lease", err)
	}
}
