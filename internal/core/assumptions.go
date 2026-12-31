package core

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// Assumption is an attributed, revisable statement about the approach.
// Recording one confers no permission and earns no evidence credit.
type Assumption struct {
	Premise     string `json:"premise"`
	Alternative string `json:"alternative"`
	Check       string `json:"check"`
}

func (a Assumption) valid() bool {
	seen := map[string]bool{}
	for _, line := range []string{a.Premise, a.Alternative, a.Check} {
		normal := strings.ToLower(strings.Join(strings.Fields(line), " "))
		if !validText(line, 320) || strings.IndexFunc(line, unicode.IsControl) >= 0 ||
			strings.ContainsAny(line, "\u2028\u2029") || seen[normal] {
			return false
		}
		seen[normal] = true
	}
	return true
}

func (a Action) validateAssumption(m Mission, x Task) error {
	if a.Assumption == nil {
		return nil
	}
	if x.Role != "lead" || x.Parent != "" || x.Attempt == "" || (a.Kind != "fork" && a.Kind != "note") || m.Mode == Evaluation ||
		m.RepeatPost != "" || x.Mission != m.ID || x.Revision != m.Revision || m.Withheld >= m.Revision {
		return ErrDenied
	}
	if !a.Assumption.valid() || !validText(a.Text, 8000) {
		return invalid("give a plan with three distinct, single-line statements for premise, alternative and check")
	}
	return nil
}

// Call only after the action, its grant and every proposed child have
// passed validation. A denied or stale attempt cannot supersede the lead.
func (t *Tx) leadMessage(m *Mission, x Task, a Action, kind string) {
	msg := Message{Revision: m.Revision, ID: ID("msg"), Mission: m.ID, Author: "lead", Text: a.Text, Kind: kind, At: t.Now}
	if a.Assumption != nil {
		msg.Assumption = a.Assumption
		msg.Evidence = t.assumptionSources(*m, x)
		if len(msg.Evidence) > 0 {
			msg.ObservationNote = observationNote(*m)
		}
		msg.Attempt = x.Attempt
		msg.Task = x.ID
		m.AssumptionID = msg.ID
	}
	t.addMessage(msg)
	if msg.Assumption != nil {
		t.record(Event{Actor: x.Attempt, Subject: msg.ID, Mission: m.ID, Kind: "assumption.recorded", Detail: "The lead recorded a working assumption, alternative and check"})
	}
}

// Resolve the pointer under the same authorization snapshot as the detail
// or owner question. Earlier revisions remain in their original conversation.
func (t *Tx) currentAssumption(m Mission) *Message {
	if m.AssumptionID == "" || m.Withheld >= m.Revision {
		return nil
	}
	var msg Message
	if !t.get("messages", m.AssumptionID, &msg) || msg.Mission != m.ID || msg.Revision != m.Revision ||
		msg.ID != m.AssumptionID || msg.Author != "lead" || msg.Task == "" || msg.Attempt == "" || msg.Assumption == nil ||
		(msg.Kind != "plan" && msg.Kind != "progress") {
		t.fail(ErrMissing)
		return nil
	}
	return &msg
}

func (a Assumption) summary(delivered bool) string {
	stage := "Working"
	if delivered {
		stage = "Planning"
	}
	return stage + " assumption from the lead\n" + a.Premise + "\nAlternative considered · " + a.Alternative + "\nProposed check · " + a.Check
}

// PlanOutcome pairs one lead statement with a separately verified delivery.
// It makes no judgment about the truth of free-form planning text.
type PlanOutcome struct {
	TestedFunction string       `json:"testedFunction,omitempty"`
	Mission        string       `json:"mission"`
	Revision       int          `json:"revision"`
	Assumption     string       `json:"assumption"`
	Patch          string       `json:"patch"`
	Verdict        string       `json:"verdict"`
	Paths          []string     `json:"paths"`
	Scores         *CheckScores `json:"scores,omitempty"`
}

func (t *Tx) planOutcome(m Mission, msg *Message) *PlanOutcome {
	if msg == nil || msg.ID != m.AssumptionID || msg.Mission != m.ID || msg.Revision != m.Revision || m.Repairing || m.State != "delivered" || m.Candidate == "" {
		return nil
	}
	selected, err := t.checkedPatch(m)
	if err != nil {
		return nil
	}
	o := &PlanOutcome{Mission: m.ID, Revision: m.Revision, Assumption: msg.ID, Patch: selected.patch.ID, Verdict: selected.verdict.ID}
	for _, edit := range selected.patch.Edits {
		o.Paths = append(o.Paths, edit.Path)
	}
	slices.Sort(o.Paths)
	if c := m.Checks; c != nil {
		o.TestedFunction = c.Function
	}
	if s := selected.verdict.Scores; s != nil && s.Valid(true) {
		o.Scores = s
	}
	return o
}

func (o PlanOutcome) summary() string {
	proof := "The independent checker accepted this patch."
	if s := o.Scores; s != nil {
		proof = fmt.Sprintf("Passing checks went from %d to %d out of %d.", s.Baseline, s.Candidate, s.Total)
	}
	if o.TestedFunction != "" {
		proof = "Tested " + o.TestedFunction + ". " + proof
	}
	return "Delivered change\nChanged " + strings.Join(o.Paths, ", ") + ". " + proof + " Compare the change with the earlier assumption. The checks alone cannot establish its cause or impact on users."
}
