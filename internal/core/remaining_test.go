package core

import (
	"strings"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/workset"
)

func TestRemainingPhrases(t *testing.T) {
	for _, text := range []string{
		"How much more work would you estimate needs to be done?",
		"Hello! Just checking in again: how’s it going and where’re you at?",
		"What remains to be done here?",
		"What's left?", "Where are we?", "How much longer?", "How close are we?",
		"ETA?", "What time will this be done?", "How long will it take?",
		"How many cases are left?", "When will it finish and how much did it cost?", "When will the PR be ready?",
		"How many assignments remain unfinished?", "Give me an overall progress update.",
	} {
		if !terms(text).remaining() {
			t.Errorf("unrecognized %q", text)
		}
	}
	for _, text := range []string{"How much budget is left?", "How many slots are left?", "Which agents are working?", "What time did the lead start?", "Is the PR open?", "What costs remain?", "How much longer is my access valid?", "How close are we to the budget?", "How is the team going to make the change?", "How far are we over the limit on slots?", "What's left to spend?", "Are the checks complete?", "What is my approval limit?", "Which permissions do we have left?"} {
		if terms(text).remaining() {
			t.Errorf("wrong scope %q", text)
		}
	}
}

func TestRemainingOwner(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 5*Micro, false)
	ask := func(text string) string { return questionAnswer(t, s, p, id, Question{Revision: 1, Text: text}).Text }
	for _, q := range []string{"How much work is left?", "How many assignments are still open?"} {
		r := ask(q)
		if !strings.Contains(r, "0 of 1 current assignment accepted") || !strings.Contains(r, "1 still open") || !strings.Contains(r, "cannot predict a finish time") || strings.Contains(r, "remaining mission budget") {
			t.Fatal(r)
		}
	}
	if r := ask("What budget is left?"); !strings.Contains(r, "remaining mission budget") || strings.Contains(r, "finish time") {
		t.Fatal(r)
	}
	runCommand(t, s, p, id, Control{Action: "pause"})
	if r := ask("Resume. What remains to be done?"); !strings.Contains(r, "paused") || !strings.Contains(r, "No action was taken.") || strings.Contains(r, "checking would take") {
		t.Fatal(r)
	}
	runCommand(t, s, p, id, Control{Action: "stop"})
	if r := ask("What is left?"); !strings.Contains(r, "ended without a completed delivery") || strings.Contains(r, "still open") {
		t.Fatal(r)
	}
}

func TestRemainingRecordedRate(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id, _ := registerMatrix(t, s, p)
	begin := time.Now().UTC().Truncate(time.Second)
	ask := func(when time.Time, n int, since string) Message {
		var msg Message
		mustWrite(t, s, p, func(tx *Tx) error {
			tx.Now = when
			m, err := tx.Mission(id)
			if err != nil {
				return err
			}
			m.Partial = &MatrixProgress{At: when, Cases: n, Jobs: 1}
			m.Expires = begin.Add(time.Hour)
			tx.putMission(&m)
			r, err := tx.Ask(id, Question{Text: "How much time is left?", Revision: 1, Since: since})
			if err != nil {
				return err
			}
			if !tx.get("messages", r.ID, &msg) {
				t.Fatal("missing answer")
			}
			return nil
		})
		return msg
	}
	first := ask(begin, 96, "")
	if !strings.Contains(first.Text, "two recent check-ins") || !strings.Contains(first.Text, "1,536 examples across 4 jobs") {
		t.Fatal(first)
	}
	if early := ask(begin.Add(30*time.Second), 96, ""); strings.Contains(early.Text, "checking would take") {
		t.Fatal(early)
	}
	r := ask(begin.Add(2*time.Minute), 192, first.ID)
	if r.Since != first.ID || !strings.Contains(r.Text, "rose by 96 in 120 seconds") || !strings.Contains(r.Text, "about 28 minutes more") || !strings.Contains(r.Text, "192 provisional examples") || strings.Contains(r.Text, "remaining mission budget") {
		t.Fatal(r)
	}
	mixed := ask(begin.Add(4*time.Minute), 576, "")
	if !strings.Contains(mixed.Text, "rose by 480 in 240 seconds") || !strings.Contains(mixed.Text, "about 8 minutes more.") || !strings.Contains(mixed.Text, "latest 120 seconds alone suggest about 5 minutes more.") {
		t.Fatal(mixed)
	}
	pinned := ask(begin.Add(6*time.Minute), 768, r.ID)
	if !strings.Contains(pinned.Text, "rose by 576 in 240 seconds") || strings.Contains(pinned.Text, "seconds alone suggest") || !strings.Contains(pinned.Text, "about 6 minutes more.") {
		t.Fatal(pinned)
	}
	if again := ask(begin.Add(8*time.Minute), 768, ""); !strings.Contains(again.Text, "no reliable finish time") {
		t.Fatal(again)
	}
	after := ask(begin.Add(10*time.Minute), 864, "")
	if !strings.Contains(after.Text, "rose by 96 in 120 seconds") || !strings.Contains(after.Text, "about 14 minutes more") {
		t.Fatal(after)
	}
}

