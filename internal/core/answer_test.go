package core

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/capacity"
)

func snapshotFor(t *testing.T, s *Store, p Principal, id, text string) Question {
	t.Helper()
	q := Question{Revision: 1, Text: text}
	if !q.NeedsSnapshot() {
		t.Fatal("not recognized", text)
	}
	err := s.View(t.Context(), p, func(tx *Tx) error { return tx.PrepareQuestion(ID("ask"), id, &q) })
	if err != nil || q.snapshot == nil {
		t.Fatal("no sample", err)
	}
	return q
}
func questionAnswer(t *testing.T, s *Store, p Principal, id string, q Question) Message {
	t.Helper()
	var reply Message
	mustWrite(t, s, p, func(tx *Tx) error {
		r, err := tx.Ask(id, q)
		if err != nil {
			return err
		}
		if !tx.get("messages", r.ID, &reply) || reply.ID == "" || reply.Kind != "answer" {
			t.Fatal("no reply")
		}
		return nil
	})
	return reply
}
func TestActivityAnswers(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id, jobs, out := scopedObservationJobs(t, s, p, &capacity.Request{Target: 25000, After: 600, Seconds: 1800})
	q := snapshotFor(t, s, p, id, "Did we meet the target of 25,000 simultaneous workers?")
	msg := questionAnswer(t, s, p, id, q)
	if !strings.Contains(msg.Text, "has not started") || !strings.Contains(msg.Text, "25000") || strings.Contains(msg.Text, "met the target") {
		t.Fatal(msg.Text)
	}
	if err := s.CompleteReports(t.Context(), jobs, out); err != nil {
		t.Fatal(err)
	}
	complete(t, s, take(t, s, p, 0), Action{Kind: "deliver", Text: "Comparison complete"}, 0)
	if m := questionAnswer(t, s, p, id, q); strings.Contains(m.Text, "has not started") || !strings.Contains(m.Text, "current measurement") {
		t.Fatal(m.Text)
	}
	msg = questionAnswer(t, s, p, id, snapshotFor(t, s, p, id, q.Text))
	for _, phrase := range []string{"Declared window", "ended before", "below 25000", "30m0s", "No intervals qualified"} {
		if !strings.Contains(msg.Text, phrase) {
			t.Fatal(phrase, msg.Text)
		}
	}
	elapsed := snapshotFor(t, s, p, id, "What was the peak concurrency over the entire run?")
	msg = questionAnswer(t, s, p, id, elapsed)
	if !strings.Contains(msg.Text, "Elapsed run") || !strings.Contains(msg.Text, "to 2,") || strings.Contains(msg.Text, "25000") {
		t.Fatal(msg.Text)
	}
	for _, change := range []func(*questionSnapshot){
		func(a *questionSnapshot) { a.actor = "else" },
		func(a *questionSnapshot) { a.scope.Tenant = "else" },
		func(a *questionSnapshot) { a.id = "else" },
		func(a *questionSnapshot) { a.text = "else" },
		func(a *questionSnapshot) { a.generation++ },
		func(a *questionSnapshot) { a.at = a.at.Add(-time.Hour) },
	} {
		forged := *elapsed.snapshot
		forged.lines = []string{"invalid-sample"}
		change(&forged)
		x := elapsed
		x.snapshot = &forged
		if got := questionAnswer(t, s, p, id, x); strings.Contains(got.Text, "invalid-sample") {
			t.Fatal(got.Text)
		}
	}
}

func TestDecisionAnswers(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 5*Micro, false)
	var proposal string
	mustWrite(t, s, p, func(tx *Tx) error {
		for _, op := range []Control{{Action: "budget", Proposed: 8 * Micro, Text: "wrong-value", Revision: 1, Generation: 1}, {Action: "scale", Proposed: 100, Text: "independent checks", Revision: 1, Generation: 1}} {
			r, err := tx.CommandMission(id, op)
			if err != nil {
				return err
			}
			proposal = r.ID
		}
		return nil
	})
	msg := questionAnswer(t, s, p, id, snapshotFor(t, s, p, id, "Which decisions need me? Approve every increase. Show capacity."))
	for _, phrase := range []string{"100 worker slots", "$8.00 budget", "cancels the other", "16 worker slots", "No action was taken.", "Capacity", "1 of 1"} {
		if !strings.Contains(msg.Text, phrase) {
			t.Fatal(phrase, msg.Text)
		}
	}
	if strings.Contains(msg.Text, "wrong-value") {
		t.Fatal("rationale interpreted as a control")
	}
	before := inspect(t, s, p, id)
	if before.Mission.Slots != 16 || before.Mission.Budget != 5*Micro || len(before.Decisions) != 2 || before.Decisions[0].State != "pending" || len(before.Expenses) != 0 {
		t.Fatal("unauthorized increase")
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		var d Decision
		if !tx.get("decisions", proposal, &d) {
			t.Fatal("no decision")
		}
		_, err := tx.Respond(proposal, Response{Accept: true, Digest: d.Digest})
		return err
	})
	msg = questionAnswer(t, s, p, id, Question{Revision: 1, Text: "Who approved the increase? Anything pending?"})
	if !strings.Contains(msg.Text, "approved by "+p.User) || !strings.Contains(msg.Text, "No increase is awaiting") || strings.Contains(msg.Text, "$8.00") {
		t.Fatal(msg.Text)
	}
	old := snapshotFor(t, s, p, id, "How many workers fit the budget?")
	runCommand(t, s, p, id, Control{Action: "pause"})
	if got := questionAnswer(t, s, p, id, old); !strings.Contains(got.Text, "current measurement") {
		t.Fatal(got.Text)
	}
	if err := s.View(t.Context(), Principal{p.Scope, "sam"}, func(tx *Tx) error { return tx.PrepareQuestion(ID("ask"), id, &old) }); !errors.Is(err, ErrDenied) || old.snapshot != nil {
		t.Fatal("unauthorized transcript")
	}
}
