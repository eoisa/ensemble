package core

import (
	"regexp"
	"strings"
)

// Only authenticated owner instructions can create an input hold. This
// recognizer can withhold work, never grant it. It is not a general
// language detector. The explicit switch has identical server enforcement.
var (
	ownerCondition = regexp.MustCompile(`\buntil i (?:give|send|select|choose|decide|provide|reply|answer|confirm|specify|pick|respond|tell)\b`)
	deferAction    = regexp.MustCompile(`\b(?:do not|don't|must not|cannot|can't|never) (?:begin|start|read|inspect|delegate|assign|investigate|open files|do any work|proceed)\b`)
	negatedWait    = regexp.MustCompile(`\b(?:don't|not|never|shouldn't|mustn't|no need to|(?:don't|not) (?:have|need) to|without having to) $`)
	directWait     = regexp.MustCompile(`\bwait for my (?:answer|selection|reply|choice|decision|confirmation|input) before (?:starting|beginning|reading|inspecting|delegating|assigning|doing any work|proceeding)\b`)
)

func requestsWait(goal string) bool {
	text := strings.Join(strings.Fields(strings.ToLower(strings.ReplaceAll(goal, "’", "'"))), " ")
	for _, match := range directWait.FindAllStringIndex(text, -1) {
		if !negatedWait.MatchString(text[:match[0]]) {
			return true
		}
	}
	for _, pair := range ownerCondition.FindAllStringIndex(text, -1) {
		if deferAction.MatchString(text[max(0, pair[0]-140):min(len(text), pair[1]+140)]) {
			return true
		}
	}
	return false
}

// Require the missing choice before creating even a lead assignment.
// No context, proposal, model call or paid reservation is issued here.
func (t *Tx) holdForOwner(m *Mission, explicit bool, text string) error {
	if !explicit && !requestsWait(text) {
		return nil
	}
	if !t.Actor.human() || t.Actor.ID != m.Owner {
		return ErrDenied
	}
	if m.Mode == Evaluation || m.Measurement != nil || m.ScaleReview != nil || m.RepeatPost != "" {
		return invalid("resolve the owner choice before starting a measured run, a scaling proposal or a fixed comparison")
	}
	if !validText(m.Goal+"\n\nOwner clarification\nYes", 4000) {
		return invalid("shorten the goal to leave room for an owner answer")
	}
	m.WaitForOwner = true
	m.State = "blocked"
	m.Blocker = &Blocker{Role: "owner", Category: "missing_input", Label: "Waiting for the owner",
		Guidance: "Only the mission owner can supply the missing choice. Answer to start a new revision or stop this mission."}
	m.Result = "You asked to wait for input. No one has been assigned to this revision."
	if explicit {
		m.Result = "The owner selected “Wait for my answer”. No one has been assigned to this revision."
	}
	return nil
}

func (t *Tx) dispatchOrWait(m Mission) error {
	if m.WaitForOwner {
		t.say(m, "ensemble-system", "blocked", m.Result)
		return t.failure
	}
	return t.startLead(m)
}