func TestRemainingRateGuards(t *testing.T) {
	start := time.Date(2031, 1, 1, 12, 0, 0, 0, time.UTC)
	end := start.Add(5 * time.Minute)
	original := Mission{ID: "test", Mode: Evaluation, State: "running", Generation: 3, Revision: 2, Slots: 28000, Expires: end.Add(3 * time.Hour),
		Corpus: &workset.Profile{Manifest: workset.Manifest{Matrix: Digest([]byte("matrix")), JobSeconds: 3600, Jobs: 33600, Cases: 48547233792}}}
	read := func(at time.Time, cases int) reading {
		return reading{State: "running", Slots: 28000, Generation: 3, LastPage: at, Provisional: cases}
	}
	first := recordedAnswer{Message: Message{Mission: original.ID, Revision: 2, ID: "receipt", At: start}, Checkpoint: read(start, 10_000_000_000)}
	latest := read(end, 15_000_000_000)
	latest.Grades = workset.Tally{Cases: 2_000_000_000, Jobs: 1000}
	if r := checkTime(original, first, latest, end); !strings.Contains(r, "7,000,000,000") || !strings.Contains(r, "23 minutes more") {
		t.Fatal(r)
	}
	limit := original
	limit.Expires = end.Add(2 * time.Minute)
	if r := checkTime(limit, first, latest, end); !strings.Contains(r, "would reach the mission time limit") {
		t.Fatal(r)
	}
	for _, name := range []string{"first", "other", "generation", "revision", "paused", "stale", "clock", "receipt", "slots", "retries", "retry", "regression", "expired", "same", "old", "terminal", "nonmatrix", "short", "future"} {
		m, p, r := original, first, latest
		switch name {
		case "first":
			p.ID = ""
		case "other":
			p.Mission = "other"
		case "generation":
			p.Checkpoint.Generation++
		case "revision":
			p.Revision--
		case "paused":
			p.Checkpoint.State = "paused"
		case "stale":
			r.LastPage = end.Add(-Lease - time.Second)
		case "clock":
			p.Checkpoint.LastPage = start.Add(time.Second)
		case "receipt":
			p.Checkpoint.LastPage = time.Time{}
		case "slots":
			p.Checkpoint.Slots--
		case "retries":
			p.Checkpoint.Retries++
		case "retry":
			m.MatrixRetries++
		case "regression":
			r.Provisional = 1
		case "expired":
			m.Expires = end
		case "same":
			r = p.Checkpoint
			r.LastPage = end
		case "old":
			p.At = end.Add(-time.Hour - time.Second)
			p.Checkpoint.LastPage = p.At
		case "terminal":
			m.State = "delivered"
		case "nonmatrix":
			m.Corpus = nil
		case "short":
			p.At = end.Add(-119 * time.Second)
			p.Checkpoint.LastPage = p.At
		case "future":
			p.At = end.Add(time.Second)
			p.Checkpoint.LastPage = p.At
		}
		if result := checkTime(m, p, r, end); strings.Contains(result, "checking would take") || strings.Contains(result, "would reach") {
			t.Fatal(name, result)
		}
	}
}

