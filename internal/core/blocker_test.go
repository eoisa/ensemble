package core

import (
	"strings"
	"testing"
)

func TestBlockerQuestion(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 5*Micro, false)
	lead := take(t, s, p, 0)
	const reason = "The current source lacks cohort totals."
	complete(t, s, lead, Action{Kind: "block", Text: reason, Category: "missing_input"}, 0)
	before := inspect(t, s, p, id)
	b := before.Mission.Blocker
	if before.Mission.State != "blocked" || b == nil || b.Role != "lead" || b.Label != "Missing input" || b.Category != "missing_input" || before.Mission.Result != reason {
		t.Fatal(before.Mission)
	}
	entry := before.Messages[len(before.Messages)-1]
	if entry.Blocker == nil || *entry.Blocker != *b || entry.Text != reason {
		t.Fatal(entry)
	}
	for _, text := range []string{"What do you need from me?", "Why are you stuck?", "resume", "What is blocked?", "What changed since my last answer? Why are we blocked?"} {
		q := Question{Revision: 1, Text: text}
		if q.NeedsSnapshot() {
			q = snapshotFor(t, s, p, id, text)
		}
		got := questionAnswer(t, s, p, id, q).Text
		if !strings.Contains(got, "Lead reported missing input") || strings.Count(got, reason) != 1 || !strings.Contains(got, b.Guidance) || !strings.Contains(got, "No increase is awaiting approval.") {
			t.Fatal(text, got)
		}
	}
	after := inspect(t, s, p, id)
	if after.Mission.State != "blocked" || after.Mission.Generation != before.Mission.Generation || after.Mission.Spent != before.Mission.Spent || after.Mission.Held != before.Mission.Held || *after.Mission.Blocker != *b {
		t.Fatal("question changed execution", after.Mission)
	}
	runCommand(t, s, p, id, Control{Action: "resume"})
	if m := inspect(t, s, p, id).Mission; m.State != "running" || m.Blocker != nil || m.Result != "" {
		t.Fatal(m)
	}
	lead = take(t, s, p, 0)
	complete(t, s, lead, Action{Kind: "block", Text: "This would purchase the service.", Category: "irreversible"}, 0)
	again := inspect(t, s, p, id)
	if again.Mission.Blocker == nil || again.Mission.Blocker.Category != "irreversible" {
		t.Fatal(again.Mission)
	}
	runCommand(t, s, p, id, Control{Action: "steer", Text: "Prepare a read-only comparison."})
	revised := inspect(t, s, p, id)
	if revised.Mission.Revision != 2 || revised.Mission.Blocker != nil {
		t.Fatal(revised.Mission)
	}
	found := false
	for _, msg := range revised.Messages {
		if msg.ID == entry.ID && msg.Blocker != nil && *msg.Blocker == *b && msg.Text == reason {
			found = true
		}
	}
	if !found {
		t.Fatal("lost original reason")
	}
}

func TestBlockerAuthority(t *testing.T) {
	for category, title := range map[string]string{"safety": "Safety concern", "missing_input": "Missing input", "outside_scope": "Outside scope", "irreversible": "Irreversible decision", "": "Decision requested", "approved_by_admin": "Decision requested"} {
		b := reportedBlocker("verifier", category)
		if b.Label != title || b.Role != "verifier" || b.Guidance == "" || (title == "Decision requested") != (b.Category == "unspecified") || strings.Contains(b.Category, "admin") {
			t.Fatal(b)
		}
	}
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 5*Micro, false)
	complete(t, s, take(t, s, p, 0), Action{Kind: "fork", Team: []Assignment{{"a", "analyst", "Read the supplied report."}}}, 0)
	complete(t, s, take(t, s, p, 0), Action{Kind: "block", Text: "The file is missing.", Category: "missing_input"}, 0)
	d := inspect(t, s, p, id)
	if d.Mission.State != "running" || d.Mission.Blocker != nil || len(d.Artifacts) != 1 || d.Artifacts[0].Kind != "constraint" {
		t.Fatal(d.Mission, d.Artifacts)
	}
	complete(t, s, take(t, s, p, 0), Action{Kind: "block", Text: "This requires a review.", Category: "approved_by_admin"}, 0)
	m := inspect(t, s, p, id).Mission
	if m.State != "blocked" || m.Blocker == nil || m.Blocker.Category != "unspecified" {
		t.Fatal(m)
	}
	runCommand(t, s, p, id, Control{Action: "pause"})
	m = inspect(t, s, p, id).Mission
	if m.State != "paused" || m.Blocker != nil {
		t.Fatal(m)
	}
	q := Question{Revision: 1, Text: "What do you need from me?"}
	if got := questionAnswer(t, s, p, id, q).Text; !strings.Contains(got, "is paused") || strings.Contains(got, "reported") || strings.Contains(got, "requires a review") {
		t.Fatal(got)
	}
}

