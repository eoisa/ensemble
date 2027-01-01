package core

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func builderAttempt(m Mission, name string, when time.Time, turn int) (Task, Artifact) {
	x := Task{ID: name, Parent: "task_lead", Grant: Grant{Target: "src/keep_private.js"}, Attempt: "attempt_" + name, Mission: m.ID, Revision: m.Revision, Role: "builder", State: "accepted", Failures: 2, Turn: turn, Created: when, Output: "secret wording"}
	a := Artifact{ID: "artifact_" + name, Mission: m.ID, Revision: m.Revision, Task: name, Author: x.Attempt, Kind: "finding", Body: "private report", Created: when.Add(time.Second)}
	return x, a
}
func TestBuilderHistoryEvidence(t *testing.T) {
	m := Mission{ID: "mission_abc", Revision: 2}
	now := time.Now()
	a, report := builderAttempt(m, "start", now, 4)
	b, again := builderAttempt(m, "new", now.Add(2*time.Second), 5)
	total := builderHistory(m, []Task{b, a}, []Artifact{again, report, report})
	if total != (builderReview{Scoped: 2, Reports: 2, Followups: 1, Turns: 5, Again: 1}) {
		t.Fatal(total)
	}
	for label, change := range map[string]func(*Task, *Artifact, *Task){
		"other user mission": func(x *Task, _ *Artifact, _ *Task) { x.Mission = "other" },
		"other revision":     func(_ *Task, f *Artifact, _ *Task) { f.Revision-- },
		"different effort":   func(_ *Task, f *Artifact, _ *Task) { f.Author = "not_the_attempt" },
		"earlier":            func(x *Task, f *Artifact, _ *Task) { f.Created = x.Created.Add(-time.Second) },
		"no scope":           func(x *Task, _ *Artifact, _ *Task) { x.Grant.Target = "" },
		"different file":     func(_ *Task, _ *Artifact, y *Task) { y.Grant.Target = "different.js" },
		"sibling planner":    func(_ *Task, _ *Artifact, y *Task) { y.Parent = "other" },
		"concurrent":         func(_ *Task, f *Artifact, y *Task) { y.Created = f.Created },
		"verdict":            func(_ *Task, f *Artifact, _ *Task) { f.Kind = "verdict" },
		"patch":              func(_ *Task, f *Artifact, _ *Task) { f.Kind = "patch" },
		"ordinary report":    func(x *Task, _ *Artifact, _ *Task) { x.Failures = 1 },
		"unfinished":         func(x *Task, _ *Artifact, _ *Task) { x.State = "running" },
		"not builder":        func(_ *Task, _ *Artifact, y *Task) { y.Role = "reviewer" },
	} {
		x, f, y := a, report, b
		change(&x, &f, &y)
		if r := builderHistory(m, []Task{x, y}, []Artifact{f}); r.Followups != 0 || r.Turns != 0 || r.Again != 0 {
			t.Errorf("%s: %+v", label, r)
		}
	}
}
func TestBuilderHistoryAnswer(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 5*Micro, false)
	mustWrite(t, s, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		m.Deliverable = "change"
		tx.putMission(&m)
		// The first finding must be included beyond the visible evidence page.
		for i := range 19 {
			x, a := builderAttempt(m, ID("task"), tx.Now.Add(time.Duration(2*i-40)*time.Second), 4)
			if i != 0 && i != 18 {
				a.Kind = "other"
				x.Role = "analyst"
			}
			tx.putTask(&x)
			tx.save("artifacts", a.ID, a, id)
		}
		return tx.failure
	})
	text := "Are builders repeating themselves?"
	q := snapshotFor(t, s, p, id, text)
	msg := questionAnswer(t, s, p, id, q)
	for _, want := range []string{"2 individual file assignments", "4 recorded builder turns", "1 also ended"} {
		if !strings.Contains(msg.Text, want) {
			t.Fatal(msg.Text)
		}
	}
	for _, secret := range []string{"keep_private", "secret wording", "private report"} {
		if strings.Contains(msg.Text, secret) {
			t.Fatal("disclosed detail")
		}
	}
	stale := snapshotFor(t, s, p, id, "Did the lead reassign the same file?")
	stale.snapshot.at = stale.snapshot.at.Add(-time.Minute)
	if body := questionAnswer(t, s, p, id, stale).Text; strings.Contains(body, "recorded builder turns") {
		t.Fatal("old result reused")
	}
	q.Text = "Did a builder get stuck?"
	if err := s.View(t.Context(), Principal{p.Scope, "sam"}, func(tx *Tx) error { return tx.PrepareQuestion(ID("ask"), id, &q) }); !errors.Is(err, ErrDenied) || q.snapshot != nil {
		t.Fatalf("unauthorized answer: %v", err)
	}
	if (Question{Text: "Does the file pass the checks?"}).NeedsSnapshot() {
		t.Fatal("ordinary test question rerouted")
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		for range 257 {
			x, _ := builderAttempt(m, ID("task"), tx.Now, 2)
			tx.putTask(&x)
		}
		return tx.failure
	})
	large := snapshotFor(t, s, p, id, text)
	if body := questionAnswer(t, s, p, id, large).Text; !strings.Contains(body, "complete count") || strings.Contains(body, "recorded builder turns") {
		t.Fatal(body)
	}
}

