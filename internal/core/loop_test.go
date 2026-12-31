package core

import (
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
)

func loopTrial(t *testing.T) (*Store, Principal, string) {
	t.Helper()
	s := database(t)
	p := seed(t, s)
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		src, err := tx.Import(project.Snapshot{Name: "Example", Brief: "Preserve membership rules.", Files: map[string]string{"src/welcome.ts": "export const restore=false"}})
		if err != nil {
			return err
		}
		r, err := tx.Create(NewMission{Mode: Connected, Snapshot: src.ID, Goal: "Inspect onboarding", Budget: Micro, Binding: "w", Roles: []string{"lead", "analyst"}, Deliverable: "report"})
		id = r.ID
		return err
	})
	return s, p, id
}
func TestRepeatUpdate(t *testing.T) {
	s, p, id := loopTrial(t)
	for _, text := range []string{"Checking membership", "CHECKING   Membership", "checking membership", "Checking membership"} {
		complete(t, s, take(t, s, p, 1), Action{Kind: "note", Text: text}, 1)
	}
	d := inspect(t, s, p, id)
	if b := d.Mission.Blocker; b == nil || b.Role != "runtime" || b.Category != "repeated_update" || strings.Contains(d.Mission.Result, "permission") {
		t.Fatal("misdiagnosed repeated progress", b)
	}
	var messages, denials int
	for _, m := range d.Messages {
		if m.Kind == "progress" {
			messages++
		}
	}
	for _, e := range d.Events {
		if e.Kind == "attempt.denied" && strings.Contains(e.Detail, "repeats your history") {
			denials++
		}
	}
	if messages != 1 || denials != 3 || d.Mission.State != "blocked" || d.Mission.Spent != 4 || d.Mission.Held != 0 || len(d.Expenses) != 4 {
		t.Fatal(messages, denials, d.Mission.State, d.Mission.Spent, d.Mission.Held, len(d.Expenses))
	}
}
func TestRepeatedDelegation(t *testing.T) {
	s, p, id := loopTrial(t)
	a := Action{Kind: "fork", Text: "Check routing", Team: []Assignment{{"Check", "analyst", "Read the routing logic"}}}
	complete(t, s, take(t, s, p, 1), a, 1)
	complete(t, s, take(t, s, p, 1), Action{Kind: "report", Text: "The current logic loses the requested workspace."}, 1)
	a.Text = "Check again"
	complete(t, s, take(t, s, p, 1), a, 1)
	d := inspect(t, s, p, id)
	if d.Counts.Total != 2 || d.Mission.Spent != 3 || d.Mission.Held != 0 || d.Counts.Ready != 1 {
		t.Fatal(d.Counts)
	}
	next := take(t, s, p, 1)
	history := strings.Join(next.Task.History, " ")
	if next.Task.Role != "lead" || !strings.Contains(history, "team already completed") {
		t.Fatal(next.Task.Role, history)
	}
	key := teamAttempt(next.Mission, a)
	resumed := next.Mission
	resumed.Generation++
	correction := next.Mission
	correction.Repairs = []Correction{{}}
	if key == teamAttempt(resumed, a) || key == teamAttempt(correction, a) {
		t.Fatal("repeat check crossed a new decision or CI round")
	}
	a.Team[0].Goal = "Identify any related consent checks"
	complete(t, s, next, a, 1)
	fresh := take(t, s, p, 1)
	if fresh.Task.Role != "analyst" || fresh.Task.Goal != a.Team[0].Goal {
		t.Fatal("distinct objective blocked", fresh.Task)
	}
}

func TestTwoPassingChoices(t *testing.T) {
	for i := range 2 {
		s := database(t)
		p := seed(t, s)
		j, plan := planningTurn(t, s, p, false, true, teamEdits)
		complete(t, s, j, Action{Kind: "deliver", Text: "Ship both"}, 1)
		d := inspect(t, s, p, j.Mission.ID)
		if d.Mission.State != "running" || d.Mission.Candidate != "" || len(d.Effects) != 0 {
			t.Fatal("guessed a winning patch")
		}
		again := take(t, s, p, 1)
		if !strings.Contains(strings.Join(again.Task.History, " "), "select exactly one passing patch") {
			t.Fatal("did not return selection guidance")
		}
		choice := plan.Parts[i]
		complete(t, s, again, Action{Kind: "deliver", Text: "I deployed this to everyone.", Artifact: choice}, 1)
		d = inspect(t, s, p, j.Mission.ID)
		if d.Mission.State != "delivered" || d.Mission.Candidate != choice || len(d.Effects) != 0 || !strings.Contains(d.Mission.Result, teamEdits[i].Path) || strings.Contains(d.Mission.Result, "deployed") {
			t.Fatal("wrong selection or unaudited outcome", d.Mission.Result)
		}
	}
}

func TestPreviousTeamAfterVerdict(t *testing.T) {
	s := database(t)
	for _, passes := range []bool{false, true} {
		p := seed(t, s)
		j, _ := planningTurn(t, s, p, false, passes, teamEdits)
		if (j.Task.PreviousTeam != "") != passes {
			t.Fatal("unexpected repeat guard", passes)
		}
		same := Action{Kind: "fork", Team: []Assignment{{"A", "builder", "First gate"}, {"B", "builder", "Second gate"}}}
		complete(t, s, j, same, 1)
		d := inspect(t, s, p, j.Mission.ID)
		if passes && (d.Counts.Total != 5 || d.Counts.Ready != 1) || !passes && (d.Counts.Total != 7 || d.Counts.Ready != 2) {
			t.Fatal("only a failed verdict should reopen unchanged work", passes, d.Counts)
		}
	}
}
