package core

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/eoisa/ensemble/internal/workset"
)

// Only Message is published. Store a bounded reading of the authorized
// records alongside each immutable answer. No question text, source
// contents, forum data or event cursors are carried into a comparison.
type recordedAnswer struct {
	Message
	Checkpoint reading `json:"checkpoint"`
}

type reading struct {
	Position    int64         `json:"position"`
	Generation  int           `json:"generation"`
	State       string        `json:"state"`
	Slots       int           `json:"slots"`
	Counts      Counts        `json:"counts"`
	Budget      int64         `json:"budget"`
	Spent       int64         `json:"spent"`
	Held        int64         `json:"held"`
	Turns       int           `json:"turns,omitempty"`
	Grades      workset.Tally `json:"grades,omitzero"`
	Retries     int           `json:"retries,omitempty"`
	Provisional int           `json:"provisional,omitempty"`
	LastPage    time.Time     `json:"lastPage,omitzero"`
	FirstReport *paceReading  `json:"firstReport,omitempty"`
	Latest      string        `json:"latest,omitempty"`
	Delivery    string        `json:"delivery,omitempty"`
}

const lastAnswerSQL = `SELECT data FROM ensemble.messages
 WHERE tenant=$1 AND space=$2 AND mission=$3 AND message_revision=$4
 AND message_kind='answer' AND answer_position IS NOT NULL AND answer_actor=$5
 ORDER BY answer_position DESC LIMIT 1`

func (t *Tx) respond(m Mission, q Question) (recordedAnswer, error) {
	var last recordedAnswer
	t.read(lastAnswerSQL, &last, t.Tenant, t.Space, m.ID, m.Revision, t.Actor.ID)
	before := last
	compare, only := comparisonRequest(q.Text)
	compare = compare || q.Since != ""
	if q.Since != "" && q.Since != "last" {
		var err error
		before, err = t.ownAnswer(m, q.Since, last.Checkpoint.Position)
		if err != nil {
			return recordedAnswer{}, err
		}
	}
	current, kind := t.takeReading(m, last.Checkpoint.Position+1)
	current.FirstReport = firstReport(m, last, current, t.Now)
	answer := recordedAnswer{
		Message:    Message{Revision: m.Revision, ID: ID("msg"), Mission: m.ID, Author: "lead", Kind: "answer", At: t.Now, AskedBy: t.Actor.ID},
		Checkpoint: current,
	}
	var lookup questionWords
	if !compare || !only {
		lookup = terms(q.Text)
		// Preserve the specified comparison window. The next ordinary
		// question can still use the full run of comparable readings.
		display := current
		if compare {
			display.FirstReport = nil
		}
		answer.Text, answer.Evidence = t.explain(m, q.Text, q.snapshot, before, display)
	}
	if m.Corpus == nil && !lookup.repositoryChecks() && (lookup.verdicts() || compare && current.Latest != "" && current.Latest != before.Checkpoint.Latest) {
		if history, refs := t.recentVerdicts(m); history != "" {
			answer.Text = strings.TrimSpace(history + "\n\n" + answer.Text)
			answer.Evidence = uniqueReferences(append(refs, answer.Evidence...))
		}
	}
	if compare {
		answer.Since = before.ID
		text, refs := t.compareReadings(m, before, current, kind, lookup)
		if answer.Text != "" {
			text += "\n\n" + answer.Text
		}
		answer.Text = text
		answer.Evidence = uniqueReferences(append(answer.Evidence, refs...))
	}
	answer.Text = excerpt(answer.Text, 6000)
	return answer, t.failure
}

func comparisonRequest(text string) (compare, only bool) {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	phrase := strings.Join(words, " ")
	switch phrase {
	case "catch me up", "bring me up to speed", "what s new", "whats new", "what is new", "anything new", "any updates", "since then", "any changes since then", "what changed since then", "what changed since last time", "what changed since we last spoke", "what s changed since we last spoke", "what has changed since we last spoke", "what changed since i last asked", "what changed since my last question", "what changed since my last update":
		return true, true
	}
	// More specific requests still get the normal lookup, including the
	// explicit no-action notice for commands in the question field.
	for _, part := range []string{"since we last spoke", "since our last conversation", "since i last asked", "since my last question", "since my last update", "since your last answer", "since then", "since last time", "catch me up"} {
		if strings.Contains(" "+phrase+" ", " "+part+" ") {
			return true, false
		}
	}
	return false, false
}

func (t *Tx) takeReading(m Mission, position int64) (reading, string) {
	r := reading{Position: position, Generation: m.Generation, State: m.State, Slots: m.Slots, Counts: t.counts(m), Budget: m.Budget, Spent: m.Spent, Held: m.Held, Turns: m.DeviceTurns, Retries: m.MatrixRetries}
	if m.Tally != nil {
		r.Grades = *m.Tally
	}
	if m.Partial != nil {
		r.Provisional = m.Partial.Cases
		r.LastPage = m.Partial.At
	}
	var item struct{ ID, Kind string }
	t.read(`SELECT jsonb_build_object('id',id,'kind',data->>'kind') FROM ensemble.artifacts
 WHERE tenant=$1 AND space=$2 AND mission=$3 AND evidence_revision=$4
 ORDER BY logged_at DESC,id DESC LIMIT 1`, &item, t.Tenant, t.Space, m.ID, m.Revision)
	r.Latest = item.ID
	if m.Publish || m.Mode == Local {
		var steps []string
		for _, step := range t.effects(m.ID) {
			if step.Revision == m.Revision {
				steps = append(steps, step.Target, step.State, step.Head, step.Artifact, step.Verdict)
			}
		}
		if len(steps) > 0 {
			r.Delivery = fingerprint(steps)
		}
	}
	return r, item.Kind
}

