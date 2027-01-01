package core

import (
	"errors"
	"fmt"
	"strings"
)

// Blocker identifies a reported constraint or a runtime stop. Only code here supplies
// the label and guidance. The worker's own words stay in the message text.
// This record cannot grant authority or initiate a retry.
type Blocker struct {
	Role     string `json:"role"`
	Category string `json:"category"`
	Label    string `json:"label"`
	Guidance string `json:"guidance"`
}

func reportedBlocker(role, category string) *Blocker {
	b := &Blocker{Role: role, Category: category}
	switch category {
	case "missing_input":
		b.Label = "Missing input"
		b.Guidance = "The owner can add a non-sensitive clarification in a new revision. Keep credentials out of the conversation."
	case "irreversible":
		b.Label = "Irreversible decision"
		b.Guidance = "Review the consequences and look for a reversible objective. Resuming does not authorize an irreversible action."
	case "outside_scope":
		b.Label = "Outside scope"
		b.Guidance = "Compare the request with the approved scope. Narrow the objective or stop. Resuming grants no additional access."
	case "safety":
		b.Label = "Safety concern"
		b.Guidance = "Keep the mission stopped while you review the concern and supporting evidence. Review any open cases separately."
	default:
		// Never discard a stop because a provider omitted the category or
		// invented one. Unknown values do not become trusted labels.
		b.Category = "unspecified"
		b.Label = "Decision requested"
		b.Guidance = "Review the reported constraint and evidence before deciding whether to continue."
	}
	return b
}

// Include only instructions the owner supplied. A worker controls the
// wording of its report and cannot insert that text into the next objective.
func (t *Tx) clarifiedGoal(m Mission, c Control) (string, error) {
	if !t.Actor.human() || t.Actor.ID != m.Owner || m.Withheld >= m.Revision || !t.sourcesClear(m) {
		return "", ErrDenied
	}
	ownerPause := m.WaitForOwner && m.State == "paused" && m.Blocker != nil && m.Blocker.Role == "owner"
	if (m.State != "blocked" && !ownerPause) || m.Blocker == nil || m.Blocker.Category != "missing_input" ||
		m.Repairing || !t.Now.Before(m.Expires) || t.unsettled(m.ID) {
		return "", ErrConflict
	}
	if c.Proposed != 0 || c.OptIn || !validText(c.Text, 2000) {
		return "", ErrInvalid
	}
	if m.Spent+m.Held >= m.BaseBudget || m.LocalModel != "" && m.DeviceTurns >= DeviceCalls {
		return "", ErrLimit
	}
	return m.Goal + "\n\nOwner clarification\n" + c.Text, nil
}

func (q questionWords) decisionsFor(m Mission) bool {
	return q.decisions() || (m.State == "blocked" || m.State == "paused") && q.mentions("why stuck paused blocked blocker blockers wait waiting resume next needs unblock")
}

// Reported constraints and authoritative checks are deliberately separate.
// Answering a question never acknowledges a concern, resumes a mission,
// releases a grant or relies on a worker's interpretation of policy.
func (t *Tx) pauseExplanation(m Mission) string {
	rows := []string{fmt.Sprintf("Revision %d is %s.", m.Revision, m.State)}
	if m.WaitForOwner && m.Blocker != nil {
		rows = append(rows, m.Result, m.Blocker.Guidance)
	} else if b := m.Blocker; b != nil && m.State == "blocked" {
		if b.Role == "runtime" {
			rows = append(rows, "Stopped by Ensemble · "+b.Label+".", excerpt(m.Result, 720), b.Guidance)
		} else {
			author := "Lead"
			if b.Role == "verifier" {
				author = "Verifier"
			}
			rows = append(rows, fmt.Sprintf("%s reported %s. %q", author, strings.ToLower(b.Label), excerpt(m.Result, 720)), b.Guidance)
		}
	} else if m.Result != "" {
		rows = append(rows, excerpt(m.Result, 720))
	}
	switch {
	case !t.Now.Before(m.Expires):
		rows = append(rows, "This mission expired and cannot resume.")
	case m.CrossCheck != nil && m.CrossCheck.State == "different":
		rows = append(rows, "The independent comparison disagreed. Review both results. This check cannot resume.")
	case t.Workspace.Frozen || !t.ownerAuthorized(m):
		rows = append(rows, "Review the workspace and owner restrictions before continuing.")
	case t.openIncident(m.ID):
		rows = append(rows, "An open case is holding this work. Resolution requires a separate review.")
	case t.unsettled(m.ID):
		rows = append(rows, "Reconcile the unknown external calls before resuming.")
	case m.Held+m.Spent >= m.Budget && (m.Repairing || len(t.effects(m.ID)) == 0):
		rows = append(rows, "The mission budget is exhausted. Review the scope and costs. A retry still needs available budget.")
	}
	return strings.Join(rows, " ")
}

var (
	errRepeatedUpdate     = invalid("this update repeats your history. Take a new action based on the evidence")
	errConnectedStatement = invalid("replace or remove one complete executable line per file, including its indentation and final newline, in path order")
	errLocalStatement     = invalid("replace exactly one eligible line with a different statement ending in a single semicolon, or remove that line")
	errWhitespaceOnly     = invalid("only whitespace changed. Edit the faulty behavior")
	errRepeatedLine       = invalid("replacement duplicates an adjacent statement. Use an empty replacement to delete a redundant line")
)

// Classify only errors from the scheduler. No model-supplied category,
// uploaded text or provider diagnostic can create a permission decision.
func actionStop(err error) (string, *Blocker) {
	stop := &Blocker{Role: "runtime"}
	var reason string
	switch {
	case errors.Is(err, ErrDenied):
		stop.Category, stop.Label = "denied", "Action denied"
		reason = "Ensemble refused an action and stopped the mission."
		stop.Guidance = "Compare the assignment and its permissions with the goal. Resuming grants no additional access."
	case errors.Is(err, errExistingPatch):
		stop.Category, stop.Label = "duplicate_patch", "Repeated change"
		reason = "The last proposal duplicated an earlier candidate and the assignment reached its retry limit."
		stop.Guidance = "Review the earlier change and its verification result. A new attempt needs a different edit."
	case errors.Is(err, errRepeatedUpdate):
		stop.Category, stop.Label = "repeated_update", "Repeated update"
		reason = "The last progress note repeated an earlier update and the assignment reached its retry limit."
		stop.Guidance = "Check what the team has already tried before resuming or changing direction."
	case errors.Is(err, errLocalStatement), errors.Is(err, errConnectedStatement), errors.Is(err, errWhitespaceOnly), errors.Is(err, errRepeatedLine):
		stop.Category, stop.Label = "edit_format", "Invalid edit"
		reason = "The last replacement failed the edit checks and the assignment reached its retry limit."
		stop.Guidance = "Check the permitted files and the statement to replace. The team must propose a complete, distinct edit."
	default:
		stop.Category, stop.Label = "rejected_action", "Rejected action"
		reason = "Ensemble rejected the last action and the assignment reached its retry limit."
		stop.Guidance = "Review the denied attempts and current limits before resuming. No rejected action was approved."
	}
	return reason, stop
}

func retryLimit() *Blocker {
	return &Blocker{Role: "runtime", Category: "retry_limit", Label: "Retry limit reached",
		Guidance: "Review the last failed attempt and any outstanding charges. Resuming can incur additional cost."}
}
