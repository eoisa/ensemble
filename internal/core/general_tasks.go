package core

import (
	"errors"
	"slices"
	"strconv"
	"strings"
)

// ErrTaskDispatched is permanent. A competing claim on another action
// workflow already consumed the parent's permission for this write.
var ErrTaskDispatched = errors.New("task action already dispatched")

// TaskStage links private application workflows without exposing prompts,
// source contents, addresses, model identifiers or a repository location.
// The subject is the vault reference for the delivered parent result.
type TaskStage struct {
	Phase   string `json:"phase"`
	Parent  string `json:"parent,omitempty"`
	Subject string `json:"subject,omitempty"`
}

func taskRef(s string) bool { return len(s) >= 24 && ValidID(s) }

func (t *Tx) validateTask(app string, p WorkflowPlan) error {
	s := p.Task
	if !taskRef(p.Goal) || p.Kind != "task."+s.Phase || p.Forum {
		return ErrInvalid
	}
	for _, step := range p.Steps {
		if step.Input != p.Goal || step.ReadForum || step.Write != (s.Phase == "action") {
			return ErrInvalid
		}
	}
	first := p.Steps[0]
	if s.Phase == "plan" {
		if s.Parent != "" || s.Subject != "" || p.Deliverable != "strategy" || p.Result != "plan" || p.Reviewer != "" || len(p.Steps) != 1 ||
			first.Role != "Coordinator" || first.Tool != "task.plan" || first.Permission != "task.reason" || p.Budget != first.Maximum {
			return ErrInvalid
		}
		return nil
	}
	if !ValidID(s.Parent) || !taskRef(s.Subject) {
		return ErrInvalid
	}
	parent, err := t.Workflow(app, s.Parent)
	if err != nil {
		return err
	}
	if parent.Plan.Task == nil || parent.State != "delivered" || parent.Plan.Goal != p.Goal ||
		!slices.ContainsFunc(parent.Tasks, func(task WorkflowTask) bool {
			return task.ID == parent.Plan.Result && task.State == "done" && task.Output == s.Subject
		}) {
		return ErrDenied
	}
	switch s.Phase {
	case "run":
		if parent.Plan.Task.Phase != "plan" {
			return ErrDenied
		}
		return validateTaskRun(p, parent.Plan.Budget)
	case "action":
		if parent.Plan.Task.Phase != "run" || p.Budget != 0 || len(p.Steps) != 1 || p.Result != "effect" || p.Reviewer != "" ||
			first.Role != "Operator" || first.Tool != "task."+p.Deliverable || first.Permission != first.Tool {
			return ErrInvalid
		}
		if !taskAction(parent.Plan.Deliverable, p.Deliverable) {
			return ErrDenied
		}
		if parent.Effects[p.Deliverable] != "" {
			return ErrTaskDispatched
		}
		return nil
	}
	return ErrInvalid
}

func taskAction(output, action string) bool {
	switch action {
	case "email.send":
		return output == "email"
	case "code.branch", "code.test", "code.pull":
		return output == "change"
	case "file.export":
		return true
	}
	return strings.HasPrefix(action, "custom.") && len(action) > len("custom.")
}

// Every source precedes the analysts. The author sees their findings, while
// the reviewer independently receives the original sources and final draft.
func validateTaskRun(p WorkflowPlan, price int64) error {
	if !slices.Contains([]string{"answer", "email", "change"}, p.Deliverable) || len(p.Steps) < 2 ||
		p.Result != "draft" || p.Reviewer != "review" {
		return ErrInvalid
	}
	sources := []string{}
	all := []string{}
	workers := 0
	for i, step := range p.Steps {
		if i == len(p.Steps)-2 {
			author := "Lead"
			if p.Deliverable == "change" {
				author = "Builder"
				if !slices.Contains(sources, "read.repository") {
					return ErrDenied
				}
			}
			if step.ID != "draft" || step.Role != author || step.Tool != "task.draft" || !slices.Equal(step.Depends, all) {
				return ErrInvalid
			}
		} else if i == len(p.Steps)-1 {
			if step.ID != "review" || step.Role != "Independent-reviewer" || step.Tool != "task.review" || !slices.Equal(step.Depends, append(sources, "draft")) {
				return ErrInvalid
			}
		} else if name, ok := strings.CutPrefix(step.ID, "read."); ok {
			if !ValidID(name) || workers != 0 || len(sources) >= 8 || step.Role != "Reader" || step.Tool != "task."+step.ID || step.Permission != step.Tool ||
				len(step.Depends) != 0 || step.Maximum != 0 {
				return ErrInvalid
			}
			sources = append(sources, step.ID)
			all = append(all, step.ID)
			continue
		} else {
			if workers >= 4 || step.ID != "work."+strconv.Itoa(workers) || !slices.Contains([]string{"Researcher", "Analyst", "Critical-reader"}, step.Role) ||
				step.Tool != "task.analyze" || !slices.Equal(step.Depends, sources) {
				return ErrInvalid
			}
			workers++
		}
		if step.Permission != "task.reason" || step.Maximum != price {
			return ErrInvalid
		}
		all = append(all, step.ID)
	}
	// Plan.validate already checked the sum without overflow.
	if p.Budget != price*int64(workers+2) {
		return ErrInvalid
	}
	return nil
}

// Bind irreversible writes before dispatch, in the same transaction that
// issues the lease. A lost reply or a second window cannot repeat the write.
func (t *Tx) recordTaskEffect(w *Workflow) error {
	action := w.Plan.Deliverable
	if action == "code.test" || action == "file.export" {
		return nil
	}
	parent, err := t.Workflow(w.Application, w.Plan.Task.Parent)
	if err != nil {
		return err
	}
	if parent.Effects[action] != "" {
		return ErrTaskDispatched
	}
	if len(parent.Events) >= 512 {
		return ErrLimit
	}
	if parent.Effects == nil {
		parent.Effects = map[string]string{}
	}
	parent.Effects[action] = w.ID
	_, err = t.saveWorkflow(&parent, "dispatch", action)
	return err
}