func (t *Tx) compareReadings(m Mission, before recordedAnswer, now reading, kind string, lookup questionWords) (string, []string) {
	old, first := before.Checkpoint, before.ID == ""
	var rows, refs []string
	add := func(format string, args ...any) { rows = append(rows, fmt.Sprintf(format, args...)) }
	if first {
		add("This is your first saved check-in on revision %d. The mission is %s.", m.Revision, now.State)
	} else {
		add("Since your answer on %s · revision %d", before.At.UTC().Format("2 Jan 2006 at 15:04:05 UTC"), m.Revision)
		if old.State != now.State {
			add("The mission went from %s to %s.", old.State, now.State)
		} else if old.Generation != now.Generation {
			add("The mission is %s again. Previous work permissions were invalidated.", now.State)
		}
	}
	if first {
		add("%d of %d assignments accepted. %d leases held. The limit is %d slots.", now.Counts.Accepted, now.Counts.Total, now.Counts.Leased, now.Slots)
	} else if old.Counts != now.Counts || old.Slots != now.Slots {
		if old.Counts.Accepted != now.Counts.Accepted || old.Counts.Total != now.Counts.Total {
			add("Accepted assignments went from %d of %d to %d of %d.", old.Counts.Accepted, old.Counts.Total, now.Counts.Accepted, now.Counts.Total)
		}
		if old.Slots != now.Slots {
			add("The worker limit changed from %d to %d slots.", old.Slots, now.Slots)
		}
		if old.Counts.Ready != now.Counts.Ready || old.Counts.Leased != now.Counts.Leased {
			add("Current assignments · %d ready, %d leased.", now.Counts.Ready, now.Counts.Leased)
		}
	}
	if now.Counts.Leased > 0 && (first || old.Counts != now.Counts) {
		add("A lease alone does not establish active work.")
	}
	if first || old.Spent != now.Spent || old.Held != now.Held || old.Budget != now.Budget {
		if first {
			add("Spent %s. Reserved %s. Budget %s.", moneyText(now.Spent), moneyText(now.Held), moneyText(now.Budget))
		} else {
			if old.Spent != now.Spent {
				add("Spend went from %s to %s.", moneyText(old.Spent), moneyText(now.Spent))
			}
			if old.Held != now.Held {
				add("Reservations went from %s to %s.", moneyText(old.Held), moneyText(now.Held))
			}
			if old.Budget != now.Budget {
				add("The budget changed from %s to %s.", moneyText(old.Budget), moneyText(now.Budget))
			}
		}
	}
	if now.Turns != old.Turns {
		add("Local model turns authorized so far · %d.", now.Turns)
	}
	if m.Corpus != nil {
		if now.Grades != old.Grades || first {
			add("%d of %d jobs graded. %d of %d graded cases passed.", now.Grades.Jobs, m.Corpus.Jobs, now.Grades.Passed, now.Grades.Cases)
		}
		if now.Provisional != old.Provisional || first && now.Provisional > 0 {
			add("Unfinished jobs currently report %d provisional cases. They carry no grade or activity credit.", now.Provisional)
		}
		if now.Retries != old.Retries {
			add("The team has used %d of %d shared retries.", now.Retries, m.Corpus.Retries)
		}
	}
	if now.Latest != "" && now.Latest != old.Latest {
		label := map[string]string{"finding": "a finding", "baseline": "a baseline measurement", "report": "a report", "patch": "a proposed change", "verdict": "a check result", "tool": "an analysis result"}[kind]
		if label == "" {
			label = "a supporting record"
		}
		add("The latest evidence is %s.", label)
		refs = append(refs, now.Latest)
	}
	if !lookup.delivery(m) && (now.Delivery != old.Delivery || m.State == "partial" && now.Delivery != "") {
		summary, ids := t.publicationAnswer(m)
		rows = append(rows, summary)
		refs = append(refs, ids...)
	}
	if len(rows) == 1 && now.Delivery == old.Delivery {
		add("The mission is %s. The tracked totals and latest evidence are unchanged.", now.State)
	}
	if !lookup.decisionsFor(m) && (m.State == "blocked" || m.State == "paused" || m.ScaleReview != nil) {
		rows = append(rows, t.decisionAnswer(m))
	}
	return strings.Join(rows, "\n"), refs
}

// Always decode into an empty value. Legacy answers have no operator
// checkpoint and must never inherit one from a different row.
func (t *Tx) ownAnswer(m Mission, id string, latest int64) (recordedAnswer, error) {
	defer t.preferRange()()
	var a recordedAnswer
	if !t.get("messages", id, &a) || a.ID != id || a.Mission != m.ID || a.Revision != m.Revision || a.Kind != "answer" || a.Author != "lead" || a.AskedBy != t.Actor.ID || a.Checkpoint.Position < 1 || a.Checkpoint.Position > latest {
		return recordedAnswer{}, ErrMissing
	}
	return a, nil
}
