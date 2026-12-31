package providers

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

// Rank only complete, independently graded components from this revision.
// None of the scores authorize publication. A joint patch always goes
// through the verifier again. A choice is a suggestion, never a dispatch.
func fileTeamChoice(j core.Job) core.Action {
	m, x := j.Mission, j.Task
	if !m.FileTeam() || !x.Grant.Plan || !slices.Contains(x.Grant.Delegate, "builder") || len(passingIDs(j)) > 0 || (x.Role != "lead" && x.Role != "coordinator") {
		return core.Action{}
	}
	paths := slices.Clone(m.Editable)
	slices.Sort(paths)
	for i, path := range paths {
		if !project.Modifiable(path) || j.Snapshot.Files[path] == "" || i > 0 && path == paths[i-1] {
			return core.Action{}
		}
	}
	base := j.Snapshot.Hash()
	verdicts := map[string]core.Artifact{}
	existing := map[string]bool{}
	for _, a := range j.Artifacts {
		if a.Mission != m.ID || a.Revision != m.Revision || a.Base != base {
			continue
		}
		if a.Kind == "patch" {
			existing[a.Hash] = true
		}
		if a.Kind != "verdict" || a.Passed || a.Scores == nil || a.Scores.Total < 2 || a.Scores.Total > 96 || !a.Scores.Valid(false) || a.Scores.Candidate < a.Scores.Baseline || a.Scores.Baseline >= a.Scores.Total || a.Author == "" || a.Author == x.Attempt || !core.ValidID(a.ID) {
			continue
		}
		verdicts[a.Verifies] = a
	}
	var parts []core.Artifact
	for _, a := range j.Artifacts {
		proof, ok := verdicts[a.ID]
		if !ok || a.Kind != "patch" || !core.ValidID(a.ID) || a.Mission != m.ID || a.Revision != m.Revision || a.Base != base || proof.Hash != a.Hash || a.Author == "" || a.Author == proof.Author || a.Author == x.Attempt || len(a.Parts) != 0 || len(a.Edits) != 1 || !slices.Contains(paths, a.Edits[0].Path) {
			continue
		}
		built, diff, err := j.Snapshot.Apply(a.Edits)
		if err != nil || built.Hash() != a.Hash || diff != a.Body {
			continue
		}
		parts = append(parts, a)
	}
	slices.SortStableFunc(parts, func(a, b core.Artifact) int {
		left, right := verdicts[a.ID].Scores, verdicts[b.ID].Scores
		if left.Candidate != right.Candidate {
			return right.Candidate - left.Candidate
		}
		return strings.Compare(a.Edits[0].Path, b.Edits[0].Path)
	})
	// Bound the search by fixing the strongest compatible component for
	// each file. If that assembly failed, vary one assignment at a time.
	strongest := map[string]core.Artifact{}
	authors := map[string]bool{}
	var chosen []string
	var scale *core.CheckScores
	for _, part := range parts {
		path, v := part.Edits[0].Path, verdicts[part.ID]
		if _, ok := strongest[path]; ok || authors[part.Author] || authors[v.Author] || scale != nil && (scale.Baseline != v.Scores.Baseline || scale.Total != v.Scores.Total) {
			continue
		}
		scale = v.Scores
		strongest[path] = part
		authors[part.Author], authors[v.Author] = true, true
		chosen = append(chosen, path)
		if len(chosen) == 12 {
			break
		}
	}
	if len(chosen) > 1 {
		ordered := slices.Sorted(slices.Values(chosen))
		assemble := func(other core.Artifact) core.Action {
			var ids []string
			var edits []project.Edit
			for _, path := range ordered {
				part := strongest[path]
				if other.ID != "" && other.Edits[0].Path == path {
					part = other
				}
				ids = append(ids, part.ID)
				edits = append(edits, part.Edits...)
			}
			next, _, err := j.Snapshot.Apply(edits)
			if err != nil || existing[next.Hash()] {
				return core.Action{}
			}
			return core.Action{Kind: "integrate", Parts: ids, Text: "Check these independent changes together against the original baseline."}
		}
		if a := assemble(core.Artifact{}); a.Kind != "" {
			return a
		}
		for _, part := range parts {
			path, v := part.Edits[0].Path, verdicts[part.ID]
			if strongest[path].ID == "" || authors[part.Author] || authors[v.Author] || v.Scores.Baseline != scale.Baseline || v.Scores.Total != scale.Total {
				continue
			}
			if a := assemble(part); a.Kind != "" {
				return a
			}
		}
	}
	var missing []string
	for _, path := range paths {
		if strongest[path].ID == "" {
			missing = append(missing, path)
		}
	}
	if len(missing) == 0 {
		missing = []string{chosen[len(chosen)-1]}
	}
	// Larger allowlists remain available to the planner. Avoid emitting
	// unbounded prompts or delegating every file in a large repository.
	if len(missing) > 4 {
		return core.Action{}
	}
	a := core.Action{Kind: "fork", Targets: map[string]string{}}
	for i, path := range missing {
		name := fmt.Sprintf("Builder %d", i+1)
		a.Targets[name] = path
		a.Team = append(a.Team, core.Assignment{Name: name, Role: "builder", Goal: "Read the assigned file. Correct one condition or return value to meet the brief and preserve existing safeguards. Avoid previously checked edits."})
	}
	return a
}

