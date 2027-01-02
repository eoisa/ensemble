package core

import (
	"errors"
	"slices"
	"time"
)

// Temporary contention can be retried without repeating tool execution.
var ErrWorkflowBusy = errors.New("no available workflow slot")

// A workflow is an application-defined mission. The server owns dependencies,
// admission, step approvals, leases and the audit log. Data fields can be
// opaque application references, so no meeting text has to leave a device.
type WorkflowPlan struct {
	Task        *TaskStage     `json:"task,omitempty"`
	Kind        string         `json:"kind"`
	Goal        string         `json:"goal"`
	Deliverable string         `json:"deliverable"`
	Result      string         `json:"result"`
	Reviewer    string         `json:"reviewer,omitempty"`
	Forum       bool           `json:"forum,omitempty"`
	Budget      int64          `json:"budget"`
	Steps       []WorkflowStep `json:"steps"`
}

type WorkflowStep struct {
	ID         string   `json:"id"`
	Role       string   `json:"role"`
	Tool       string   `json:"tool"`
	Permission string   `json:"permission"`
	Input      string   `json:"input"`
	Depends    []string `json:"depends,omitempty"`
	Write      bool     `json:"write,omitempty"`
	ReadForum  bool     `json:"readForum,omitempty"`
	Maximum    int64    `json:"maximum"`
	Timeout    int      `json:"timeout"`
}

type WorkflowTask struct {
	ID        string     `json:"id"`
	State     string     `json:"state"`
	LeaseHash string     `json:"leaseHash,omitempty"`
	Deadline  *time.Time `json:"deadline,omitempty"`
	Output    string     `json:"output,omitempty"`
	Charged   int64      `json:"charged"`
	Approved  bool       `json:"approved,omitempty"`
}
type WorkflowPost struct {
	Author string    `json:"author"`
	Text   string    `json:"text"`
	At     time.Time `json:"at"`
}
type WorkflowEvent struct {
	When       time.Time `json:"when"`
	Kind       string    `json:"kind"`
	Step       string    `json:"step,omitempty"`
	Generation int       `json:"generation"`
	Spent      int64     `json:"spent"`
}
type Workflow struct {
	Effects     map[string]string `json:"effects,omitempty"`
	ID          string            `json:"id"`
	Application string            `json:"application"`
	Owner       string            `json:"owner"`
	Plan        WorkflowPlan      `json:"plan"`
	Generation  int               `json:"generation"`
	State       string            `json:"state"`
	Spent       int64             `json:"spent"`
	Created     time.Time         `json:"created"`
	Updated     time.Time         `json:"updated"`
	Tasks       []WorkflowTask    `json:"tasks"`
	Posts       []WorkflowPost    `json:"posts,omitempty"`
	Events      []WorkflowEvent   `json:"events"`
}
type WorkflowSummary struct {
	TaskID  string    `json:"taskId,omitempty"`
	ID      string    `json:"id"`
	Kind    string    `json:"kind"`
	State   string    `json:"state"`
	Spent   int64     `json:"spent"`
	Updated time.Time `json:"updated"`
}
type WorkflowCommand struct {
	Action     string `json:"action"`
	Generation int    `json:"generation"`
	Step       string `json:"step,omitempty"`
	Lease      string `json:"lease,omitempty"`
	Text       string `json:"text,omitempty"`
	Charge     int64  `json:"charge,omitempty"`
	Accepted   bool   `json:"accepted,omitempty"`
}