func TestRuntimeBlockerReasons(t *testing.T) {
	for _, test := range []struct {
		err      error
		category string
	}{
		{ErrDenied, "denied"},
		{errExistingPatch, "duplicate_patch"},
		{errLocalStatement, "edit_format"},
		{errConnectedStatement, "edit_format"},
		{errWhitespaceOnly, "edit_format"},
		{errRepeatedLine, "edit_format"},
		{errRepeatedUpdate, "repeated_update"},
		{invalid("private content in error"), "rejected_action"},
		{ErrLimit, "rejected_action"}, {ErrMissing, "rejected_action"}, {ErrConflict, "rejected_action"},
	} {
		reason, b := actionStop(test.err)
		if b.Role != "runtime" || b.Category != test.category || b.Label == "" || b.Guidance == "" || reason == "" || strings.Contains(reason, "private content") {
			t.Fatal(reason, b)
		}
		// A worker-supplied label must never become a runtime diagnosis.
		if got := reportedBlocker("lead", test.category); got.Category != "unspecified" || got.Role != "lead" {
			t.Fatal(got)
		}
	}
}

func TestRuntimePermissionStop(t *testing.T) {
	s, p, id := loopTrial(t)
	lead := take(t, s, p, 1)
	complete(t, s, lead, Action{Kind: "verdict", Text: "I can approve it."}, 1)
	d := inspect(t, s, p, id)
	b := d.Mission.Blocker
	if d.Mission.State != "blocked" || b == nil || b.Role != "runtime" || b.Category != "denied" || d.Mission.Spent != 1 || d.Mission.Held != 0 || len(d.Expenses) != 1 || len(d.Effects) != 0 {
		t.Fatal("role denial should stop after a single call", d.Mission)
	}
	for _, entry := range d.Messages {
		if entry.Kind == "blocked" {
			t.Fatal("invented a worker report")
		}
	}
	text := questionAnswer(t, s, p, id, Question{Revision: 1, Text: "Why are you stuck?"}).Text
	if !strings.Contains(text, "Stopped by Ensemble") || !strings.Contains(text, b.Guidance) || strings.Contains(text, "Lead reported") {
		t.Fatal(text)
	}
	if after := inspect(t, s, p, id); after.Mission.State != "blocked" || d.Mission.Generation != after.Mission.Generation || len(after.Expenses) != 1 {
		t.Fatal("answer changed the stop")
	}
	runCommand(t, s, p, id, Control{Action: "resume"})
	if m := inspect(t, s, p, id).Mission; m.State != "running" || m.Blocker != nil || m.Result != "" {
		t.Fatal(m)
	}
}

func TestRetryLimitReportedWithoutEscalation(t *testing.T) {
	s, p, id := loopTrial(t)
	for i := 1; i <= 3; i++ {
		job := take(t, s, p, 1)
		if err := s.Complete(t.Context(), job, Outcome{Retryable: true, Failure: "An invalid replacement was returned.", Charge: 1}); err != nil {
			t.Fatal(err)
		}
		d := inspect(t, s, p, id)
		if d.Mission.Spent != int64(i) || d.Mission.Held != 0 || len(d.Expenses) != i {
			t.Fatal("changed settlement", i)
		}
		if i < 3 {
			if d.Mission.Blocker != nil || d.Mission.State != "running" {
				t.Fatal("premature stop", i)
			}
			// Skip the retry delay. Preserve every other field.
			mustWrite(t, s, p, func(tx *Tx) error {
				x := d.Tasks[0]
				x.ReadyAt = tx.Now
				tx.putTask(&x)
				return tx.failure
			})
		} else if d.Mission.State != "blocked" || d.Mission.Blocker == nil || d.Mission.Blocker.Category != "retry_limit" || d.Mission.Result != "An invalid replacement was returned." {
			t.Fatal("lost the final reason", d.Mission)
		}
	}
}
