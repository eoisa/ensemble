package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func outcomesFor(t *testing.T, s *Store, p Principal) ChangeSummary {
	t.Helper()
	var out ChangeSummary
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		var err error
		out, err = tx.ChangeOutcomes()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestChangeOutcomes(t *testing.T) {
	s := database(t)
	p, q := seed(t, s), seed(t, s)
	user := Principal{p.Scope, "sam"}
	mustWrite(t, s, p, func(tx *Tx) error {
		base := Mission{Owner: user.User, Created: tx.Now, State: "delivered", Revision: 1, Generation: 1, Goal: "Improve onboarding", Mode: Connected, Deliverable: "change", Candidate: "proof", Result: "unpublished report", Budget: 50, Spent: 2}
		put := func(id string, alter func(*Mission)) {
			m := base
			m.ID = "example_" + id
			if alter != nil {
				alter(&m)
			}
			tx.putMission(&m)
			if m.State == "delivered" && id != "unconfirmed" {
				tx.Event(m.ID, "mission.delivered", "receipt")
			}
		}
		put("initial", nil)
		put("unconfirmed", func(m *Mission) { m.Spent = 0 })
		put("new", func(m *Mission) { m.Revision++; m.Forum = true })
		put("retry", func(m *Mission) { m.Generation += 2 })
		put("withdrawn", func(m *Mission) { m.Goal = "sensitive title"; m.Withheld = m.Revision })
		put("none", func(m *Mission) { m.Candidate = "" })
		put("lost", func(m *Mission) { m.State = "failed"; m.Spent = 5 })
		put("stop", func(m *Mission) { m.State = "cancelled" })
		put("busy", func(m *Mission) { m.State = "running" })
		put("publish", func(m *Mission) { m.Publish = true })
		put("pending", func(m *Mission) { m.Publish = true; m.State = "publishing" })
		put("partial", func(m *Mission) { m.Publish = true; m.State = "partial"; m.CheckOnly = "failed"; m.Held = 1 })
		put("local", func(m *Mission) { m.Mode = Local; m.LocalModel = DeviceModel; m.Spent = 0 })
		put("practice", func(m *Mission) { m.Mode = Local; m.Deliverable = ""; m.State = "paused"; m.Spent = 0 })
		put("report", func(m *Mission) { m.Deliverable = "report" })
		put("repeat", func(m *Mission) { m.RepeatPost = "private" })
		put("eval", func(m *Mission) { m.Mode = Evaluation })
		put("question", func(m *Mission) { m.InvestigationOf = &MissionRef{} })
		return tx.failure
	})
	for _, other := range []Principal{p, {p.Scope, "zoe"}, q, {q.Scope, user.User}} {
		if out := outcomesFor(t, s, other); out.Scanned != 0 || out.More || len(out.Groups) > 0 {
			t.Fatal("other owner visible", out)
		}
	}
	for _, u := range []string{"", "bot"} {
		err := s.View(t.Context(), Principal{p.Scope, u}, func(tx *Tx) error { _, err := tx.ChangeOutcomes(); return err })
		if !errors.Is(err, ErrDenied) {
			t.Fatal(u, err)
		}
	}
	out := outcomesFor(t, s, user)
	if out.More || out.Excluded != 4 || out.Scanned != 18 || len(out.Groups) != 4 {
		t.Fatal(out)
	}
	groups := map[string]ChangeGroup{}
	for _, g := range out.Groups {
		groups[g.Route] = g
	}
	c := groups["connected"]
	if c.Initial != 1 || c.Reentered != 2 || c.Active != 1 || c.Closed != 4 || c.Withheld != 1 || len(c.Items) != 9 || c.Spent != 19 || c.PerDelivery == nil || *c.PerDelivery != 6 {
		t.Fatal(c)
	}
	if c.WithoutFollowUp != 1 || c.PerDeliveryWithoutFollowUp == nil || *c.PerDeliveryWithoutFollowUp != 19 {
		t.Fatal(c)
	}
	for _, r := range c.Items {
		if r.WithoutFollowUp != (r.Mission == "example_initial") {
			t.Fatal(r)
		}
	}
	d := groups["publish"]
	if d.Initial != 1 || d.Active != 1 || d.Waiting != 1 || d.Held != 1 || d.PerDelivery != nil || d.Spent != 6 || d.WithoutFollowUp != 1 || d.PerDeliveryWithoutFollowUp != nil {
		t.Fatal(d)
	}
	if g := groups["practice"]; g.PerDelivery != nil || g.Waiting != 1 || g.WithoutFollowUp != 0 || g.PerDeliveryWithoutFollowUp != nil {
		t.Fatal(g)
	}
	if g := groups["device"]; g.Initial != 1 || g.PerDelivery == nil || *g.PerDelivery != 0 {
		t.Fatal(g)
	}
	raw, _ := json.Marshal(out)
	for _, text := range []string{"sensitive", "unpublished", "proof", "private"} {
		if strings.Contains(string(raw), text) {
			t.Fatal(text, "leaked")
		}
	}
}

func TestChangeOutcomesWindow(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	insert := func(start, n int) {
		mustWrite(t, s, p, func(tx *Tx) error {
			for i := range n {
				m := Mission{Owner: p.User, ID: fmt.Sprintf("trial_%03d", i+start), Created: tx.Now, Mode: Local, Revision: 1, Generation: 1, State: "running"}
				tx.putMission(&m)
			}
			return tx.failure
		})
	}
	insert(0, OutcomeWindow)
	if out := outcomesFor(t, s, p); out.More || out.Scanned != OutcomeWindow || len(out.Groups) != 1 || out.Groups[0].Active != OutcomeWindow {
		t.Fatal(out)
	}
	insert(OutcomeWindow, 2)
	out := outcomesFor(t, s, p)
	if !out.More || out.Scanned != 100 || len(out.Groups) != 1 || len(out.Groups[0].Items) != 100 {
		t.Fatal(out)
	}
	if rows := out.Groups[0].Items; rows[0].Mission != "trial_101" || rows[99].Mission != "trial_002" {
		t.Fatal("unstable window", rows[0], rows[99])
	}
}

func TestChangeOutcomeSums(t *testing.T) {
	for _, row := range []ChangeOutcome{{Spent: -1}, {Held: -1}, {Spent: 1<<53 - 1}, {Held: 1<<53 - 1}} {
		g := ChangeGroup{Spent: 1, Held: 1}
		if err := g.add(changeRecord{ChangeOutcome: row}); !errors.Is(err, ErrLimit) {
			t.Fatal(row, err)
		}
	}
}

func TestChangeOutcomeActions(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 100, false)
	runCommand(t, s, p, id, Control{Action: "pause"})
	runCommand(t, s, p, id, Control{Action: "resume"})
	runCommand(t, s, p, id, Control{Action: "steer", Text: "Try a reversible improvement."})
	mustWrite(t, s, p, func(tx *Tx) error {
		for _, k := range []string{"decision.rejected", "decision.approved", "mission.blocked", "conversation.clarification", "conversation.question", "publication.authorized"} {
			tx.Event(id, k, "Keep event details private.")
		}
		tx.record(Event{Mission: id, Kind: "decision.approved", Private: true})
		return tx.failure
	})
	out := outcomesFor(t, s, p)
	want := ChangeActivity{Approved: 1, Rejected: 1, Steered: 1, Answered: 1, Resumed: 1, Blocked: 1}
	if g := out.Groups[0]; g.Activity != want || g.Items[0].Activity != want || g.Items[0].Delivered != nil {
		t.Fatal(g)
	}
	data, _ := json.Marshal(out)
	if strings.Contains(string(data), "Keep event details private") {
		t.Fatal("exposed event text")
	}
}

