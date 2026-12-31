package core

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func initialAssumption() Assumption {
	return Assumption{Premise: "Some invitees lose their route after sign-in.", Alternative: "The invitation might already be expired.", Check: "Compare a fresh invitation with an expired one after a login."}
}

func TestAssumptionRecordAndRevision(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 100, true)
	lead := take(t, s, p, 1)
	first := initialAssumption()
	complete(t, s, lead, Action{Kind: "fork", Text: "Trace the sign-in flow first.", Assumption: &first, Team: []Assignment{{Name: "Route", Role: "researcher", Goal: "Trace invitation routing."}}}, 1)
	d := inspect(t, s, p, id)
	note := d.WorkingAssumption
	if note == nil || note.ID != d.Mission.AssumptionID || note.Assumption == nil || *note.Assumption != first || note.Task != lead.Task.ID || note.Attempt != lead.Task.Attempt || note.Author != "lead" || note.Kind != "plan" || d.Counts.Total != 2 || d.Mission.Spent != 1 || len(d.Artifacts) != 0 {
		t.Fatal("missing or overbroad claim", note)
	}
	child := take(t, s, p, 1)
	complete(t, s, child, Action{Kind: "report", Text: "The login drops the intended destination."}, 1)
	next := take(t, s, p, 1)
	if next.Task.ID != lead.Task.ID || next.Task.Attempt == lead.Task.Attempt {
		t.Fatal("wrong return")
	}
	newer := Assumption{Premise: "The post-login redirect overwrites the destination.", Alternative: "An invitation may point to a deleted workspace.", Check: "Verify redirect behavior on a known existing workspace."}
	complete(t, s, next, Action{Kind: "note", Text: "I’ll test redirect handling.", Assumption: &newer}, 1)
	// More than one page of subsequent progress must not erase the current
	// proposal. Historical messages are immutable and can be retrieved separately.
	mustWrite(t, s, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		for n := 0; n < PageSize+3; n++ {
			tx.say(m, "lead", "progress", fmt.Sprintf("Additional check %d", n))
		}
		var historical Message
		if !tx.get("messages", note.ID, &historical) || historical.Assumption == nil || *historical.Assumption != first {
			t.Fatal("old proposal changed")
		}
		_, err = tx.Ask(id, Question{Revision: 1, Text: "What are you assuming? What alternatives did you consider?"})
		return err
	})
	d = inspect(t, s, p, id)
	cur := d.WorkingAssumption
	if cur == nil || cur.Assumption == nil || *cur.Assumption != newer || cur.Attempt != next.Task.Attempt || cur.ID == note.ID || cur.Kind != "progress" || d.Next["messages"] == "" {
		t.Fatal("lost hypothesis")
	}
	found := false
	for _, msg := range d.Messages {
		if msg.Kind == "answer" {
			found = true
			if !strings.Contains(msg.Text, newer.Premise) || !strings.Contains(msg.Text, newer.Alternative) || !strings.Contains(msg.Text, newer.Check) || strings.Contains(msg.Text, first.Premise) {
				t.Fatal(msg.Text)
			}
		}
	}
	if !found {
		t.Fatal("no current reply")
	}
	runCommand(t, s, p, id, Control{Action: "steer", Text: "Review setup instead."})
	d = inspect(t, s, p, id)
	if d.Mission.Revision != 2 || d.Mission.AssumptionID != "" || d.WorkingAssumption != nil {
		t.Fatal("revision inherited a proposal")
	}
}

