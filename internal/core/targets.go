package core

import (
	"slices"

	"github.com/eoisa/isa-harness/internal/project"
)

func (m Mission) splitChecks() bool {
	return m.Mode == Local && m.LocalModel == DeviceModel && !m.Publish && m.Deliverable == "change" && m.Checks != nil && len(m.Helpers) > 0 && len(m.Helpers) <= 3
}

// PairStatements is a property of the approved suite. Only a local planner
// with two independently checked components can use this narrower form of
// integration. It confers no additional read, edit or publication grant.
func (m Mission) PairStatements() bool {
	return m.Mode == Local && m.LocalModel == DeviceModel && !m.Publish && m.Deliverable == "change" &&
		m.Checks != nil && m.Checks.PairStatements && len(m.Helpers) == 0 && len(m.Editable) == 1 && m.Editable[0] == m.Checks.Path
}

// PairProfile describes only the edit shape for integration. A detached
// checker keeps the private tests, count, digest and function on its mount.
// Callers still need independently issued component and verdict records.
func (m Mission) PairProfile() (project.CheckInfo, bool) {
	if m.PairStatements() {
		return *m.Checks, true
	}
	if !m.DetachedPair || m.Mode != Connected || m.Binding == "" || m.LocalModel != "" ||
		m.SourceReview == "" || m.Deliverable != "change" || m.Corpus != nil ||
		m.Checks != nil || len(m.Helpers) != 0 || len(m.Editable) != 1 || !project.Modifiable(m.Editable[0]) {
		return project.CheckInfo{}, false
	}
	return project.CheckInfo{Path: m.Editable[0], PairStatements: true}, true
}

// BuilderCheck narrows a multi-file job to one explicitly assigned function.
// Single-file jobs keep their original, implicit target.
func (m Mission) BuilderCheck(x Task) (project.CheckInfo, bool) {
	if m.Checks == nil || !x.Grant.Edit || x.Role != "builder" {
		return project.CheckInfo{}, false
	}
	if len(m.Helpers) == 0 {
		return *m.Checks, x.Grant.Target == ""
	}
	if !m.splitChecks() || !slices.Contains(m.Editable, x.Grant.Target) {
		return project.CheckInfo{}, false
	}
	return m.Checks.Target(x.Grant.Target, m.Helpers)
}

// FileTeam applies only to operator-pinned changes with an explicit
// publication allowlist. The worker's private checker stays detached.
func (m Mission) FileTeam() bool {
	return m.AssignFiles && m.Mode == Connected && m.Publish && m.SourceReview != "" && m.Binding != "" &&
		m.Deliverable == "change" && len(m.Editable) > 1 && !m.DetachedPair && m.LocalModel == "" && m.Checks == nil && len(m.Helpers) == 0
}

func (m Mission) validTarget(x Task) bool {
	if m.AssignFiles {
		if !m.FileTeam() {
			return false
		}
		if x.Role != "builder" {
			return x.Grant.Target == ""
		}
		return x.Grant.Read && x.Grant.Edit && !x.Grant.Plan && !x.Grant.Verify && len(x.Grant.Delegate) == 0 &&
			project.Modifiable(x.Grant.Target) && slices.Contains(m.Editable, x.Grant.Target)
	}
	if x.Role != "builder" || len(m.Helpers) == 0 {
		return x.Grant.Target == ""
	}
	_, ok := m.BuilderCheck(x)
	return ok
}

// Every builder in a multi-file fork must receive one distinct approved
// path. Planner, reviewer and verifier grants cannot inherit that path.
func restrictEdits(m Mission, tasks []Task, targets map[string]string) error {
	if !m.splitChecks() && !m.FileTeam() {
		if m.AssignFiles {
			return ErrDenied
		}
		if len(targets) != 0 || len(m.Helpers) > 0 {
			return ErrDenied
		}
		return nil
	}
	assigned := map[string]bool{}
	for i := range tasks {
		x := &tasks[i]
		if x.Role != "builder" {
			continue
		}
		path := targets[x.Name]
		if path == "" || assigned[path] {
			return invalid("give each builder one distinct declared file")
		}
		x.Grant.Target = path
		if !m.validTarget(*x) {
			return ErrDenied
		}
		assigned[path] = true
	}
	if len(assigned) != len(targets) {
		return ErrDenied
	}
	return nil
}

// The verifier and the planner need the full tree. A scoped builder needs
// one original file, its prior direct changes and their verdicts. Goals,
// baseline measurements and approved team discussion are shared context.
// Clone before filtering, since one claim can issue several sibling jobs.
func projectAssignedFile(j *Job) error {
	m, x := j.Mission, j.Task
	if !m.FileTeam() || x.Role != "builder" || !m.validTarget(x) {
		return ErrDenied
	}
	path := x.Grant.Target
	body, ok := j.Snapshot.Files[path]
	if !ok || body == "" {
		return ErrDenied
	}
	j.Snapshot.Files = map[string]string{path: body}
	keep := map[string]bool{}
	for _, a := range j.Artifacts {
		if a.Kind == "patch" && a.ID != "" && a.Mission == m.ID && a.Revision == m.Revision && len(a.Parts) == 0 &&
			len(a.Edits) == 1 && a.Edits[0].Path == path && len(a.Paths) == 1 && a.Paths[0] == path {
			keep[a.ID] = true
		}
	}
	j.Artifacts = slices.DeleteFunc(slices.Clone(j.Artifacts), func(a Artifact) bool {
		if a.Mission != m.ID || a.Revision != m.Revision {
			return true
		}
		switch a.Kind {
		case "patch":
			return !keep[a.ID]
		case "verdict":
			return !keep[a.Verifies]
		}
		return len(a.Paths) > 0 && (len(a.Paths) != 1 || a.Paths[0] != path)
	})
	return nil
}
