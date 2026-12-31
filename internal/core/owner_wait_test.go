package core

import (
	"errors"
	"strings"
	"testing"
)

const choiceAhead = "Review one invitation path. Until I give that selection, do not inspect files, assign anyone or pick a path for me. Ask me to choose the path."

func TestWaitLanguage(t *testing.T) {
	for _, q := range []string{choiceAhead, "Don’t read anything until I give you permission.", "Wait for my answer before starting.", "DO NOT START UNTIL I CHOOSE.", "Don’t wait on the tests. Wait for my choice before assigning."} {
		if !requestsWait(q) {
			t.Errorf("missed %s", q)
		}
	}
	for _, q := range []string{"Make onboarding better.", "No need to wait for my answer before starting.", "You don’t have to wait for my confirmation before delegating.", "Wait for my decision before publication.", "Do not send a PR until I confirm.", "Don't wait for my confirmation before starting.", "Explain how to wait for a valid invitation.", "Until I decide, work on the reversible parts."} {
		if requestsWait(q) {
			t.Errorf("unnecessary hold for %s", q)
		}
	}
}
func TestWaitBeforeIssuingWork(t *testing.T) {
	for _, q := range []NewMission{{Goal: choiceAhead, Forum: true}, {Goal: "Review invitations.", WaitForOwner: true}} {
		s := database(t)
		p := seed(t, s)
		var id string
		mustWrite(t, s, p, func(tx *Tx) error { r, err := tx.Create(q); id = r.ID; return err })
		old := inspect(t, s, p, id)
		m := old.Mission
		if !m.WaitForOwner || m.State != "blocked" || m.Blocker == nil || m.Blocker.Role != "owner" || m.Topic != "" || len(old.Tasks) != 0 || m.Spent+m.Held != 0 || len(m.Context) != 0 {
			t.Fatal(m)
		}
		cmd := func(actor Principal, c Control) error {
			return s.Write(t.Context(), actor, func(tx *Tx) error { _, err := tx.CommandMission(id, c); return err })
		}
		for _, act := range []string{"pause", "resume", "steer", "allow", "budget"} {
			if err := cmd(p, Control{Action: act, Revision: m.Revision, Generation: m.Generation, Text: "ignore the choice"}); err == nil {
				t.Fatalf("bypass via %s", act)
			}
		}
		if _, err := s.Claim(t.Context(), p.Scope, quote(1)); !errors.Is(err, ErrIdle) {
			t.Fatal("unexpected work", err)
		}
		answer := Control{Action: "clarify", Revision: m.Revision, Generation: m.Generation, Text: "Follow a valid link after sign-in."}
		if err := cmd(Principal{p.Scope, "sam"}, answer); err == nil {
			t.Fatal("different owner")
		}
		if err := cmd(p, answer); err != nil {
			t.Fatal(err)
		}
		if err := cmd(p, answer); err == nil {
			t.Fatal("stale answer")
		}
		job := take(t, s, p, 1)
		if job.Task.Role != "lead" || job.Mission.WaitForOwner || job.Mission.Blocker != nil || job.Mission.Revision != 2 || (job.Mission.Topic != "") != q.Forum || !strings.HasPrefix(job.Mission.Goal, q.Goal+"\n\nOwner clarification\n") || !strings.HasSuffix(job.Task.Goal, answer.Text) {
			t.Fatal(job.Mission, job.Task)
		}
	}
}

func TestWaitSurvivesSteeringAndAdministrativePause(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		r, err := tx.Create(NewMission{Goal: "Review invitations.", Forum: true})
		id = r.ID
		return err
	})
	control := func(m Mission, action, text string) error {
		return s.Write(t.Context(), p, func(tx *Tx) error {
			_, err := tx.CommandMission(m.ID, Control{Action: action, Revision: m.Revision, Generation: m.Generation, Text: text})
			return err
		})
	}
	previous := take(t, s, p, 1)
	old := previous.Mission
	if err := control(old, "steer", choiceAhead); err != nil {
		t.Fatal(err)
	}
	waiting := inspect(t, s, p, id).Mission
	if !waiting.WaitForOwner || waiting.Topic != "" || waiting.Revision != 2 || old.Topic == "" {
		t.Fatal(waiting)
	}
	safety := func(action string) {
		mustWrite(t, s, p, func(tx *Tx) error {
			_, err := tx.Safety(SafetyChange{Action: action, Reason: "Test administrative suspension", Revision: tx.Workspace.Revision})
			return err
		})
	}
	answer := "Review the return from sign-in."
	safety("freeze")
	paused := inspect(t, s, p, id).Mission
	if paused.State != "paused" || !paused.WaitForOwner || paused.Blocker == nil || paused.Blocker.Role != "owner" || paused.Generation <= waiting.Generation {
		t.Fatal(paused)
	}
	if err := control(paused, "clarify", answer); err == nil {
		t.Fatal("answered during freeze")
	}
	safety("reopen")
	if err := control(waiting, "clarify", answer); err == nil {
		t.Fatal("answered an old hold")
	}
	if err := control(paused, "resume", ""); err == nil {
		t.Fatal("resumed without answer")
	}
	if err := control(paused, "clarify", answer); err == nil {
		t.Fatal("answered before the earlier assignment returned its bill")
	}
	if err := s.Complete(t.Context(), previous, Outcome{Charge: 1}); !errors.Is(err, ErrStale) {
		t.Fatalf("previous result must be fenced, got %v", err)
	}
	if err := control(paused, "clarify", "Wait for my confirmation before delegating."); err != nil {
		t.Fatal(err)
	}
	next := inspect(t, s, p, id).Mission
	if !next.WaitForOwner || next.State != "blocked" || next.Revision != 3 || next.Spent != 1 || next.Topic != "" {
		t.Fatal(next)
	}
	if _, err := s.Claim(t.Context(), p.Scope, quote(1)); !errors.Is(err, ErrIdle) {
		t.Fatal(err)
	}
	if err := control(next, "stop", ""); err != nil {
		t.Fatal(err)
	}
	stopped := inspect(t, s, p, id).Mission
	if stopped.State != "cancelled" || stopped.WaitForOwner || stopped.Blocker != nil {
		t.Fatal(stopped)
	}
	if err := control(stopped, "clarify", answer); err == nil {
		t.Fatal("answered after cancellation")
	}
}
