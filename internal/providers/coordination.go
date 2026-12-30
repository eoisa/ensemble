package providers

import (
	"fmt"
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
	if m.Mode != core.Local || m.Publish || m.LocalModel != core.DeviceModel || m.Checks == nil || len(m.Helpers) == 0 || len(m.Helpers) > 3 ||
		m.Deliverable != "change" || x.Role != "lead" || !x.Grant.Plan || !slices.Contains(x.Grant.Delegate, "builder") ||
		len(j.Children) == 0 || x.Depth >= 4 || len(j.Children) > 20 {
		return nil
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
		next, _, err := j.Snapshot.Apply(edits)
		if err == nil && !existing[next.Hash()] {
			options = append(options, handoff{Option: 1, Work: "Test these existing changes together", Files: files, Patches: parts, action: core.Action{Kind: "integrate", Parts: parts}})
			if len(missing) == 0 {
				return options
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
			h.action.Team = append(h.action.Team, core.Assignment{Name: name, Role: "builder", Goal: fmt.Sprintf("Repair %s in %s according to the product brief. Edit only this function's file. Keep all other behavior.", f.Function, f.Path)})
			h.action.Targets[name] = f.Path
		}
		options = append(options, h)
	}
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

func handoffAction(j core.Job, option int, text string) (core.Action, bool) {
	list := handoffs(j)
	if option < 1 || option > len(list) || strings.TrimSpace(text) == "" {
		return core.Action{}, false
	}
	a := list[option-1].action
	a.Text = text
	return a, true
}