func (f *frame) fileTeamStep(j core.Job, g core.Grant, inspectFirst bool) {
	if j.Task.Role == "builder" && g.Edit && !inspectFirst {
		f.system += "\nOnly your assigned file is editable. Correct ONE statement. When the appropriate statements entry offers an untestedAlternative, use {\"kind\":\"try\",\"option\":NUMBER,\"text\":\"why this change\"}. Never put multiple lines into a replacement. A separate verifier tests each change."
	}
	if !g.Plan || !slices.Contains(g.Delegate, "builder") || len(passingIDs(j)) > 0 {
		return
	}
	f.system += "\nEvery fork with builders requires targets, a map from each builder's exact name to one distinct editable path. Other roles have no target. The verifier runs automatically."
	next := fileTeamChoice(j)
	switch next.Kind {
	case "fork":
		next.Text = "Assign one builder per file and test each proposal before considering a combination."
		if j.Task.Role == "lead" && j.Mission.AssumptionID == "" {
			next.Assumption = &core.Assumption{Premise: "Separate edits can address different failure cases in the brief.", Alternative: "One file may account for all failures.", Check: "Compare the independent scores with the baseline before combining changes."}
		}
		f.data["assignmentAction"] = next
		f.data["acceptPlan"] = core.Action{Kind: "assign_files"}
		f.system += "\n" + `Review assignmentAction, a plan to assign the listed files to independent builders together. To accept this exact plan, copy the acceptPlan object by itself. That response has ONE key. No artifact, text, or other fields. For a different plan use fork with explicit targets. There is no patch to select yet. A valid acceptance is exactly the following JSON object:
{"kind":"assign_files"}`
	case "integrate":
		f.data["integrationChoices"] = []core.Action{next}
		f.data["testCombination"] = core.Action{Kind: "test_combination"}
		f.system += "\n" + `Review the one combination in integrationChoices. To run a new independent test on those exact patch IDs copy testCombination by itself now. Use ONE key, with no text or other fields. Do not deliver without a fresh pass. A valid selection is exactly the following JSON object:
{"kind":"test_combination"}`
	default:
		f.system += "\nUse kind=integrate with parts (2-12 previously checked patch IDs on disjoint files) and text to propose a combination. It must pass an independent check."
	}
}

// Only a response accepting exactly the advertised plan can take the
// shorthand. Never repair missing permissions on a model-generated fork.
func resolveAssignment(o core.Outcome, offered core.Action) core.Outcome {
	if o.Failure != "" || o.Uncertain {
		return o
	}
	matched := o.Action.Kind == "assign_files" && offered.Kind == "fork" && len(offered.Targets) > 0 ||
		o.Action.Kind == "test_combination" && offered.Kind == "integrate" && len(offered.Parts) >= 2
	if matched && reflect.DeepEqual(o.Action, core.Action{Kind: o.Action.Kind}) {
		o.Action = offered
	}
	return o
}