func TestRemainingPaceAnchor(t *testing.T) {
	start := time.Date(2031, 1, 1, 12, 0, 0, 0, time.UTC)
	end := start.Add(5 * time.Minute)
	m := Mission{ID: "scope", Mode: Evaluation, State: "running", Generation: 3, Revision: 2, Slots: 4, Expires: end.Add(3 * time.Hour),
		Corpus: &workset.Profile{Manifest: workset.Manifest{Matrix: Digest([]byte("matrix")), JobSeconds: 3600, Jobs: 4, Cases: 1536}}}
	read := func(at time.Time, cases int) reading {
		return reading{State: m.State, Slots: m.Slots, Generation: m.Generation, LastPage: at, Provisional: cases}
	}
	recent := end.Add(-30 * time.Second)
	p := recordedAnswer{Message: Message{Mission: m.ID, Revision: m.Revision, ID: "receipt", At: recent}, Checkpoint: read(recent, 550)}
	p.Checkpoint.FirstReport = &paceReading{At: start, Cases: 100}
	now := read(end, 600)
	now.FirstReport = firstReport(m, p, now, end)
	if now.FirstReport == nil || *now.FirstReport != *p.Checkpoint.FirstReport || !strings.Contains(checkTime(m, p, now, end), "rose by 500 in 300 seconds") {
		t.Fatal(now.FirstReport)
	}
	// A short plateau should not advance the count or reset the start.
	same := read(end, 550)
	same.FirstReport = firstReport(m, p, same, end)
	if same.FirstReport == nil || *same.FirstReport != *p.Checkpoint.FirstReport || strings.Contains(checkTime(m, p, same, end), "checking would take") {
		t.Fatal(same)
	}
	for _, test := range []string{"older", "future", "invalid", "drop", "expired", "generation", "budget", "revision", "different", "idle"} {
		q, r := p, now
		expected := paceReading{At: end, Cases: r.reported()}
		switch test {
		case "older":
			q.Checkpoint.FirstReport = &paceReading{start.Add(-time.Hour), 22}
			expected = paceReading{recent, 550}
		case "future":
			q.Checkpoint.FirstReport = &paceReading{end.Add(time.Minute), 1}
			expected = paceReading{recent, 550}
		case "invalid":
			q.Checkpoint.FirstReport = &paceReading{start, 551}
			expected = paceReading{recent, 550}
		case "drop":
			r.Provisional = 1
			expected.Cases = 1
		case "expired":
			q.Checkpoint.LastPage = recent.Add(-2 * Lease)
		case "generation":
			q.Checkpoint.Generation++
		case "budget":
			q.Checkpoint.Slots++
		case "revision":
			q.Revision++
		case "different":
			q.Mission = "another"
		case "idle":
			q.At = start
			q.Checkpoint.LastPage = start
			r.Provisional = 550
			expected.Cases = 550
		}
		r.FirstReport = firstReport(m, q, r, end)
		if r.FirstReport == nil || *r.FirstReport != expected || strings.Contains(checkTime(m, q, r, end), "checking would take") {
			t.Fatal(test, r.FirstReport, checkTime(m, q, r, end))
		}
	}
	// A slow interval can exceed the remaining time even while the longer
	// average still fits. Give the warning instead of the second duration.
	p.At = end.Add(-2 * time.Minute)
	p.Checkpoint = read(p.At, 599)
	p.Checkpoint.FirstReport = &paceReading{start, 100}
	now.FirstReport = firstReport(m, p, now, end)
	if s := checkTime(m, p, now, end); !strings.Contains(s, "would take about 10 minutes") || !strings.Contains(s, "beyond the mission time limit") {
		t.Fatal(s)
	}
}

func TestRemainingLastJobs(t *testing.T) {
	start := time.Date(2031, 1, 1, 12, 0, 0, 0, time.UTC)
	end := start.Add(2 * time.Minute)
	m := Mission{ID: "scope", Mode: Evaluation, State: "running", Generation: 3, Revision: 2, Slots: 4, Expires: end.Add(time.Hour),
		Corpus: &workset.Profile{Manifest: workset.Manifest{Matrix: Digest([]byte("matrix")), JobSeconds: 3600, Jobs: 4, Cases: 1536}}}
	early := reading{State: m.State, Slots: 4, Generation: 3, LastPage: start, Provisional: 96}
	p := recordedAnswer{Message: Message{Mission: m.ID, Revision: m.Revision, ID: "receipt", At: start}, Checkpoint: early}
	r := reading{State: m.State, Slots: 4, Generation: 3, LastPage: end, Provisional: 320, Grades: workset.Tally{Cases: 1152, Jobs: 3}}
	if s := checkTime(m, p, r, end); !strings.Contains(s, "fell from 4 to 1") || !strings.Contains(s, "rose by 1,376 in 120 seconds") || strings.Contains(s, "checking would take") {
		t.Fatal(s)
	}
	m.Expires = end.Add(time.Second)
	if s := checkTime(m, p, r, end); !strings.Contains(s, "would reach the mission time limit") {
		t.Fatal(s)
	}
}