func (p WorkflowPlan) validate() error {
	if !ValidID(p.Kind) || !ValidID(p.Deliverable) || !validText(p.Goal, 16384) || len(p.Steps) < 1 || len(p.Steps) > 64 || p.Budget < 0 || p.Budget > 9007199254740991 {
		return ErrInvalid
	}
	// Only backward edges are valid. A reviewer must inspect the selected
	// result, and no effect may precede that review in a reviewed plan.
	seen := map[string]bool{}
	remaining := p.Budget
	for _, s := range p.Steps {
		if !ValidID(s.ID) || s.ID == "owner" || s.ReadForum && !p.Forum || seen[s.ID] || !ValidID(s.Role) || !ValidID(s.Tool) || !ValidID(s.Permission) || s.Timeout < 1 || s.Timeout > 900 ||
			s.Maximum < 0 || !validText(s.Input, 32768) || len(s.Depends) > 64 {
			return ErrInvalid
		}
		if s.Maximum > remaining {
			return ErrLimit
		}
		remaining -= s.Maximum
		for index, edge := range s.Depends {
			if !seen[edge] || slices.Contains(s.Depends[:index], edge) {
				return invalid("invalid step dependency")
			}
		}
		if s.ID == p.Reviewer && (s.Write || !slices.Contains(s.Depends, p.Result)) {
			return invalid("review must read the result")
		}
		if s.Write && p.Reviewer != "" && !slices.Contains(s.Depends, p.Reviewer) {
			return invalid("write requires review")
		}
		seen[s.ID] = true
	}
	if !seen[p.Result] || p.Reviewer != "" && !seen[p.Reviewer] {
		return ErrInvalid
	}
	return nil
}

func (t *Tx) Workflows(app, after string) (Page[WorkflowSummary], error) {
	if !ValidID(app) || after != "" && !ValidID(after) {
		return Page[WorkflowSummary]{}, ErrInvalid
	}
	items := list[WorkflowSummary](t, `SELECT jsonb_build_object('id',id,'kind',data->'plan'->>'kind','state',data->>'state','updated',data->'updated','spent',data->'spent',
 'taskId', CASE WHEN data->'plan'->'task'->>'phase' IS NOT NULL THEN data->'plan'->>'goal' END)
 FROM ensemble.workflows WHERE tenant=$1 AND space=$2 AND data->>'owner'=$3 AND data->>'application'=$4 AND id>$5 ORDER BY id LIMIT 51`, t.Tenant, t.Space, t.Actor.ID, app, after)
	return page(items, 50, 0, func(i WorkflowSummary) string { return i.ID }), t.failure
}
func (t *Tx) Workflow(app, id string) (Workflow, error) {
	var w Workflow
	if !ValidID(app) || !ValidID(id) || !t.read(`SELECT data FROM ensemble.workflows WHERE tenant=$1 AND space=$2 AND data->>'owner'=$3 AND data->>'application'=$4 AND id=$5`, &w, t.Tenant, t.Space, t.Actor.ID, app, id) {
		return Workflow{}, ErrMissing
	}
	return w, t.failure
}
func (t *Tx) saveWorkflow(w *Workflow, kind, step string) (Receipt, error) {
	w.Updated = t.Now
	w.Events = append(w.Events, WorkflowEvent{When: t.Now, Kind: kind, Step: step, Generation: w.Generation, Spent: w.Spent})
	t.save("workflows", w.ID, w)
	t.record(Event{Private: true, Subject: w.ID, Kind: "workflow." + kind, Detail: w.Application})
	return Receipt{ID: w.ID, State: w.State}, t.failure
}
func (t *Tx) CreateWorkflow(app string, plan WorkflowPlan) (Receipt, error) {
	if !ValidID(app) || t.Actor.Role == "service" || t.Workspace.Frozen || t.Workspace.SinglePilot {
		return Receipt{}, ErrDenied
	}
	if err := plan.validate(); err != nil {
		return Receipt{}, err
	}
	if plan.Task != nil {
		if err := t.validateTask(app, plan); err != nil {
			return Receipt{}, err
		}
	}
	if plan.Budget > t.Workspace.Budget-t.Workspace.Held-t.Workspace.Spent {
		return Receipt{}, ErrLimit
	}
	w := Workflow{ID: ID("flow"), Owner: t.Actor.ID, Application: app, Plan: plan, Created: t.Now, Generation: 1, State: "running"}
	w.reset()
	return t.saveWorkflow(&w, "created", "")
}
func (w *Workflow) reset() {
	w.Tasks = make([]WorkflowTask, len(w.Plan.Steps))
	for i, s := range w.Plan.Steps {
		w.Tasks[i] = WorkflowTask{ID: s.ID, State: "waiting"}
	}
	w.advance()
}
func (w *Workflow) advance() {
	done := map[string]bool{}
	for i, step := range w.Plan.Steps {
		task := &w.Tasks[i]
		if task.State == "done" {
			done[step.ID] = true
			continue
		}
		if task.State != "waiting" {
			continue
		}
		ready := true
		for _, dep := range step.Depends {
			ready = ready && done[dep]
		}
		if ready {
			task.State = "ready"
			if step.Write && !task.Approved {
				task.State = "approval"
			}
		}
	}
	if len(done) == len(w.Tasks) {
		w.State = "delivered"
	}
}
func (t *Tx) endSlot(task *WorkflowTask) {
	t.exec("UPDATE ensemble.workflow_slots SET deadline=$1 WHERE id=$2", t.Now, task.LeaseHash)
	task.LeaseHash = ""
	task.Deadline = nil
}