func TestBuilderHistorySingular(t *testing.T) {
	r := builderReview{Scoped: 1, Reports: 0, Unscoped: 1}
	if got := r.explanation(); !strings.Contains(got, "1 individual file assignment.") || !strings.Contains(got, "1 builder assignment missing") || strings.Contains(got, "follow-up") {
		t.Fatal(got)
	}
	r.Scoped = 2
	r.Reports = 1
	r.Followups = 1
	r.Turns = 1
	if got := r.explanation(); !strings.Contains(got, "1 later assignment for the same file") || !strings.Contains(got, "1 recorded builder turn.") || !strings.Contains(got, "0 also ended") {
		t.Fatal(got)
	}
}

func TestBuilderHistoryFindingsWithoutFailures(t *testing.T) {
	m := Mission{ID: "m", Revision: 1}
	now := time.Now()
	a, first := builderAttempt(m, "start", now, 2)
	b, second := builderAttempt(m, "next", now.Add(2*time.Second), 4)
	c, third := builderAttempt(m, "again", now.Add(4*time.Second), 2)
	a.Failures, c.Failures = 0, 0
	r := builderHistory(m, []Task{c, b, a}, []Artifact{second, first, third, first})
	if r.NoFailures != (repeatedFindings{Reports: 2, Followups: 2, Turns: 6, Again: 1}) || r.Shared != 1 || r.Followups != 1 || r.Turns != 2 {
		t.Fatal(r)
	}
	msg := r.explanation()
	for _, s := range []string{"2 findings with no recorded failures", "2 later assignments", "6 recorded builder turns", "1 also ended in a finding with no recorded failures", "One later assignment appears in both groups."} {
		if !strings.Contains(msg, s) {
			t.Fatal(msg)
		}
	}
	if single := builderHistory(m, []Task{a}, []Artifact{first}).explanation(); !strings.Contains(single, "No lead reassigned a file after one of those findings.") {
		t.Fatal(single)
	}
	if strings.Contains(msg, "private") {
		t.Fatal(msg)
	}
	for k, change := range map[string]func(*Task, *Artifact, *Task){
		"unrelated parent": func(_ *Task, _ *Artifact, c *Task) { c.Parent = "other" },
		"other task":       func(_ *Task, f *Artifact, _ *Task) { f.Task = "unknown" },
		"other author":     func(_ *Task, f *Artifact, _ *Task) { f.Author = "wrong" },
		"future revision":  func(_ *Task, f *Artifact, _ *Task) { f.Revision++ },
		"other mission":    func(_ *Task, f *Artifact, _ *Task) { f.Mission = "n" },
		"other file":       func(_ *Task, _ *Artifact, c *Task) { c.Grant.Target = "x.js" },
		"another turn":     func(a *Task, _ *Artifact, _ *Task) { a.Failures = 1 },
		"missing start":    func(a *Task, _ *Artifact, _ *Task) { a.Created = time.Time{} },
		"parallel":         func(_ *Task, f *Artifact, c *Task) { c.Created = f.Created },
		"unaccepted":       func(a *Task, _ *Artifact, _ *Task) { a.State = "running" },
		"non-finding":      func(_ *Task, f *Artifact, _ *Task) { f.Kind = "patch" },
	} {
		x, y, f := a, c, first
		change(&x, &f, &y)
		if r := builderHistory(m, []Task{x, y}, []Artifact{f}); r.NoFailures.Followups != 0 || r.Shared != 0 {
			t.Errorf("%s counted unrelated work %+v", k, r)
		}
	}
}
