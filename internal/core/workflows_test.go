package core

import (
	"errors"
	"testing"
	"time"
)

func nativePlan() WorkflowPlan {
	return WorkflowPlan{Kind: "meeting.brief", Goal: "local-ref", Deliverable: "brief", Result: "draft", Reviewer: "check", Forum: true, Budget: 200, Steps: []WorkflowStep{
		{ID: "draft", Role: "analyst", Tool: "read", Permission: "read", Input: "input", Maximum: 100, Timeout: 120},
		{ID: "check", Role: "reviewer", Tool: "check", Permission: "read", Input: "input", Maximum: 100, Timeout: 120, Depends: []string{"draft"}},
		{ID: "save", Role: "writer", Tool: "save", Permission: "write", Input: "input", Timeout: 90, Write: true, Depends: []string{"check", "draft"}},
	}}
}
func TestWorkflowValidation(t *testing.T) {
	for _, f := range []func(*WorkflowPlan){
		func(p *WorkflowPlan) { p.Budget = 99 },
		func(p *WorkflowPlan) { p.Steps[0].Depends = []string{"check"} },
		func(p *WorkflowPlan) { p.Steps[2].Depends = []string{"draft"} },
		func(p *WorkflowPlan) { p.Steps[1].Depends = nil },
		func(p *WorkflowPlan) { p.Steps[1].ID = p.Result },
		func(p *WorkflowPlan) { p.Steps[1].Timeout = 0 },
		func(p *WorkflowPlan) { p.Steps[1].Maximum = -10 },
		func(p *WorkflowPlan) { p.Reviewer = "missing" },
	} {
		plan := nativePlan()
		f(&plan)
		if plan.validate() == nil {
			t.Fatal("invalid plan accepted", plan)
		}
	}
}
func TestWorkflowAuthority(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	var id string
	if err := s.Write(t.Context(), p, func(tx *Tx) error {
		r, e := tx.CreateWorkflow("owlfred", nativePlan())
		id = r.ID
		return e
	}); err != nil {
		t.Fatal(err)
	}
	for _, who := range []Principal{p, {Scope: p.Scope, User: "sam"}, seed(t, s)} {
		if err := s.View(t.Context(), who, func(tx *Tx) error {
			if _, e := tx.Workflow("other", id); !errors.Is(e, ErrMissing) {
				t.Fatal("another app could read workflow", e)
			}
			if _, e := tx.Workflow("owlfred", id); (e == nil) != (who == p) {
				t.Fatal("workflow isolation", who, e)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	run := func(c WorkflowCommand, want error) {
		t.Helper()
		err := s.Write(t.Context(), p, func(tx *Tx) error { _, e := tx.CommandWorkflow("owlfred", id, c); return e })
		if !errors.Is(err, want) {
			t.Fatalf("%v: %v, want %v", c, err, want)
		}
	}
	a, b, c := ID("lease"), ID("lease"), ID("lease")
	run(WorkflowCommand{Action: "claim", Generation: 1, Step: "check", Lease: b}, ErrConflict)
	run(WorkflowCommand{Action: "claim", Generation: 1, Step: "draft", Lease: a}, nil)
	run(WorkflowCommand{Action: "claim", Generation: 1, Step: "draft", Lease: b}, ErrConflict)
	run(WorkflowCommand{Action: "complete", Generation: 1, Step: "draft", Lease: b, Text: "wrong"}, ErrStale)
	run(WorkflowCommand{Action: "complete", Generation: 1, Step: "draft", Lease: a, Text: "draft", Charge: 101}, ErrInvalid)
	run(WorkflowCommand{Action: "complete", Generation: 1, Step: "draft", Lease: a, Text: "draft", Charge: 30}, nil)
	run(WorkflowCommand{Action: "claim", Generation: 1, Step: "check", Lease: b}, nil)
	run(WorkflowCommand{Action: "complete", Generation: 1, Step: "check", Lease: b, Text: "checked", Accepted: true, Charge: 20}, nil)
	run(WorkflowCommand{Action: "claim", Generation: 1, Step: "save", Lease: c}, ErrConflict)
	run(WorkflowCommand{Action: "approve", Generation: 1, Step: "save"}, nil)
	run(WorkflowCommand{Action: "claim", Generation: 1, Step: "save", Lease: c}, nil)
	run(WorkflowCommand{Action: "complete", Generation: 1, Step: "save", Lease: c, Text: "saved"}, nil)
	run(WorkflowCommand{Action: "stop", Generation: 1}, ErrConflict)
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		w, e := tx.Workflow("owlfred", id)
		if e != nil || w.State != "delivered" || w.Spent != 50 || tx.Workspace.Spent != 50 || len(w.Posts) != 3 {
			t.Fatal("unexpected settlement", w, e)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
func TestWorkflowStopReviewAndFreeze(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	for _, reason := range []string{"stop", "freeze", "expire", "reject", "pause"} {
		if err := s.Write(t.Context(), p, func(tx *Tx) error {
			r, err := tx.CreateWorkflow("owlfred", nativePlan())
			if err != nil {
				return err
			}
			lease := ID("lease")
			exec := func(action string) (Receipt, error) {
				cmd := WorkflowCommand{Action: action, Generation: 1}
				switch action {
				case "claim":
					cmd.Step, cmd.Lease = "draft", lease
				case "complete":
					cmd.Step, cmd.Lease, cmd.Text, cmd.Charge = "draft", lease, "draft", 20
				case "expire":
					cmd.Step = "draft"
				}
				return tx.CommandWorkflow("owlfred", r.ID, cmd)
			}
			if _, err = exec("claim"); err != nil {
				return err
			}
			switch reason {
			case "freeze":
				_, err = tx.Safety(SafetyChange{Action: "freeze", Reason: "review"})
				if err == nil {
					_, err = tx.Safety(SafetyChange{Action: "reopen", Revision: tx.Workspace.Revision, Reason: "reviewed"})
				}
			case "expire":
				tx.Now = tx.Now.Add(time.Hour)
				_, err = exec("expire")
			case "reject":
				if _, err = exec("complete"); err != nil {
					return err
				}
				b := ID("lease")
				if _, err = tx.CommandWorkflow("owlfred", r.ID, WorkflowCommand{Action: "claim", Generation: 1, Step: "check", Lease: b}); err != nil {
					return err
				}
				_, err = tx.CommandWorkflow("owlfred", r.ID, WorkflowCommand{Action: "complete", Generation: 1, Step: "check", Lease: b, Text: "wrong"})
			default:
				_, err = exec(reason)
			}
			if err != nil {
				return err
			}
			if _, err = exec("complete"); err == nil {
				t.Fatal("stale result accepted")
			}
			w, err := tx.Workflow("owlfred", r.ID)
			if err != nil || w.State == "running" || w.State == "delivered" || w.Tasks[2].State == "ready" {
				t.Fatalf("work continued after %s", reason)
			}
			return nil
		}); err != nil {
			t.Fatal(reason, err)
		}
	}
}

func TestWorkflowSharesOwnerAndWorkspaceSlots(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	if err := s.Write(t.Context(), p, func(tx *Tx) error {
		var first string
		for i := 0; i <= 16; i++ {
			app := "one"
			if i == 16 {
				app = "two"
			}
			r, err := tx.CreateWorkflow(app, nativePlan())
			if err != nil {
				return err
			}
			if i == 0 {
				first = r.ID
			}
			_, err = tx.CommandWorkflow(app, r.ID, WorkflowCommand{Action: "claim", Generation: 1, Step: "draft", Lease: ID("lease")})
			if i == 16 {
				if !errors.Is(err, ErrWorkflowBusy) {
					t.Fatal("owner pool was not enforced", err)
				}
			} else if err != nil {
				return err
			}
		}
		if tx.available(Mission{Owner: p.User, Slots: 16}) != 0 || tx.available(Mission{Owner: "sam", Slots: 16}) != 16 {
			t.Fatal("ordinary mission admission ignored owner")
		}
		tx.Workspace.MaxWorkers = 16
		if tx.available(Mission{Owner: "sam", Slots: 16}) != 0 {
			t.Fatal("workspace limit not enforced")
		}
		if _, err := tx.CommandWorkflow("one", first, WorkflowCommand{Action: "stop", Step: "draft", Generation: 1}); !errors.Is(err, ErrInvalid) {
			t.Fatal("misleading stop event was allowed")
		}
		if _, err := tx.CommandWorkflow("one", first, WorkflowCommand{Action: "stop", Generation: 1}); err != nil {
			return err
		}
		if tx.available(Mission{Owner: p.User, Slots: 16}) != 1 {
			t.Fatal("did not release slot")
		}
		tx.Now = tx.Now.Add(time.Hour)
		if tx.available(Mission{Owner: p.User, Slots: 16}) != 16 {
			t.Fatal("expired slots blocked admission")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWorkflowInterruptedWriteCannotReplay(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	if err := s.Write(t.Context(), p, func(tx *Tx) error {
		plan := WorkflowPlan{Kind: "draft", Goal: "local-ref", Deliverable: "draft", Result: "save", Budget: 75, Steps: []WorkflowStep{
			{ID: "save", Role: "editor", Tool: "save", Permission: "write", Write: true, Input: "input", Maximum: 75, Timeout: 120},
		}}
		r, err := tx.CreateWorkflow("one", plan)
		if err != nil {
			return err
		}
		for _, c := range []WorkflowCommand{{Action: "approve", Generation: 1, Step: "save"}, {Action: "claim", Generation: 1, Step: "save", Lease: ID("lease")}, {Action: "pause", Generation: 1}} {
			if _, err := tx.CommandWorkflow("one", r.ID, c); err != nil {
				return err
			}
		}
		w, err := tx.Workflow("one", r.ID)
		if err != nil {
			return err
		}
		if w.State != "failed" || w.Tasks[0].State != "uncertain" || w.Spent != 75 || tx.Workspace.Spent != 75 {
			t.Fatal("interrupted write was not accounted for", w)
		}
		if _, err = tx.CommandWorkflow("one", r.ID, WorkflowCommand{Action: "resume", Generation: w.Generation}); !errors.Is(err, ErrConflict) {
			t.Fatal("uncertain write could resume", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