// Once an effect is dispatched its external outcome may be unknown. Never
// replay such a write after losing a lease, a connection or a response.
func (t *Tx) haltWorkflow(w *Workflow, state string) {
	w.State = state
	w.Generation++
	for i := range w.Tasks {
		task := &w.Tasks[i]
		if task.State == "leased" {
			t.endSlot(task)
			task.State = "waiting"
			if w.Plan.Steps[i].Write {
				task.State = "uncertain"
				w.State = "failed"
			}
		}
		if task.State == "ready" || task.State == "approval" {
			task.State = "waiting"
		}
		task.Approved = false
	}
}
func (t *Tx) suspendWorkflows(owner string) {
	for _, w := range list[Workflow](t, `SELECT data FROM ensemble.workflows WHERE data->>'state'='running' AND ($1='' OR data->>'owner'=$1)`, owner) {
		t.haltWorkflow(&w, "paused")
		t.saveWorkflow(&w, "suspended", "")
	}
}

func (t *Tx) claimStep(w *Workflow, task *WorkflowTask, s WorkflowStep, c WorkflowCommand) error {
	if task.State != "ready" || s.Write && !task.Approved || !ValidID(c.Lease) || len(c.Lease) < 24 {
		return ErrConflict
	}
	if s.Maximum > w.Plan.Budget-w.Spent || s.Maximum > t.Workspace.Budget-t.Workspace.Held-t.Workspace.Spent {
		return ErrLimit
	}
	// App tools and ordinary missions share both the workspace pool and
	// the owner's initial worker ceiling, even across multiple applications.
	if t.available(Mission{Owner: w.Owner, Slots: min(16, t.Workspace.MaxWorkers)}) == 0 {
		if t.failure != nil {
			return t.failure
		}
		return ErrWorkflowBusy
	}
	if s.Write && w.Plan.Task != nil {
		if err := t.recordTaskEffect(w); err != nil {
			return err
		}
	}
	// Debit at maximum before dispatch. Only a current settlement can
	// release unused allowance. Expired and interrupted work remains counted.
	task.Charged += s.Maximum
	t.Workspace.Spent += s.Maximum
	w.Spent += s.Maximum
	deadline := t.Now.Add(time.Duration(s.Timeout) * time.Second)
	task.Deadline = &deadline
	task.LeaseHash = Digest([]byte(c.Lease))
	task.State = "leased"
	var inserted bool
	if !t.read(`INSERT INTO ensemble.workflow_slots(tenant,space,id,owner_id,deadline) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING RETURNING true`, &inserted, t.Tenant, t.Space, task.LeaseHash, w.Owner, deadline) {
		return ErrConflict
	}
	return t.failure
}
func (t *Tx) CommandWorkflow(app, id string, c WorkflowCommand) (Receipt, error) {
	w, err := t.Workflow(app, id)
	if err != nil {
		return Receipt{}, err
	}
	stepAction := slices.Contains([]string{"approve", "deny", "claim", "complete", "fail", "expire"}, c.Action)
	leaseAction := slices.Contains([]string{"claim", "complete", "fail"}, c.Action)
	textAction := slices.Contains([]string{"steer", "post", "complete"}, c.Action)
	if stepAction != (c.Step != "") || stepAction && !ValidID(c.Step) ||
		leaseAction != (c.Lease != "") || leaseAction && !ValidID(c.Lease) ||
		textAction != (c.Text != "") || c.Action != "complete" && (c.Charge != 0 || c.Accepted) {
		return Receipt{}, ErrInvalid
	}
	if c.Generation != w.Generation || w.State != "running" && w.State != "paused" {
		return Receipt{}, ErrConflict
	}
	if t.Workspace.Frozen && c.Action != "stop" {
		return Receipt{}, ErrDenied
	}
	if len(w.Events) >= 512 && c.Action != "stop" {
		return Receipt{}, ErrLimit
	}
	idx := slices.IndexFunc(w.Tasks, func(task WorkflowTask) bool { return task.ID == c.Step })
	if w.State == "paused" && c.Action != "resume" && c.Action != "stop" && c.Action != "steer" {
		return Receipt{}, ErrConflict
	}
	if w.Plan.Task != nil {
		// An approved task has an immutable local goal. Revisions start at
		// the planner again. Task payloads always stay in the local vault.
		if c.Action == "steer" || c.Action == "post" {
			return Receipt{}, ErrDenied
		}
		if c.Action == "complete" && !taskRef(c.Text) {
			return Receipt{}, ErrInvalid
		}
	}
	switch c.Action {
	case "pause", "stop":
		state := "paused"
		if c.Action == "stop" {
			state = "cancelled"
		}
		t.haltWorkflow(&w, state)
	case "resume":
		if w.State != "paused" {
			return Receipt{}, ErrConflict
		}
		w.State = "running"
		w.Generation++
		w.advance()
	case "steer":
		if !validText(c.Text, 16384) {
			return Receipt{}, ErrInvalid
		}
		for j, task := range w.Tasks {
			if w.Plan.Steps[j].Write && (task.State == "done" || task.State == "leased") {
				return Receipt{}, ErrDenied
			}
		}
		t.haltWorkflow(&w, "running")
		w.Plan.Goal = c.Text
		w.Posts = nil
		w.reset()
	case "post":
		if !w.Plan.Forum || !validText(c.Text, 8192) || len(w.Posts) >= 128 {
			return Receipt{}, ErrInvalid
		}
		w.Posts = append(w.Posts, WorkflowPost{Author: "owner", Text: c.Text, At: t.Now})
	case "approve", "deny", "claim", "complete", "fail", "expire":
		if idx < 0 {
			return Receipt{}, ErrInvalid
		}
		task, step := &w.Tasks[idx], w.Plan.Steps[idx]
		switch c.Action {
		case "approve", "deny":
			if !step.Write || task.State != "approval" {
				return Receipt{}, ErrConflict
			}
			if c.Action == "deny" {
				t.haltWorkflow(&w, "cancelled")
				task.State = "denied"
			} else {
				task.State = "ready"
				task.Approved = true
			}
		case "claim":
			if err = t.claimStep(&w, task, step, c); err != nil {
				return Receipt{}, err
			}
		case "expire":
			if task.State != "leased" || task.Deadline == nil || task.Deadline.After(t.Now) {
				return Receipt{}, ErrConflict
			}
			t.haltWorkflow(&w, "failed")
			if !step.Write {
				task.State = "expired"
			}
		case "complete", "fail":
			if task.State != "leased" || task.Deadline == nil || !task.Deadline.After(t.Now) || task.LeaseHash != Digest([]byte(c.Lease)) {
				return Receipt{}, ErrStale
			}
			if c.Action == "fail" {
				t.haltWorkflow(&w, "failed")
				if !step.Write {
					task.State = "failed"
				}
				break
			}
			if !validText(c.Text, 32768) || c.Charge < 0 || c.Charge > step.Maximum {
				return Receipt{}, ErrInvalid
			}
			t.endSlot(task)
			refund := step.Maximum - c.Charge
			w.Spent -= refund
			task.Charged -= refund
			t.Workspace.Spent -= refund
			task.State = "done"
			task.Output = c.Text
			if w.Plan.Forum {
				w.Posts = append(w.Posts, WorkflowPost{Author: step.ID, Text: c.Text, At: t.Now})
			}
			if step.ID == w.Plan.Reviewer && !c.Accepted {
				t.haltWorkflow(&w, "failed")
				task.State = "rejected"
			} else {
				w.advance()
			}
		}
	default:
		return Receipt{}, ErrInvalid
	}
	return t.saveWorkflow(&w, c.Action, c.Step)
}
