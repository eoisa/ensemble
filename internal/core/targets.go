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

func (m Mission) validTarget(x Task) bool {
	if x.Role != "builder" || len(m.Helpers) == 0 {
		return x.Grant.Target == ""
	}
	_, ok := m.BuilderCheck(x)
	return ok
}

// Every builder in a multi-file fork must receive one distinct approved
// path. Planner, reviewer and verifier grants cannot inherit that path.
func restrictEdits(m Mission, tasks []Task, targets map[string]string) error {
	if !m.splitChecks() {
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
