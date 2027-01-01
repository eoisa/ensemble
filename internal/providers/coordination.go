package providers

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

// Keep the original job for dispatch authorization. The builder receives
// its exact target and the prior attempts at that target. Unrelated repairs
// must not affect repair options or substitute for reading this file.
func builderView(j core.Job) (core.Job, bool) {
	if j.Task.Role != "builder" || len(j.Mission.Helpers) == 0 {
		return j, j.Task.Grant.Target == ""
	}
	target, ok := j.Mission.BuilderCheck(j.Task)
	if !ok {
		return core.Job{}, false
	}
	j.Mission.Checks = &target
	relevant := map[string]bool{}
	for _, a := range j.Artifacts {
		if a.Kind == "patch" && len(a.Edits) == 1 && a.Edits[0].Path == target.Path {
			relevant[a.ID] = true
		}
	}
	j.Artifacts = slices.DeleteFunc(slices.Clone(j.Artifacts), func(a core.Artifact) bool {
		return !relevant[a.ID] && !relevant[a.Verifies]
	})
	return j, true
}

// A direct use is a routing hint only. The operator-approved checker
// remains the sole judge of the resulting code.
var directCall = regexp.MustCompile(`^(?:if[ \t]*\([ \t]*!?|return[ \t]+)(` + ident + `)[ \t]*\(`)

// RemovedDirectCall identifies a review cue in one approved statement.
// This recognizes only a direct simple call in an if guard or return.
// A remaining occurrence anywhere, even in a comment, suppresses the cue.
// No check or permission depends on this textual heuristic.
func RemovedDirectCall(source project.Snapshot, path string, helpers []project.FunctionTarget, edit project.Edit) string {
	if path == "" || path != edit.Path || len(helpers) == 0 {
		return ""
	}
	call := directCall.FindStringSubmatch(strings.TrimSpace(edit.Before))
	if len(call) != 2 || !slices.ContainsFunc(helpers, func(h project.FunctionTarget) bool {
		return h.Function == call[1] && h.Path != edit.Path
	}) {
		return ""
	}
	code := source.Files[edit.Path]
	if strings.Count(code, edit.Before) != 1 || strings.Contains(strings.Replace(code, edit.Before, edit.After, 1), call[1]) {
		return ""
	}
	return call[1]
}

func removedHelper(j core.Job, edit project.Edit) bool {
	m := j.Mission
	return m.Checks != nil && RemovedDirectCall(j.Snapshot, m.Checks.Path, m.Helpers, edit) != ""
}

type handoff struct {
	Option  int      `json:"option"`
	Work    string   `json:"work"`
	Files   []string `json:"files"`
	Patches []string `json:"patches,omitempty"`
	action  core.Action
}

