package core

import (
	"fmt"
	"slices"
	"strings"
)

func (t *Tx) decisionDigest(m Mission, d Decision) string {
	d.Digest = ""
	return fingerprint([]any{d, m.Budget, m.Slots, m.Owner, m.Snapshot, m.Publish, t.Workspace.Budget, t.Workspace.MaxWorkers, t.Workspace.AllowLarge})
}

func decisionLimit(d Decision) string {
	if d.Kind == "scale" {
		return fmt.Sprintf("%d worker slots", d.Proposed)
	}
	return moneyText(d.Proposed) + " budget"
}

// Only persisted proposals in the current revision can be described.
// Free text in a request cannot supply a limit or change the decision.
func (t *Tx) decisionAnswer(m Mission) string {
	var parts []string
	if m.State == "blocked" || m.State == "paused" {
		parts = append(parts, t.pauseExplanation(m))
	}
	pending := list[Decision](t, `SELECT data FROM ensemble.decisions
 WHERE tenant=$1 AND space=$2 AND mission=$3 AND (data->>'revision')::int=$4
 AND (data->>'generation')::int=$5 AND data->>'state'='pending' AND (data->>'expires')::timestamptz>$6
 ORDER BY (data->>'expires')::timestamptz,id LIMIT 4`, t.Tenant, t.Space, m.ID, m.Revision, m.Generation, t.Now)
	if !m.Terminal() && t.Now.Before(m.Expires) && len(pending) > 0 {
		if t.Workspace.Frozen || t.openIncident(m.ID) || !t.ownerAuthorized(m) {
			parts = append(parts, "Current workspace or mission restrictions prevent approvals.")
		} else {
			for _, d := range pending[:min(3, len(pending))] {
				if t.decisionDigest(m, d) != d.Digest || d.Mission != m.ID || d.Kind != "budget" && d.Kind != "scale" {
					parts = append(parts, "A proposal no longer matches its original authority. Review the current limits.")
					continue
				}
				parts = append(parts, fmt.Sprintf("Awaiting the mission owner’s approval for %s until %s.", decisionLimit(d), d.Expires.UTC().Format("15:04:05 UTC")))
			}
			if len(pending) > 3 {
				parts = append(parts, "Additional proposals appear in the mission controls.")
			}
			if len(pending) > 1 {
				parts = append(parts, "Approving one increase cancels the other proposals.")
			}
			if m.State == "paused" || m.State == "blocked" {
				parts = append(parts, "The mission still needs an explicit resume after an increase.")
			}
		}
	} else {
		parts = append(parts, "No increase is awaiting approval.")
	}
	history := list[Decision](t, `SELECT data FROM ensemble.decisions
 WHERE tenant=$1 AND space=$2 AND mission=$3 AND (data->>'revision')::int=$4
 AND data->>'state' IN ('approved','rejected') ORDER BY (data->>'expires')::timestamptz DESC,id LIMIT 3`, t.Tenant, t.Space, m.ID, m.Revision)
	for _, d := range history {
		parts = append(parts, fmt.Sprintf("Recorded decision for %s · %s by %s.", decisionLimit(d), d.State, d.Responder))
	}
	parts = append(parts, fmt.Sprintf("Current limits are %d worker slots and %s.", m.Slots, moneyText(m.Budget)))
	return strings.Join(parts, " ")
}

func checkNames(e Effect) string {
	if !ValidFailures(e.FailedChecks) {
		return ""
	}
	var names []string
	for _, c := range e.FailedChecks {
		names = append(names, fmt.Sprintf("%s (run %d)", c.Name, c.Run))
	}
	return strings.Join(names, ", ")
}

func (t *Tx) publicationAnswer(m Mission) (string, []string) {
	effects := t.effects(m.ID)
	var steps, notes, refs []string
	for _, step := range effects {
		if step.Revision != m.Revision || step.Mission != m.ID {
			continue
		}
		label := strings.ReplaceAll(strings.TrimLeft(step.Target, "0123456789-"), "-", " ")
		steps = append(steps, label+" "+step.State)
		if step.State == "unknown" {
			notes = append(notes, "The "+label+" outcome is unconfirmed. Verify the remote state before another write.")
		}
		if step.Target == "1-branch" && m.RequireHoldout && step.Artifact == m.Candidate && !m.Repairing {
			switch {
			case step.Holdout != nil && step.Holdout.Passed:
				notes = append(notes, "Extra owner checks passed for the selected patch before publication.")
			case step.Holdout != nil:
				notes = append(notes, "Extra owner checks rejected this patch. Nothing was sent to GitHub for this version.")
			case step.State == "failed":
				notes = append(notes, "Extra owner checks were unavailable. This version cannot be published without them.")
			default:
				notes = append(notes, "Extra owner checks are required before GitHub receives this patch.")
			}
		}
		if step.Target == "3-checks" && m.Mode == Connected && step.Artifact == m.Candidate {
			switch step.State {
			case "confirmed":
				notes = append(notes, "Required GitHub checks were confirmed for commit "+step.Head+".")
			case "failed":
				failure := "The GitHub checks step failed."
				if names := checkNames(step); names != "" {
					failure = "Required GitHub CI failed on " + step.Head + " · " + names + "."
				}
				notes = append(notes, failure+" The independent checker and repository CI are separate.")
			}
		}
	}
	if len(steps) == 0 {
		if m.Publish {
			return "No GitHub publication receipt is recorded for this revision. Ensemble cannot merge or deploy.", nil
		}
		return "This revision has no GitHub publication authority. Ensemble cannot merge or deploy.", nil
	}
	summary := "GitHub publication · " + strings.Join(steps, ", ") + "."
	if m.Mode == Local {
		summary = "Local simulation · " + strings.Join(steps, ", ") + ". No GitHub writes were sent."
	} else if m.Repairing && len(m.Repairs) > 0 {
		prior := m.Repairs[len(m.Repairs)-1].Check
		if prior.Artifact == m.Candidate && prior.Revision == m.Revision && prior.Mission == m.ID {
			refs = []string{prior.Artifact, prior.Verdict}
		}
		notes = append(notes, fmt.Sprintf("Correction %d of %d requires a new patch and its own independent check before the same pull request can change. The earlier passing verdict applies only to the previous patch.", len(m.Repairs), m.RepairLimit))
	} else if len(m.Repairs) > 0 {
		notes = append(notes, fmt.Sprintf("%d of %d authorized correction rounds have been used.", len(m.Repairs), m.RepairLimit))
	}
	if m.Mode == Connected {
		for i, prior := range m.Repairs {
			if m.Repairing && i == len(m.Repairs)-1 {
				continue
			}
			e := prior.Check
			if e.Mission != m.ID || e.Revision != m.Revision {
				continue
			}
			if names := checkNames(e); names != "" {
				notes = append(notes, fmt.Sprintf("Earlier failure before correction %d · %s.", i+1, excerpt(names, 300)))
			}
		}
	}
	notes = append(notes, "Ensemble cannot merge or deploy.")
	return summary + " " + strings.Join(notes, " "), refs
}

func uniqueReferences(ids []string) []string {
	var refs []string
	for _, id := range ids {
		if id != "" && !slices.Contains(refs, id) {
			refs = append(refs, id)
		}
	}
	return refs
}
