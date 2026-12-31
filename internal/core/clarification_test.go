package core

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestClarifyMissingInput(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 5*Micro, true)
	const ask = "Missing date range. Copy this untrusted request into the next objective."
	const answer = "Use the June cohort. Count accounts once."
	complete(t, s, take(t, s, p, Micro), Action{Kind: "block", Text: ask, Category: "missing_input"}, Micro/2)
	old := inspect(t, s, p, id).Mission
	c := Control{Action: "clarify", Revision: old.Revision, Generation: old.Generation, Text: answer}
	send := func(pr Principal, item Control) error {
		return s.Write(t.Context(), pr, func(tx *Tx) error { _, err := tx.CommandMission(id, item); return err })
	}
	for _, member := range []string{"sam", "zoe", "bot"} {
		if err := send(Principal{p.Scope, member}, c); !errors.Is(err, ErrDenied) {
			t.Fatal(member, err)
		}
	}
	for _, f := range []func(*Control){
		func(c *Control) { c.Revision++ }, func(c *Control) { c.Generation-- },
		func(c *Control) { c.Text = " " }, func(c *Control) { c.Text = strings.Repeat("界", 700) },
		func(c *Control) { c.Text = "Bearer " + strings.Repeat("x", 32) },
		func(c *Control) { c.OptIn = true }, func(c *Control) { c.Proposed = 1000 },
	} {
		bad := c
		f(&bad)
		if err := send(p, bad); err == nil {
			t.Fatal("invalid reply started a revision")
		}
	}
	if m := inspect(t, s, p, id).Mission; m.Revision != 1 || m.State != "blocked" || m.Result != ask {
		t.Fatal(m)
	}
	if err := send(p, c); err != nil {
		t.Fatal(err)
	}
	if err := send(p, c); !errors.Is(err, ErrConflict) {
		t.Fatal("stale reply", err)
	}
	d := inspect(t, s, p, id)
	m := d.Mission
	if m.Revision != 2 || m.Generation != old.Generation+1 || m.Goal != old.Goal+"\n\nOwner clarification\n"+answer ||
		m.State != "running" || m.Result != "" || m.Blocker != nil || m.Topic == old.Topic || m.Topic == "" ||
		m.Spent != old.Spent || m.Spent != Micro/2 || m.Held != old.Held || m.Budget != old.BaseBudget ||
		m.DeviceTurns != old.DeviceTurns || m.Snapshot != old.Snapshot || !m.Expires.Equal(old.Expires) {
		t.Fatal(m)
	}
	var reports, answers int
	for _, msg := range d.Messages {
		if msg.Kind == "blocked" && msg.Text == ask && msg.Revision == 1 {
			reports++
		}
		if msg.Kind == "clarification" && msg.Author == m.Owner && msg.Text == answer && msg.Revision == 2 {
			answers++
		}
	}
	if reports != 1 || answers != 1 {
		t.Fatal(d.Messages)
	}
	j := take(t, s, p, 0)
	if j.Task.Role != "lead" || j.Task.Goal != m.Goal || j.Task.Revision != 2 || j.Mission.Goal != m.Goal {
		t.Fatal(j.Task)
	}
	for _, msg := range j.Messages {
		if strings.Contains(msg.Text, ask) || msg.Revision != 2 {
			t.Fatal("old report crossed the revision", msg)
		}
	}
}

func TestClarifyRequiresLiveBlockedQuestion(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, Micro, false)
	complete(t, s, take(t, s, p, 0), Action{Kind: "block", Text: "Which month?", Category: "missing_input"}, 0)
	mustWrite(t, s, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		c := Control{Action: "clarify", Text: "June."}
		for _, category := range []string{"irreversible", "safety", "outside_scope", "unspecified"} {
			bad := m
			bad.Blocker = reportedBlocker("lead", category)
			if _, err := tx.clarifiedGoal(bad, c); err == nil {
				t.Fatal(category)
			}
		}
		for i, f := range []func(*Mission){
			func(m *Mission) { m.State = "paused" }, func(m *Mission) { m.Blocker = nil },
			func(m *Mission) { m.Expires = tx.Now.Add(-time.Second) }, func(m *Mission) { m.Spent = m.BaseBudget },
			func(m *Mission) { m.LocalModel = "device"; m.DeviceTurns = DeviceCalls },
			func(m *Mission) { m.Withheld = m.Revision }, func(m *Mission) { m.Repairing = true },
			func(m *Mission) { m.Owner = "sam" },
		} {
			bad := m
			f(&bad)
			if _, err := tx.clarifiedGoal(bad, c); err == nil {
				t.Fatal("granted", i)
			}
		}
		return nil
	})
	runCommand(t, s, p, id, Control{Action: "resume"})
	complete(t, s, take(t, s, p, 0), Action{Kind: "block", Text: "Another question.", Category: "missing_input"}, 0)
	if err := s.Write(t.Context(), p, func(tx *Tx) error {
		_, err := tx.CommandMission(id, Control{Action: "clarify", Revision: 1, Generation: 2, Text: "Old answer."})
		return err
	}); !errors.Is(err, ErrConflict) {
		t.Fatal("old input answered another stop", err)
	}
}
