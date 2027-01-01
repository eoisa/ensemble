package core

import (
	"errors"
	"testing"
)

func TestTaskPhases(t *testing.T) {
	store := database(t)
	p := seed(t, store)
	const ref = "3f889d94-747c-48af-a1e4-f879cb4c70de"
	const subject = "ad6364ad-18a7-4e8c-a625-6faf45384869"
	plan := WorkflowPlan{Kind: "task.plan", Goal: ref, Task: &TaskStage{Phase: "plan"}, Result: "plan", Deliverable: "strategy", Budget: 50,
		Steps: []WorkflowStep{{ID: "plan", Role: "Coordinator", Tool: "task.plan", Permission: "task.reason", Input: ref, Timeout: 180, Maximum: 50}}}
	create := func(app string, plan WorkflowPlan, want error) string {
		t.Helper()
		var id string
		err := store.Write(t.Context(), p, func(tx *Tx) error { r, e := tx.CreateWorkflow(app, plan); id = r.ID; return e })
		if !errors.Is(err, want) {
			t.Fatalf("create %s: %v, want %v", plan.Kind, err, want)
		}
		return id
	}
	send := func(id, step, action, lease, value string, want error) {
		t.Helper()
		cmd := WorkflowCommand{Generation: 1, Step: step, Action: action, Lease: lease, Text: value, Accepted: action == "complete"}
		err := store.Write(t.Context(), p, func(tx *Tx) error { _, e := tx.CommandWorkflow("host", id, cmd); return e })
		if !errors.Is(err, want) {
			t.Fatalf("%v: %v, want %v", cmd, err, want)
		}
	}
	finish := func(id, step string) {
		t.Helper()
		lease := ID("lease")
		send(id, step, "claim", lease, "", nil)
		send(id, step, "complete", lease, "private text", ErrInvalid)
		send(id, step, "complete", lease, subject, nil)
	}
	a := create("host", plan, nil)
	send(a, "", "steer", "", "changed", ErrDenied)
	run := WorkflowPlan{Kind: "task.run", Goal: ref, Task: &TaskStage{Phase: "run", Parent: a, Subject: subject}, Result: "draft", Reviewer: "review", Deliverable: "email", Budget: 100, Steps: []WorkflowStep{
		{ID: "draft", Role: "Lead", Tool: "task.draft", Permission: "task.reason", Input: ref, Timeout: 180, Maximum: 50},
		{ID: "review", Role: "Independent-reviewer", Tool: "task.review", Permission: "task.reason", Input: ref, Timeout: 180, Maximum: 50, Depends: []string{"draft"}},
	}}
	create("host", run, ErrDenied)
	finish(a, "plan")
	create("other", run, ErrMissing)
	run.Task.Subject = ref
	create("host", run, ErrDenied)
	run.Task.Subject = subject
	run.Steps[1].Role = "Lead"
	create("host", run, ErrInvalid)
	run.Steps[1].Role = "Independent-reviewer"
	run.Steps[0].Write = true
	create("host", run, ErrInvalid)
	run.Steps[0].Write = false
	b := create("host", run, nil)
	effect := WorkflowPlan{Kind: "task.action", Goal: ref, Task: &TaskStage{Phase: "action", Parent: b, Subject: subject}, Result: "effect", Deliverable: "email.send", Steps: []WorkflowStep{
		{ID: "effect", Role: "Operator", Tool: "task.email.send", Permission: "task.email.send", Input: ref, Timeout: 180, Write: true},
	}}
	finish(b, "draft")
	create("host", effect, ErrDenied)
	finish(b, "review")
	effect.Steps[0].Write = false
	create("host", effect, ErrInvalid)
	effect.Steps[0].Write = true
	x, y := create("host", effect, nil), create("host", effect, nil)
	send(x, "effect", "claim", ID("lease"), "", ErrConflict)
	send(x, "effect", "approve", "", "", nil)
	send(y, "effect", "approve", "", "", nil)
	lease := ID("lease")
	send(x, "effect", "claim", lease, "", nil)
	send(y, "effect", "claim", ID("lease"), "", ErrTaskDispatched)
	send(x, "effect", "fail", lease, "", nil)
	create("host", effect, ErrTaskDispatched)
	if err := store.View(t.Context(), p, func(tx *Tx) error {
		parent, err := tx.Workflow("host", b)
		if parent.Effects["email.send"] != x {
			t.Fatal("missing durable write fence")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