func TestChangeOutcomeReadCost(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 100, false)
	rollback := errors.New("end outcome measurement")
	err := s.Write(t.Context(), p, func(tx *Tx) error {
		tx.exec("SET LOCAL plan_cache_mode=force_generic_plan")
		events := make([]Event, 2600)
		for i := range events {
			k := "task.accepted"
			if i < 100 {
				k = "decision.approved"
			}
			events[i] = Event{Mission: id, Kind: k}
		}
		tx.batchEvents(id, events)
		tx.Event(id, "conversation.steer", "newest")
		read := func() int64 {
			var n int64
			tx.read(`SELECT sum(coalesce(idx_tup_fetch,0)+seq_tup_read)::bigint FROM pg_stat_xact_user_tables
                    WHERE schemaname='ensemble' AND relname='events'`, &n)
			return n
		}
		before := read()
		out, err := tx.ChangeOutcomes()
		if err != nil {
			return err
		}
		n := read() - before
		if tx.failure != nil {
			return tx.failure
		}
		t.Logf("2601 events · %d event row reads", n)
		if g := out.Groups[0]; n > 100 || g.Activity != (ChangeActivity{Approved: 63, Steered: 1, Limited: true}) || !g.Items[0].Activity.Limited {
			t.Fatal(n, g)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}

// Seven initial deliveries can have seven different intervention records.
// A question and the original publication grant do not change the execution.
func TestChangeOutcomeControls(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	mustWrite(t, s, p, func(tx *Tx) error {
		for i, k := range []string{"conversation.question", "decision.approved", "decision.rejected", "conversation.steer", "conversation.clarification", "mission.resumed", "mission.blocked"} {
			m := Mission{ID: fmt.Sprintf("example_%d", i), Owner: p.User, Created: tx.Now, State: "delivered", Revision: 1, Generation: 1, Goal: "Improve onboarding", Mode: Connected, Deliverable: "change", Candidate: "proof", Budget: 50, Spent: 2}
			tx.putMission(&m)
			tx.Event(m.ID, k, "Control")
			tx.Event(m.ID, "mission.delivered", "receipt")
		}
		return tx.failure
	})
	g := outcomesFor(t, s, p).Groups[0]
	if g.Initial != 7 || g.WithoutFollowUp != 1 || g.PerDeliveryWithoutFollowUp == nil || *g.PerDeliveryWithoutFollowUp != 14 || g.PerDelivery == nil || *g.PerDelivery != 2 {
		t.Fatal(g)
	}
	for _, r := range g.Items {
		if (r.Mission == "example_0") != r.WithoutFollowUp {
			t.Fatal(r)
		}
	}
	for _, limited := range []bool{false, true} {
		r := changeRecord{ChangeOutcome: ChangeOutcome{State: "delivered", Revision: 1, Generation: 1, Delivered: g.Items[0].Delivered, WithoutFollowUp: true, Activity: ChangeActivity{Limited: limited}}, Selected: true}
		if !limited {
			r.Held = 1
		}
		var empty ChangeGroup
		if err := empty.add(r); err != nil || empty.Initial != 1 || empty.WithoutFollowUp != 0 || empty.Items[0].WithoutFollowUp {
			t.Fatal(err, empty)
		}
	}
}
