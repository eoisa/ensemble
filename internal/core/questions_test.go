package core

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestQuestionsAreSeparateFromSteering(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 5*Micro, false)
	job := take(t, s, p, 20)
	previous := inspect(t, s, p, id)
	var answer Receipt
	for range 2 {
		mustWrite(t, s, p, func(tx *Tx) error {
			q := Question{Revision: 1, Text: "Stop. Did you approve this? What is the budget? How many workers?"}
			var err error
			answer, err = tx.Command("same-question", "ask", q, func() (Receipt, error) { return tx.Ask(id, q) })
			return err
		})
	}
	after := inspect(t, s, p, id)
	if after.Mission.State != "running" || after.Mission.Revision != 1 || after.Mission.Held != 20 || len(after.Messages) != len(previous.Messages)+2 || len(after.Expenses) != 1 {
		t.Fatal("question changed execution", after.Mission)
	}
	msg := after.Messages[len(after.Messages)-1]
	if msg.ID != answer.ID || msg.Author != "lead" || msg.Kind != "answer" || !strings.Contains(msg.Text, "$0.00002") || !strings.Contains(msg.Text, "No action was taken.") || !strings.Contains(msg.Text, "1 hold a lease") {
		t.Fatal(msg)
	}
	complete(t, s, job, Action{Kind: "note", Text: "I’ll check the path."}, 10)
	later := take(t, s, p, 0)
	for _, m := range later.Messages {
		if strings.Contains(m.Text, "Stop.") || m.Kind == "question" || m.Kind == "answer" {
			t.Fatal("question reached worker inputs")
		}
	}
	for _, user := range []string{"sam", "bot", "zoe"} {
		if err := s.Write(t.Context(), Principal{p.Scope, user}, func(tx *Tx) error {
			_, err := tx.Ask(id, Question{Revision: 1, Text: "what happened?"})
			return err
		}); !errors.Is(err, ErrDenied) {
			t.Fatal("viewer could post as the owner", err)
		}
	}
	runCommand(t, s, p, id, Control{Action: "steer", Text: "Fresh objective"})
	if err := s.Write(t.Context(), p, func(tx *Tx) error { _, err := tx.Ask(id, Question{Revision: 1, Text: "status?"}); return err }); !errors.Is(err, ErrConflict) {
		t.Fatal("stale revision accepted", err)
	}
}
func TestAnswerAmounts(t *testing.T) {
	for amount, expected := range map[int64]string{0: "$0.00", 1: "$0.000001", 70101000: "$70.101", 2010000: "$2.01", 1000000: "$1.00"} {
		if got := moneyText(amount); got != expected {
			t.Fatal(got, expected)
		}
	}
}

func TestAnswersRetainDistinctCitations(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 5*Micro, false)
	job := take(t, s, p, 0)
	var records []string
	mustWrite(t, s, p, func(tx *Tx) error {
		for range 2 {
			a := tx.artifact(job.Mission, job.Task, Artifact{Kind: "finding", Title: "Measured baseline", Body: "Synthetic user count 146."})
			records = append(records, a.ID)
		}
		return nil
	})
	answer := questionAnswer(t, s, p, id, Question{Revision: 1, Text: "What is the measured baseline?"})
	if strings.Count(answer.Text, "Synthetic user count 146.") != 1 || len(answer.Evidence) != 2 || !slices.Contains(answer.Evidence, records[0]) || !slices.Contains(answer.Evidence, records[1]) {
		t.Fatal(answer)
	}
}