// Resolve short choices only against the exact issued job. All resulting
// targets, grants, patch IDs and original checks are validated again by core.
func handoffs(j core.Job) []handoff {
	m, x := j.Mission, j.Task
	if m.Mode != core.Local || m.Publish || m.LocalModel != core.DeviceModel || m.Checks == nil || len(m.Helpers) == 0 && !m.PairStatements() || len(m.Helpers) > 3 ||
		m.Deliverable != "change" || x.Role != "lead" || !x.Grant.Plan || !slices.Contains(x.Grant.Delegate, "builder") ||
		len(j.Children) == 0 || x.Depth >= 4 || len(j.Children) > 20 {
		return nil
	}
	if m.PairStatements() {
		return pairHandoffs(j)
	}
	functions := slices.Clone(m.Helpers)
	functions = append(functions, project.FunctionTarget{Path: m.Checks.Path, Function: m.Checks.Function})
	checked := map[string]core.Artifact{}
	existing := map[string]bool{}
	for _, a := range j.Artifacts {
		if a.Kind == "verdict" {
			if a.Passed {
				return nil
			}
			checked[a.Verifies] = a
		}
		if a.Kind == "patch" {
			existing[a.Hash] = true
		}
	}
	best := map[string]core.Artifact{}
	gain := map[string]int{}
	for _, a := range j.Artifacts {
		v, ok := checked[a.ID]
		if a.Kind == "patch" && ok && v.Hash == a.Hash && len(a.Edits) == 1 && len(a.Parts) == 0 {
			name := a.Edits[0].Path
			delta := -1 - m.Checks.Count
			if score := v.Scores; score != nil && score.Total == m.Checks.Count && score.Valid(false) {
				delta = score.Candidate - score.Baseline
			}
			if best[name].ID == "" || delta >= gain[name] {
				best[name] = a
				gain[name] = delta
			}
		}
	}
	var options []handoff
	var files, parts []string
	var edits []project.Edit
	var missing []project.FunctionTarget
	for _, f := range functions {
		if !slices.Contains(m.Editable, f.Path) {
			return nil
		}
		a, ok := best[f.Path]
		// Hold on to the stronger component while asking its sibling to
		// correct an observed regression. A missing grade needs a new attempt.
		if !ok || gain[f.Path] < 0 {
			missing = append(missing, f)
			continue
		}
		files = append(files, f.Path)
		parts = append(parts, a.ID)
		edits = append(edits, a.Edits[0])
	}
	if len(parts) > 1 {
		if len(functions) == 4 && len(parts) >= 3 {
			if focused, ok := smallerAssembly(j, files, parts, edits, gain, existing); ok {
				return []handoff{focused}
			}
		}
		next, _, err := j.Snapshot.Apply(edits)
		if err == nil && !existing[next.Hash()] {
			options = append(options, handoff{Option: 1, Work: "Test these existing changes together", Files: files, Patches: parts, action: core.Action{Kind: "integrate", Parts: parts}})
			if len(missing) == 0 {
				return options
			}
		}
		if len(missing) == 0 {
			// Changing a helper cannot fix a caller that stopped using
			// it. Prefer a new caller proposal over another retry of the
			// lowest-scoring component after a failed joint verdict.
			caller := best[m.Checks.Path]
			if err == nil && len(caller.Edits) == 1 && removedHelper(j, caller.Edits[0]) {
				for _, a := range j.Artifacts {
					v, ok := checked[a.ID]
					if a.Kind == "patch" && a.Hash == next.Hash() && ok && v.Hash == a.Hash && !v.Passed && v.Scores != nil && v.Scores.Valid(false) && v.Scores.Total == m.Checks.Count {
						missing = append(missing, functions[len(functions)-1])
						break
					}
				}
			}
		}
		if len(missing) == 0 {
			// After an unsuccessful joint check, direct the next attempt to
			// the least effective component. Retain all ties as choices.
			least := m.Checks.Count + 1
			for _, f := range functions {
				least = min(least, gain[f.Path])
			}
			for _, f := range functions {
				if gain[f.Path] == least {
					missing = append(missing, f)
				}
			}
		}
	}
	// A builder who returned only a finding after two failures has used
	// the available attempts for this file. Preserve its earlier changes for integration but do
	// not cycle new builders through the same options on this revision.
	if exits := exhaustedTargets(j); len(exits) > 0 {
		discard := func(f project.FunctionTarget) bool { return exits[f.Path] }
		missing = slices.DeleteFunc(missing, discard)
		functions = slices.DeleteFunc(functions, discard)
	}
	// The lead can ask for separate file owners or focus on a single target.
	// When the combined proposal fails it can replace just one component.
	assign := func(targets []project.FunctionTarget) {
		h := handoff{Option: len(options) + 1, Work: "Assign one builder per file", action: core.Action{Kind: "fork", Targets: map[string]string{}}}
		if len(targets) == 1 && best[targets[0].Path].ID != "" && gain[targets[0].Path] == 0 {
			h.Work = "Replace the proposal that did not improve the score. Retain the other improvements."
		}
		if len(targets) == 1 && gain[targets[0].Path] < 0 {
			h.Work = "Replace the regressing proposal. Retain the other improvements."
		}
		for _, f := range targets {
			name := "Repair " + f.Function
			h.Files = append(h.Files, f.Path)
			goal := fmt.Sprintf("Repair %s in %s according to the product brief. Edit only this function's file. Keep all other behavior.", f.Function, f.Path)
			if len(m.Helpers) == 3 {
				goal = fmt.Sprintf("Compare %s in %s with the product brief. If it already matches, report the evidence. Otherwise repair only this function. Preserve all other behavior.", f.Function, f.Path)
			}
			h.action.Team = append(h.action.Team, core.Assignment{Name: name, Role: "builder", Goal: goal})
			h.action.Targets[name] = f.Path
		}
		options = append(options, h)
	}
	missing = preferUnreviewed(j, missing)
	if len(missing) > 1 {
		assign(missing)
	}
	if len(missing) > 0 {
		functions = missing
	}
	for _, f := range functions {
		assign([]project.FunctionTarget{f})
	}
	return options
}