func TestAssumptionValidation(t *testing.T) {
	good := initialAssumption()
	for _, value := range []string{"", "  ", "abc\nnext", "\u2028", "\u2029", strings.Repeat("x", 321), " THE  INVITATION might already be expired."} {
		bad := good
		bad.Premise = value
		if bad.valid() {
			t.Errorf("accepted %q", value)
		}
	}
	if !good.valid() {
		t.Fatal("normal assumption rejected")
	}
	m := Mission{ID: "a", Revision: 1}
	x := Task{Mission: m.ID, Role: "lead", Revision: 1, Attempt: "attempt_1"}
	action := Action{Kind: "note", Text: "Investigate routing", Assumption: &good}
	if err := action.validateAssumption(m, x); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Mission, *Task, *Action){
		func(m *Mission, _ *Task, _ *Action) { m.Withheld = 1 },
		func(m *Mission, _ *Task, _ *Action) { m.Mode = Evaluation },
		func(_ *Mission, x *Task, _ *Action) { x.Role = "coordinator" },
		func(_ *Mission, x *Task, _ *Action) { x.Parent = "other" },
		func(_ *Mission, x *Task, _ *Action) { x.Revision++ },
		func(_ *Mission, x *Task, _ *Action) { x.Mission = "other" },
		func(_ *Mission, _ *Task, a *Action) { a.Kind = "deliver" },
		func(_ *Mission, _ *Task, a *Action) { a.Kind = "post" },
		func(_ *Mission, _ *Task, a *Action) { a.Kind = "read" },
	} {
		c, j, a := m, x, action
		change(&c, &j, &a)
		if err := a.validateAssumption(c, j); !errors.Is(err, ErrDenied) {
			t.Fatal(c, j, a, err)
		}
	}
}

func TestAssumptionDeniedActions(t *testing.T) {
	for _, kind := range []string{"late", "worker", "invalid fork"} {
		t.Run(kind, func(t *testing.T) {
			s := database(t)
			p := seed(t, s)
			id := makeMission(t, s, p, 100, false)
			j := take(t, s, p, 1)
			first := initialAssumption()
			a := Action{Kind: "note", Text: "Attempt a replacement.", Assumption: &first}
			switch kind {
			case "late":
				runCommand(t, s, p, id, Control{Action: "pause"})
				err := s.Complete(t.Context(), j, Outcome{Action: a, Charge: 1})
				if !errors.Is(err, ErrStale) {
					t.Fatal(err)
				}
			case "worker":
				complete(t, s, j, Action{Kind: "fork", Text: "Gather evidence.", Team: []Assignment{{Name: "Checks", Role: "reviewer", Goal: "Review the change."}}}, 1)
				complete(t, s, take(t, s, p, 1), a, 1)
			case "invalid fork":
				a.Kind = "fork"
				complete(t, s, j, a, 1)
			}
			d := inspect(t, s, p, id)
			if d.WorkingAssumption != nil || d.Mission.AssumptionID != "" {
				t.Fatal("unauthorized proposal")
			}
			for _, msg := range d.Messages {
				if msg.Assumption != nil {
					t.Fatal("leaked rejected action")
				}
			}
			for _, e := range d.Events {
				if e.Kind == "assumption.recorded" {
					t.Fatal("recorded rejected action")
				}
			}
		})
	}
}

func TestAssumptionWithdrawnWithSharedSource(t *testing.T) {
	f := seedRelease(t, "local")
	s, p := f.store, f.admin
	if err := f.respond(t, p, true); err != nil {
		t.Fatal(err)
	}
	id := makeMission(t, s, p, 100, true)
	lead := take(t, s, p, 1)
	if len(lead.Posts) == 0 {
		t.Fatal("missing authorized post")
	}
	a := initialAssumption()
	a.Premise = "This working assumption should be withdrawn with the source."
	complete(t, s, lead, Action{Kind: "note", Text: "Check the shared result.", Assumption: &a}, 1)
	if inspect(t, s, p, id).WorkingAssumption == nil {
		t.Fatal("missing note")
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		_, err := tx.Hold(f.release.Source, "Source withdrawn")
		return err
	})
	d := inspect(t, s, p, id)
	if d.Mission.Withheld != 1 || d.Mission.AssumptionID != "" || d.WorkingAssumption != nil {
		t.Fatal("withdrawn assumption survived")
	}
	for _, msg := range d.Messages {
		if msg.Assumption != nil {
			t.Fatal("historical leak")
		}
	}
	if err := s.Write(t.Context(), p, func(tx *Tx) error {
		_, err := tx.Ask(id, Question{Revision: 1, Text: "What are you assuming?"})
		return err
	}); err == nil {
		t.Fatal("question revealed withheld source")
	}
}
