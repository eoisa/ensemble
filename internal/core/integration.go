package core

import (
	"reflect"
	"slices"
	"strings"

	"github.com/eoisa/ensemble/internal/project"
)

// Integrate chooses existing, independently checked work. The planner gets
// no direct write grant and cannot supply new content, offsets or paths.
// Even a failed component may be needed when several files jointly enforce
// a behavior. Always check the entire result against the unchanged baseline.
func (t *Tx) integrate(m Mission, x *Task, a Action) error {
	profile, paired := m.PairProfile()
	if m.DetachedPair && !paired {
		return ErrDenied
	}
	local := m.splitChecks() || m.PairStatements()
	if m.Mode != Connected && !local || m.Deliverable != "change" || m.Mode == Connected && m.LocalModel != "" || m.Corpus != nil || x.Depth >= MaxDepth ||
		!x.Grant.Plan || !slices.Contains(x.Grant.Delegate, "builder") || x.Role != "lead" && x.Role != "coordinator" {
		return ErrDenied
	}
	if local && (x.Depth >= 4 || t.counts(m).Total >= 48) {
		return ErrLimit
	}
	if len(a.Parts) < 2 || len(a.Parts) > 12 || !validText(a.Text, 2000) ||
		!reflect.DeepEqual(a, Action{Kind: "integrate", Text: a.Text, Parts: a.Parts}) {
		return invalid("choose 2 to 12 existing patch IDs and explain why they belong together")
	}
	if paired && len(a.Parts) != 2 {
		return invalid("select exactly two independently checked statements")
	}
	var input Exposure
	if !t.get("exposures", x.Attempt, &input) || input.Mission != m.ID || input.Task != x.ID || input.Revision != m.Revision {
		return ErrDenied
	}
	snap, err := t.Snapshot(m.Snapshot)
	if err != nil {
		return err
	}
	base := snap.Hash()
	var edits []project.Edit
	var parts []Component
	paths := map[string]bool{}
	authors := map[string]bool{}
	baseline, total := -1, profile.Count
	for _, id := range a.Parts {
		if !ValidID(id) || !slices.Contains(input.Artifacts, id) {
			return invalid("read the component patches and their verdicts using evidence by ID")
		}
		part, proof, err := t.assessed(m, id)
		if err != nil {
			return err
		}
		if !slices.Contains(input.Artifacts, proof.ID) {
			return invalid("read the component's independent verdict using evidence by ID")
		}
		if part.Base != base || part.Author == x.Attempt || proof.Author == x.Attempt {
			return ErrDenied
		}
		if paired {
			score := proof.Scores
			if len(part.Parts) != 0 || len(part.Edits) != 1 || proof.Passed || score == nil || !score.Valid(false) ||
				total != 0 && score.Total != total || score.Total < 2 || score.Total > 96 || score.Baseline >= score.Total ||
				baseline != -1 && baseline != score.Baseline ||
				part.Author == "" || proof.Author == "" || authors[part.Author] || authors[proof.Author] {
				return invalid("choose two different builder attempts with independent partial grades from the same baseline")
			}
			authors[part.Author], authors[proof.Author] = true, true
			baseline, total = score.Baseline, score.Total
		}
		built, diff, err := snap.Apply(part.Edits)
		if err != nil || built.Hash() != part.Hash || diff != part.Body {
			return ErrDenied
		}
		for _, edit := range part.Edits {
			if len(m.Editable) > 0 && !slices.Contains(m.Editable, edit.Path) {
				return ErrDenied
			}
			if paths[edit.Path] && !paired {
				return invalid("component patches overlap. Assign one builder to reconcile that file against the original base")
			}
			paths[edit.Path] = true
			edits = append(edits, edit)
		}
		parts = append(parts, Component{Patch: part.ID, Verdict: proof.ID})
	}
	if paired {
		e, ok := profile.Pair(snap, edits[0], edits[1])
		if !ok {
			return invalid("select distinct replacements of two original statements in the approved file")
		}
		edits = []project.Edit{e}
	}
	slices.SortFunc(edits, func(a, b project.Edit) int { return strings.Compare(a.Path, b.Path) })
	if local && !m.Checks.AllowsFiles(snap, m.Helpers, edits) {
		return ErrDenied
	}
	next, diff, err := snap.Apply(edits)
	if err != nil {
		return invalid(err.Error())
	}
	hash := next.Hash()
	var exists bool
	t.read(`SELECT EXISTS(SELECT 1 FROM ensemble.artifacts WHERE tenant=$1 AND space=$2 AND mission=$3
   AND evidence_revision=$4 AND data->>'kind'='patch' AND data->>'hash'=$5)`, &exists, t.Tenant, t.Space, m.ID, m.Revision, hash)
	if exists {
		return invalid("a candidate with these contents already exists. Inspect its verdict")
	}
	// All checks above precede any writes. A rejected request creates neither
	// a partial patch nor a verifier waiting for work that was never accepted.
	patch := t.artifact(m, *x, Artifact{Kind: "patch", Title: "Combined changes", Body: diff, Parts: parts, Edits: edits, Base: base, Hash: hash})
	check := Task{ID: ID("task"), Mission: m.ID, Parent: x.ID, Revision: m.Revision, Role: "verifier",
		Name: "Combined checks", Goal: "Check the entire combined candidate against the original criteria.",
		Depth: x.Depth + 1, Grant: grant("verifier", false), State: "ready", Artifact: patch.ID, Created: t.Now, ReadyAt: t.Now}
	t.putTask(&check)
	t.record(Event{Actor: x.Attempt, Subject: check.ID, Mission: m.ID, Kind: "task.created", Detail: check.Name})
	x.History = append(x.History, "Combined patch "+patch.ID+" requires its own independent verdict. "+a.Text)
	x.State = "waiting"
	t.putTask(x)
	if x.Role == "lead" {
		t.say(m, "lead", "plan", a.Text)
	}
	return t.failure
}