// A change with no individual gain may still matter in combination.
// When two or more files improve the score, try those first, then add
// one neutral edit at a time. The ordinary full assembly remains the
// fallback. The parent chooses a new test and cannot deliver on a hint.
func smallerAssembly(j core.Job, files, parts []string, edits []project.Edit, gain map[string]int, existing map[string]bool) (handoff, bool) {
	if len(files) < 3 || len(files) > 4 || len(parts) != len(files) || len(edits) != len(files) {
		return handoff{}, false
	}
	var neutral []int
	for i, path := range files {
		score, ok := gain[path]
		if !ok || score < 0 || edits[i].Path != path {
			return handoff{}, false
		}
		if score == 0 {
			neutral = append(neutral, i)
		}
	}
	if len(neutral) == 0 || len(files)-len(neutral) < 2 {
		return handoff{}, false
	}
	test := func(extra int) (handoff, bool) {
		h := handoff{Option: 1, Work: "Test the smaller combination first. A change with no gain alone may still be necessary."}
		var proposed []project.Edit
		for i, path := range files {
			if gain[path] == 0 && i != extra {
				continue
			}
			h.Files = append(h.Files, path)
			h.Patches = append(h.Patches, parts[i])
			proposed = append(proposed, edits[i])
		}
		next, _, err := j.Snapshot.Apply(proposed)
		if err != nil || existing[next.Hash()] {
			return handoff{}, false
		}
		h.action = core.Action{Kind: "integrate", Parts: h.Patches}
		return h, true
	}
	if h, ok := test(-1); ok {
		return h, true
	}
	if len(neutral) == 2 {
		for _, i := range neutral {
			if h, ok := test(i); ok {
				return h, true
			}
		}
	}
	return handoff{}, false
}

func handoffAction(j core.Job, option int, text string) (core.Action, bool) {
	list := handoffs(j)
	if option < 1 || option > len(list) || strings.TrimSpace(text) == "" {
		return core.Action{}, false
	}
	a := list[option-1].action
	a.Text = text
	return a, true
}

// pairHandoffs ranks only proposals for which the planner received both a
// component and its matching independent grade. Scores guide ordering, never
// acceptance. The runtime validates these references again and requires a
// completely new grade for the joint change.
func pairHandoffs(j core.Job) []handoff {
	c, enabled := j.Mission.PairProfile()
	if !enabled {
		return nil
	}
	graded := map[string]core.Artifact{}
	existing := map[string]bool{}
	for _, a := range j.Artifacts {
		switch a.Kind {
		case "verdict":
			if a.Passed {
				return nil
			}
			if a.Scores != nil && (c.Count == 0 || a.Scores.Total == c.Count) && a.Scores.Total >= 2 && a.Scores.Total <= 96 && a.Scores.Baseline < a.Scores.Total && a.Scores.Valid(false) {
				graded[a.Verifies] = a
			}
		case "patch":
			existing[a.Hash] = true
		}
	}
	var parts []core.Artifact
	for _, a := range j.Artifacts {
		v, ok := graded[a.ID]
		if a.Kind == "patch" && ok && v.Hash == a.Hash && v.Base == a.Base && len(a.Parts) == 0 && len(a.Edits) == 1 && a.Edits[0].Path == c.Path {
			parts = append(parts, a)
		}
	}
	slices.SortStableFunc(parts, func(a, b core.Artifact) int {
		return graded[b.ID].Scores.Candidate - graded[a.ID].Scores.Candidate
	})
	var options []handoff
	for i, a := range parts {
		for _, b := range parts[i+1:] {
			x, y := graded[a.ID].Scores, graded[b.ID].Scores
			if x.Baseline != y.Baseline || x.Total != y.Total {
				continue
			}
			edit, ok := c.Pair(j.Snapshot, a.Edits[0], b.Edits[0])
			if !ok {
				continue
			}
			next, _, err := j.Snapshot.Apply([]project.Edit{edit})
			if err != nil || existing[next.Hash()] {
				continue
			}
			existing[next.Hash()] = true
			ids := []string{a.ID, b.ID}
			work := fmt.Sprintf("Test both edits together. Separate grades were %d/%d and %d/%d.", x.Candidate, x.Total, y.Candidate, y.Total)
			options = append(options, handoff{Option: len(options) + 1, Work: work, Files: []string{c.Path}, Patches: ids, action: core.Action{Kind: "integrate", Parts: ids}})
			if len(options) == 3 {
				return options
			}
		}
	}
	if len(options) > 0 {
		return options
	}
	goal := "Inspect " + c.Path + " and correct one faulty statement according to the product brief. Keep all other behavior."
	work := "Ask a builder to repair one statement."
	if len(parts) > 0 {
		goal = "Repair a different condition in " + c.Path + " against the original source. Leave earlier improvements for the planner to combine. Submit only one new replacement."
		work = "Retain partial improvements and ask another builder to repair a different condition."
	}
	a := core.Assignment{Name: fmt.Sprintf("Review condition %d", len(j.Children)+1), Role: "builder", Goal: goal}
	return []handoff{{Option: 1, Work: work, Files: []string{c.Path}, action: core.Action{Kind: "fork", Team: []core.Assignment{a}}}}
}

// A scoped builder can return evidence after running out of distinct
// proposals. It cannot satisfy a prerequisite, speak for another file,
// or turn a report into a patch or a passing verdict.
func returnToLead(j core.Job) bool {
	x, m := j.Task, j.Mission
	if !x.RepeatedProposal() || x.Parent == "" || len(x.Enables) > 0 || x.FirstObservation(m) || m.RequireCheck ||
		len(m.Helpers) == 0 || m.Checks == nil || x.Grant.Target != m.Checks.Path {
		return false
	}
	lines, _ := checkedLines(j)
	return len(lines) > 0
}

// A file owner can return a finding after reading the assigned file.
// The independent suite still decides whether the whole change works.
// j has already gone through builderView, including BuilderCheck.
func fileReview(j core.Job) bool {
	m, x := j.Mission, j.Task
	return m.Mode == core.Local && m.LocalModel == core.DeviceModel && !m.Publish &&
		m.Deliverable == "change" && !m.RequireCheck && len(m.Helpers) == 3 && m.Checks != nil &&
		x.Role == "builder" && x.Parent != "" && x.Grant.Read && x.Grant.Edit &&
		x.Grant.Target == m.Checks.Path && len(x.Enables) == 0 && !x.FirstObservation(m) &&
		hasRead(x, x.Grant.Target)
}

// Prefer unreviewed files when a choice remains. Match service records,
// never a claim from a message. A finding cannot permanently exempt a file.
func preferUnreviewed(j core.Job, targets []project.FunctionTarget) []project.FunctionTarget {
	m := j.Mission
	if len(m.Helpers) != 3 || len(targets) < 2 || j.Task.ID == "" || m.ID == "" {
		return targets
	}
	owners := map[string]string{}
	for _, c := range j.Children {
		if c.ID != "" && c.State == "accepted" && c.Role == "builder" && c.Grant.Target != "" &&
			c.Parent == j.Task.ID && c.Mission == m.ID && c.Revision == m.Revision && len(c.Enables) == 0 {
			owners[c.ID] = c.Grant.Target
		}
	}
	reviewed := map[string]bool{}
	for _, a := range j.Artifacts {
		if a.Kind == "finding" && a.Mission == m.ID && a.Revision == m.Revision && owners[a.Task] != "" {
			reviewed[owners[a.Task]] = true
		}
	}
	var next []project.FunctionTarget
	for _, f := range targets {
		if !reviewed[f.Path] {
			next = append(next, f)
		}
	}
	if len(next) == 0 {
		return targets
	}
	return next
}

// A file owner can end the assignment with a finding on its last
// allowed turn. Avoid starting over with another agent on the same
// revision. Require both the finished child and its service record.
// The finding text, other teams and all prior revisions have no vote.
func finalFileReports(j core.Job) map[string]bool {
	m := j.Mission
	if m.ID == "" || m.Revision < 1 || j.Task.ID == "" || j.Task.Role != "lead" || !j.Task.Grant.Plan ||
		m.Mode != core.Local || m.LocalModel != core.DeviceModel || m.Publish || m.RequireCheck ||
		m.Deliverable != "change" || len(m.Helpers) != 3 || m.Checks == nil || j.Checks != nil {
		return nil
	}
	reports := map[string]bool{}
	for _, a := range j.Artifacts {
		if a.Kind == "finding" && a.ID != "" && a.Task != "" && a.Mission == m.ID && a.Revision == m.Revision {
			reports[a.Task] = true
		}
	}
	return reports
}

func exhaustedTargets(j core.Job) map[string]bool {
	var exits map[string]bool
	reports := finalFileReports(j)
	for _, c := range j.Children {
		returned := reports[c.ID] && c.Failures == 2 && c.Grant.Edit && c.Grant.Read && len(c.Enables) == 0
		if (c.DuplicateExit || returned) && c.State == "accepted" && c.Role == "builder" && c.Grant.Target != "" && c.Parent == j.Task.ID &&
			c.Mission == j.Mission.ID && c.Revision == j.Mission.Revision {
			if exits == nil {
				exits = map[string]bool{}
			}
			exits[c.Grant.Target] = true
		}
	}
	return exits
}
