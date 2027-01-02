package core

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/fixture"
	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/workset"
)

func validText(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && project.SafeText(s, limit)
}

type storedSource struct {
	DeliveryPin string            `json:"deliveryPin,omitempty"`
	Matrix      *workset.Matrix   `json:"matrix,omitempty"`
	PathPolicy  int               `json:"pathPolicy,omitempty"`
	Corpus      *workset.Manifest `json:"corpus,omitempty"`
	project.Snapshot
	Checks    *project.FunctionChecks `json:"checks,omitempty"`
	Baselines []project.Baseline      `json:"baselines,omitempty"`
}

func (t *Tx) Snapshot(id string) (project.Snapshot, error) {
	s, err := t.sourceRecord(id)
	return s.Snapshot, err
}
func (t *Tx) sourceRecord(id string) (storedSource, error) {
	if id == fixture.Source().ID {
		return storedSource{Snapshot: fixture.Source()}, nil
	}
	var s storedSource
	if !t.get("snapshots", id, &s) {
		return s, ErrMissing
	}
	if s.PathPolicy != project.PathPolicy && !s.AllowedPaths() {
		return storedSource{}, ErrDenied
	}
	return s, nil
}

type Source struct {
	PairStatements bool              `json:"pairStatements,omitempty"`
	AgentVersion   string            `json:"agentVersion,omitempty"`
	Corpus         *workset.Manifest `json:"corpus,omitempty"`
	ProtectedCases int               `json:"protectedCases,omitempty"`
	Measurements   int               `json:"measurements,omitempty"`
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Base           string            `json:"base"`
}

func (t *Tx) Sources() []Source {
	f := fixture.Source()
	return append([]Source{{ID: f.ID, Name: f.Name, Base: f.Base, AgentVersion: agentVersion(f.ID)}}, list[Source](t, `SELECT jsonb_build_object(
   'id',id,'name',data->'name','base',data->'base','corpus',data->'corpus',
   'pairStatements',data->'checks'->'pairStatements',
   'protectedCases',coalesce(jsonb_array_length(data->'checks'->'cases'),0),
   'measurements',coalesce(jsonb_array_length(data->'baselines'),0)) FROM ensemble.snapshots WHERE NOT data ? 'deliveryPin' ORDER BY id`)...)
}
func (t *Tx) Import(s project.Snapshot) (Receipt, error) {
	return t.ImportSubmission(project.Submission{Snapshot: s})
}

func (t *Tx) ImportSubmission(in project.Submission) (Receipt, error) {
	if !t.Actor.Admin() {
		return Receipt{}, ErrDenied
	}
	values, err := in.Prepare()
	if err != nil {
		return Receipt{}, invalid(err.Error())
	}
	s := in.Snapshot
	s.ID = ID("src")
	// Store the aggregate outputs separately from source files. Snapshot()
	// intentionally projects only the repository input into subsequent jobs.
	t.save("snapshots", s.ID, storedSource{PathPolicy: project.PathPolicy, Snapshot: s, Baselines: values, Checks: in.Checks})
	t.Event("", "source.imported", s.Name+" · "+s.Hash())
	return Receipt{ID: s.ID}, nil
}
func (t *Tx) Missions() []Mission {
	return list[Mission](t, `SELECT CASE WHEN `+titleHeld+`
   THEN (data-'withheldSeq'-'repairs'-'crossCheck'-'repeatPost'-'snapshot') || '{"goal":"Withheld mission"}'::jsonb
   WHEN data ? 'verifies' THEN data-'withheldSeq'-'repairs'-'snapshot'
   ELSE data-'withheldSeq'-'repairs' END FROM ensemble.missions
   WHERE tenant=$1 AND space=$2 AND touched_at<='infinity' ORDER BY touched_at DESC,id DESC LIMIT 200`, t.Tenant, t.Space)
}
func (t *Tx) Mission(id string) (Mission, error) {
	var m Mission
	if !t.get("missions", id, &m) {
		return m, ErrMissing
	}
	return m, nil
}
func (t *Tx) tasks(id string) []Task {
	return list[Task](t, "SELECT data FROM ensemble.live_tasks WHERE mission=$1 ORDER BY (data->>'created')::timestamptz,id", id)
}
func (t *Tx) messages(id string) []Message {
	return list[Message](t, "SELECT data FROM ensemble.messages WHERE mission=$1 ORDER BY (data->>'at')::timestamptz,(data->>'kind'='answer'),id", id)
}
func (t *Tx) effects(id string) []Effect {
	return list[Effect](t, effectsQuery, id)
}
func (t *Tx) putMission(m *Mission) {
	if m.WaitForOwner && (m.State == "running" || m.State == "publishing") {
		t.fail(ErrDenied)
		return
	}
	if m.Terminal() {
		m.WaitForOwner = false
	}
	if m.State != "blocked" && !(m.State == "paused" && m.WaitForOwner) {
		m.Blocker = nil
	}
	if m.ScaleReview != nil && m.State != "running" {
		t.endScaleReviews(m)
	}
	m.Updated = t.Now
	t.save("missions", m.ID, m)
}
func (t *Tx) putTask(task *Task) { t.save("tasks", task.ID, task, task.Mission) }
func (t *Tx) say(m Mission, author, kind, value string, evidence ...string) {
	x := Message{Evidence: evidence, Revision: m.Revision, ID: ID("msg"), Mission: m.ID, Author: author, Text: value, Kind: kind, At: t.Now}
	if kind == "blocked" {
		x.Blocker = m.Blocker
		if m.WaitForOwner {
			// This notice follows the owner's goal in the same transaction.
			// Use a fresh database timestamp rather than random ID order.
			t.read(currentClock, &x.At)
		}
	}
	t.addMessage(x)
}
func (t *Tx) addMessage(x Message) {
	t.save("messages", x.ID, x, x.Mission)
	t.Event(x.Mission, "conversation."+x.Kind, x.Author)
}
func grant(role string, forum bool) Grant {
	g := Grant{Read: true, Forum: forum}
	switch role {
	case "lead", "coordinator":
		g.Plan = true
		g.Delegate = []string{"analyst", "researcher", "builder", "coordinator", "reviewer"}
	case "builder":
		g.Edit = true
	case "verifier":
		g.Verify = true
		g.Forum = false
	case "reviewer":
		g.Forum = false
	}
	return g
}

// Construct all grants before saving any children. A denied assignment
// near the end of a proposed team must leave no earlier siblings behind.
func (t *Tx) assignment(m Mission, parent Task, a Assignment) (Task, error) {
	if parent.ID == "" && a.Role != "lead" {
		return Task{}, ErrDenied
	}
	if parent.ID != "" && (!parent.Grant.Plan || !slices.Contains(parent.Grant.Delegate, a.Role) || parent.Depth >= MaxDepth || parent.Mission != m.ID || parent.Revision != m.Revision) {
		return Task{}, ErrDenied
	}
	if !validText(a.Goal, 5000) || !validText(a.Name, 96) {
		return Task{}, ErrInvalid
	}
	task := Task{ID: ID("task"), Mission: m.ID, Revision: m.Revision, Parent: parent.ID, Role: a.Role, Goal: a.Goal, Name: a.Name, Depth: parent.Depth + 1, Grant: grant(a.Role, m.Forum && (parent.ID == "" || parent.Grant.Forum)), State: "ready", Created: t.Now, ReadyAt: t.Now}
	if m.Mode == Evaluation {
		task.Grant = Grant{}
		switch a.Role {
		case "lead", "coordinator":
			task.Grant = Grant{Plan: true, Delegate: []string{"coordinator", "analyst"}}
		case "analyst":
			task.Grant.Verify = true
		default:
			return Task{}, ErrDenied
		}
	}
	if m.Mode == Connected && len(m.Roles) > 0 {
		task.Grant.Delegate = slices.DeleteFunc(task.Grant.Delegate, func(role string) bool {
			return !slices.Contains(m.Roles, role)
		})
	}
	if m.Deliverable == "report" {
		task.Grant.Edit = false
		task.Grant.Delegate = slices.DeleteFunc(task.Grant.Delegate, func(role string) bool { return role == "builder" })
	}
	if task.Depth >= MaxDepth || len(task.Grant.Delegate) == 0 {
		task.Grant.Plan = false
		task.Grant.Delegate = nil
	}
	return task, nil
}

func (t *Tx) startLead(m Mission) error {
	if m.WaitForOwner {
		return ErrDenied
	}
	task, err := t.assignment(m, Task{}, Assignment{"Mission lead", "lead", m.Goal})
	if err != nil {
		return err
	}
	if m.Corpus != nil {
		task.Partition = &workset.Range{First: 1, Last: m.Corpus.Jobs}
	}
	t.putTask(&task)
	t.record(Event{Mission: m.ID, Kind: "task.created", Detail: task.Name, Subject: task.ID})
	if m.Snapshot != fixture.Source().ID {
		var baselines []project.Baseline
		t.read(`SELECT data->'baselines' FROM ensemble.snapshots
    WHERE tenant=$1 AND space=$2 AND id=$3 AND data?'baselines'`, &baselines, t.Tenant, t.Space, m.Snapshot)
		// Rebuild attributable, immutable evidence on each new revision. A
		// model can offer an interpretation but cannot manufacture these records.
		system := Task{ID: task.ID, Attempt: "ensemble-system"}
		for _, b := range baselines {
			t.artifact(m, system, Artifact{Kind: "baseline", Title: "Workspace measurement · " + b.Name, Body: b.Summary(), Baseline: &b, Base: b.Digest})
		}
	}
	return t.failure
}

func (t *Tx) spawn(m Mission, parent Task, team []Assignment, after map[string][]string, targets map[string]string) error {
	if m.Corpus != nil || parent.ID == "" || !parent.Grant.Plan {
		return ErrDenied
	}
	if len(team) == 0 || len(team) > 40 || parent.Depth >= MaxDepth {
		return ErrInvalid
	}
	if m.LocalModel != "" && (parent.Depth >= 4 || len(team) > 4 || t.counts(m).Total+len(team) > 48) {
		return invalid("local team size or depth reached")
	}
	names := make(map[string]bool, len(team))
	tasks := make([]Task, len(team))
	events := make([]Event, len(team))
	for i, a := range team {
		task, err := t.assignment(m, parent, a)
		if err != nil {
			return err
		}
		if names[a.Name] {
			return ErrInvalid
		}
		names[a.Name] = true
		tasks[i] = task
		events[i] = Event{Mission: m.ID, Kind: "task.created", Detail: task.Name, Subject: task.ID, Actor: parent.ID}
	}
	if err := restrictEdits(m, tasks, targets); err != nil {
		return err
	}
	if err := linkTeam(tasks, after); err != nil {
		return err
	}
	return t.insertTeam(m, tasks, events)
}
func (t *Tx) insertTeam(m Mission, tasks []Task, events []Event) error {
	// New identities must be unique. Only existing assignments use upsert.
	t.exec(`INSERT INTO ensemble.tasks(tenant,space,id,mission,data)
    SELECT $1,$2,value->>'id',$3,value FROM jsonb_array_elements($4::jsonb)`, t.Tenant, t.Space, m.ID, tasks)
	t.batchEvents(m.ID, events)
	return t.failure
}

func (t *Tx) prepareMission(in NewMission, preview *LaunchPreview) (Mission, error) {
	if in.ApplicationModel != nil && (!in.validApplicationModel() || preview == nil && in.PreviewID == "") {
		return Mission{}, ErrDenied
	}
	if t.Workspace.SinglePilot {
		if err := t.checkSinglePilot(in, preview); err != nil {
			return Mission{}, err
		}
	}
	if in.AccountReadings || in.EvaluationOffers != nil || in.ChoiceBinding != "" {
		return t.prepareChoice(in, preview)
	}
	if t.Workspace.Frozen {
		return Mission{}, ErrDenied
	}
	if err := t.checkInvestigation(in); err != nil {
		return Mission{}, err
	}
	in.Goal = strings.TrimSpace(in.Goal)
	if in.RepeatPost != "" && in.Goal == "" {
		in.Goal = RepeatGoal
	}
	if !validText(in.Goal, 4000) {
		return Mission{}, invalid("enter a goal without credentials")
	}
	if err := in.ValidateForum(); err != nil {
		return Mission{}, err
	}
	for _, id := range in.Follow {
		var th Thread
		if !t.get("threads", id, &th) || th.Private {
			return Mission{}, ErrMissing
		}
	}
	if in.Mode == "" {
		in.Mode = Local
	}
	if in.Snapshot == "" {
		in.Snapshot = fixture.Source().ID
	}
	if in.Budget == 0 {
		in.Budget = min(t.Workspace.Budget, 5*Micro)
	}
	if in.Budget < 1 || in.Budget > t.Workspace.Budget || in.Mode != Local && in.Mode != Connected && in.Mode != Evaluation {
		return Mission{}, ErrInvalid
	}
	source, err := t.sourceRecord(in.Snapshot)
	if err != nil {
		return Mission{}, err
	}
	if in.trial != nil {
		if in.Mode != Evaluation || in.trial.Pin == "" || source.DeliveryPin != in.trial.Pin {
			return Mission{}, ErrDenied
		}
	} else if source.DeliveryPin != "" {
		return Mission{}, ErrDenied
	}
	if in.SourceReview != "" && (in.Mode != Connected || source.Corpus != nil || source.Checks != nil ||
		in.SourceReview != project.ReviewHash(source.Snapshot, project.CheckInfo{}, source.Baselines)) {
		return Mission{}, ErrDenied
	}
	var corpus *workset.Profile
	if in.Mode == Evaluation {
		if !t.Actor.Admin() || source.Corpus == nil || in.EvaluationEngine != source.Corpus.Engine || !workset.Fingerprint(in.Evaluator) || in.Binding == "" || (t.binding != "" && t.binding != in.Binding) ||
			in.Forum || in.Publish || in.Deliverable != "" || in.LocalModel != "" || len(in.Roles)+len(in.Editable)+len(in.Providers) > 0 || source.Hash() != source.Corpus.Program {
			return Mission{}, ErrDenied
		}
		if !in.MatrixLimits.Permits(*source.Corpus) {
			return Mission{}, ErrDenied
		}
		if source.Corpus.Matrix != "" {
			if source.Matrix == nil || in.MatrixID != source.Corpus.Digest {
				return Mission{}, invalid("review and confirm the exact matrix digest before starting")
			}
			if _, err := source.Matrix.Compile(*source.Corpus); err != nil {
				return Mission{}, ErrDenied
			}
		} else if in.MatrixID != "" || source.Matrix != nil {
			return Mission{}, ErrDenied
		}
		corpus = &workset.Profile{Manifest: *source.Corpus, Checker: in.Evaluator}
	} else if source.Corpus != nil || in.Evaluator != "" || in.EvaluationEngine != "" || in.MatrixID != "" {
		return Mission{}, ErrDenied
	}
	if in.Deliverable != "" && in.Deliverable != "change" && in.Deliverable != "report" {
		return Mission{}, ErrInvalid
	}
	if in.Publish {
		if in.Deliverable == "report" {
			return Mission{}, ErrInvalid
		}
		in.Deliverable = "change"
	}
	if in.Mode == Local && in.LocalModel == "" && in.Deliverable != "" {
		return Mission{}, invalid("choose the on-device model for a custom deliverable")
	}
	// In connected mode the operator pin is the only source of this
	// authority. The service never receives the test suite. A report
	// cannot use it, and publication remains limited to the approved file.
	if in.DetachedPair {
		if in.Mode != Connected || in.SourceReview == "" || in.Binding == "" || in.LocalModel != "" ||
			len(source.Snapshot.Files) != 1 || in.Deliverable == "" {
			return Mission{}, ErrDenied
		}
		if in.Deliverable == "report" {
			in.DetachedPair = false
		} else {
			file := source.Snapshot.Paths()[0]
			if !project.Modifiable(file) || !strings.HasSuffix(file, ".js") || len(source.Snapshot.Files[file]) > 3200 ||
				(in.Publish || len(in.Editable) != 0) && !slices.Equal(in.Editable, []string{file}) {
				return Mission{}, ErrDenied
			}
			in.Editable = []string{file}
		}
	}
	var checks *project.CheckInfo
	var helpers []project.FunctionTarget
	if in.LocalModel != "" {
		if in.Mode != Local || in.LocalModel != DeviceModel || in.Binding == "" || !t.Actor.Admin() {
			return Mission{}, ErrDenied
		}
		if in.Deliverable == "" {
			in.Deliverable = "report"
		}
		if in.Deliverable == "change" && in.Snapshot != fixture.Source().ID {
			info, err := source.Checks.Inspect(source.Snapshot)
			if err != nil {
				return Mission{}, invalid("a local model change requires the example project or a protected function suite")
			}
			checks = &info
			in.Editable = []string{info.Path}
			helpers = slices.Clone(source.Checks.Helpers)
			for _, f := range helpers {
				in.Editable = append(in.Editable, f.Path)
			}
		}
	}
	if in.RepairLimit < 0 || in.RepairLimit > MaxCorrections || in.RepairLimit > 0 &&
		(!in.Publish || in.Mode != Connected || len(in.Editable) == 0 || !slices.Contains(in.Roles, "lead") || !slices.Contains(in.Roles, "builder") || in.RepairLimit > 1 && !slices.Contains(in.Roles, "reviewer")) {
		return Mission{}, ErrDenied
	}
	if in.RequireEachFile && !in.RequireHoldout {
		return Mission{}, invalid("file omission checks require owner checks")
	}
	if in.RequireHoldout && (!in.Publish || in.Mode != Connected || in.SourceReview == "" || in.Binding == "" || in.Deliverable != "change") {
		return Mission{}, ErrDenied
	}
	if in.Publish && in.Mode != Connected {
		return Mission{}, invalid("external writes are disabled in local mode")
	}
	if in.Mode == Connected && (!t.Actor.Admin() || t.binding != "" && t.binding != in.Binding) {
		return Mission{}, ErrDenied
	}
	slots := min(t.Workspace.MaxWorkers, 16)
	if in.ApplicationModel != nil {
		slots = min(slots, 4)
	}
	if in.LocalModel != "" {
		slots = min(2, slots)
	}
	if in.Mode == Connected && len(in.Roles) > 0 && (!slices.Contains(in.Roles, "lead") ||
		(in.Deliverable == "change" && !slices.Contains(in.Roles, "builder"))) {
		return Mission{}, invalid("a verified change requires a builder route and an approved checker for this snapshot")
	}
	m := Mission{RequireEachFile: in.RequireEachFile, RequireHoldout: in.RequireHoldout, DetachedPair: in.DetachedPair, SourceReview: in.SourceReview, RepairLimit: in.RepairLimit, TeamOnly: in.TeamOnly, Follow: slices.Clone(in.Follow), Corpus: corpus, Checks: checks, Helpers: helpers, Roles: slices.Clone(in.Roles), Editable: slices.Clone(in.Editable), LocalModel: in.LocalModel, Deliverable: in.Deliverable, Providers: in.Providers, Binding: in.Binding, ID: ID("mission"), Owner: t.Actor.ID, Goal: in.Goal, Revision: 1, Generation: 1, Slots: slots, Mode: in.Mode, Snapshot: in.Snapshot, State: "running", Created: t.Now, Expires: t.Now.Add(24 * time.Hour), BaseBudget: in.Budget, Budget: in.Budget, Forum: in.Forum, Publish: in.Publish}
	m.ApplicationModel = in.ApplicationModel
	// Persist the assignment rule on the mission. An older in-flight
	// grant must not silently change when a worker upgrades.
	if m.Mode == Connected && m.Publish && m.SourceReview != "" && len(m.Editable) > 1 {
		m.AssignFiles = true
		if !m.FileTeam() {
			return Mission{}, ErrDenied
		}
		seen := map[string]bool{}
		for _, path := range m.Editable {
			if seen[path] || !project.Modifiable(path) || source.Snapshot.Files[path] == "" {
				return Mission{}, invalid("assign distinct editable files from the approved snapshot")
			}
			seen[path] = true
		}
	}
	if in.trial != nil {
		ref := *in.trial
		m.Verifies = &ref
	}
	if ref := in.InvestigationOf; ref != nil {
		copy := *ref
		m.InvestigationOf = &copy
	}
	m.Tools, err = in.authorizeTools(t, source.Snapshot)
	if err != nil {
		return Mission{}, err
	}
	if err := t.prepareRepeat(&m, in); err != nil {
		return Mission{}, err
	}
	if err := t.requestScaleReviews(&m, in); err != nil {
		return Mission{}, err
	}
	if in.Measurement != nil {
		if err := t.declareActivity(&m, *in.Measurement, source); err != nil {
			return Mission{}, err
		}
	}
	if err := t.holdForOwner(&m, in.WaitForOwner, m.Goal); err != nil {
		return Mission{}, err
	}
	if err := t.checkLaunch(in, &m, source, preview); err != nil {
		return Mission{}, err
	}
	return m, t.failure
}

func (t *Tx) Create(in NewMission) (Receipt, error) {
	m, err := t.prepareMission(in, nil)
	if err != nil {
		return Receipt{}, err
	}
	if m.Forum && !m.WaitForOwner {
		topic, err := t.CreateThread(NewThread{Title: "Mission · " + m.ID})
		if err != nil {
			return Receipt{}, err
		}
		m.Topic = topic.ID
	}
	t.putMission(&m)
	t.Event(m.ID, "mission.created", m.Goal)
	// usePlan verifies that this commitment immediately follows creation.
	if m.Measurement != nil {
		t.Event(m.ID, "activity.planned", m.Measurement.ID)
	} else if c := m.EvaluationChoice; c != nil && len(c.Plans) > 0 {
		t.Event(m.ID, "activity.offered", c.Digest)
	}
	if m.ScaleReview != nil {
		t.Event(m.ID, "scale.review_enabled", fmt.Sprintf("Owner requested proposals up to %d slots. Every increase needs a separate decision.", m.ScaleReview.Through))
	}
	if m.Publish {
		t.Event(m.ID, "publication.authorized", fmt.Sprintf("One pull request and issue comment · up to %d CI corrections · deployment %s", m.RepairLimit, m.Binding))
	}
	if m.PreviewID != "" {
		t.Event(m.ID, "mission.preview_matched", m.PreviewID)
	}
	t.linkInvestigation(m)
	t.say(m, t.Actor.ID, "goal", m.Goal)
	if c := m.EvaluationChoice; c != nil {
		t.Event(m.ID, "evaluation.offered", c.Digest)
		t.say(m, "lead", "plan", fmt.Sprintf("I’ll compare the %d approved evaluations with your goal. I’ll only start a check if two separate readings agree.", len(c.Options)))
	}
	if err := t.dispatchOrWait(m); err != nil {
		return Receipt{}, err
	}
	receipt := Receipt{ID: m.ID, State: m.State}
	if c := m.EvaluationChoice; c != nil && (len(c.Plans) > 0 || c.Readers != nil) {
		receipt.OfferDigest = c.Digest
	}
	return receipt, nil
}
func (t *Tx) ownerAuthorized(m Mission) bool {
	member, ok := t.member(m.Owner)
	if m.LocalModel != "" {
		return ok && m.Mode == Local && member.Admin()
	}
	return ok && (m.Mode == Local || member.Admin() && (t.binding == "" || t.binding == m.Binding))
}
func (t *Tx) canControl(m Mission) bool {
	return t.Actor.Admin() || t.Actor.ID == m.Owner && t.ownerAuthorized(m)
}
func (t *Tx) invalidate(m *Mission, state, reason string) {
	t.closeAdmission(m, state, reason, nil)
}
func (t *Tx) closeAdmission(m *Mission, state, reason string, blocker *Blocker) {
	// Administrative pauses must not consume an outstanding owner choice.
	// Keep the new pause reason and advance the generation as usual.
	if state == "paused" && m.WaitForOwner && m.Blocker != nil && m.Blocker.Role == "owner" {
		blocker = m.Blocker
	}
	m.Blocker = blocker
	m.Generation++
	m.LastRecall = m.Generation
	captured := t.captureRecall(*m)
	m.Partial = nil
	m.CheckOnly = ""
	m.State = state
	m.Result = reason
	// A fan-out of thousands must not turn a stop into thousands of
	// application round trips. Fence every live lease in the same transaction.
	terminal := state == "cancelled" || state == "superseded" || state == "archived"
	if m.ApplicationModel != nil {
		t.interruptApplication(m)
	}
	t.exec(`SELECT ensemble.fence_work($1,$2,$3,$4,$5)`, t.Tenant, t.Space, m.ID, m.Revision, terminal)
	t.exec(`UPDATE ensemble.decisions SET data=data || '{"state":"superseded"}'::jsonb WHERE mission=$1 AND data->>'state'='pending'`, m.ID)
	t.exec(`UPDATE ensemble.effects SET data=data || '{"state":"unknown"}'::jsonb WHERE mission=$1 AND data->>'state'='dispatching'`, m.ID)
	if m.RequireHoldout {
		// A fenced local review has no external effect to reconcile.
		t.exec(`UPDATE ensemble.effects SET data=(data-'attempt'-'until'-'dispatchDigest'-'detail')||'{"state":"pending"}'::jsonb
			WHERE mission=$1 AND data->>'state'='checking'`, m.ID)
	}
	t.putMission(m)
	t.Event(m.ID, "mission."+state, reason)
	t.recordRecall(*m, captured)
}
func (t *Tx) CommandMission(id string, c Control) (Receipt, error) {
	m, err := t.Mission(id)
	if err != nil {
		return Receipt{}, err
	}
	stop := c.Action == "pause" || c.Action == "stop"
	if !t.canControl(m) && !(stop && t.Actor.Security()) {
		return Receipt{}, ErrDenied
	}
	if m.Terminal() {
		return Receipt{}, ErrConflict
	}
	if c.CurrentOnly {
		if c.Action != "pause" {
			return Receipt{}, ErrInvalid
		}
		if m.State != "running" && m.State != "publishing" {
			return Receipt{}, ErrConflict
		}
	}
	if !stop && (t.Workspace.Frozen || !t.ownerAuthorized(m)) {
		return Receipt{}, ErrDenied
	}
	if (!stop || c.CurrentOnly) && (m.Revision != c.Revision || m.Generation != c.Generation) {
		return Receipt{}, ErrConflict
	}
	if c.Action == "resume" && m.ChoosingOnAccount() && m.EvaluationChoice.Allocated != m.EvaluationChoice.reading() {
		return Receipt{}, invalid("this reading was already reserved. Start a newly reviewed mission to try again")
	}
	if c.Action == "resume" && m.EvaluationChoice != nil && !m.ChoosingEvaluation() && m.Corpus == nil {
		return Receipt{}, ErrDenied
	}
	if m.Mode == Evaluation && (c.Action == "steer" || c.Action == "clarify" || c.Action == "budget") {
		return Receipt{}, ErrDenied
	}
	if m.WaitForOwner && c.Action != "clarify" && c.Action != "stop" {
		return Receipt{}, invalid("the owner must answer the pending question before work can start")
	}
	switch c.Action {
	case "pause", "stop":
		state := "paused"
		if c.Action == "stop" {
			state = "cancelled"
		}
		t.signalStop("mission:" + m.ID)
		reason := "Admission closed by " + t.Actor.Name
		if c.CurrentOnly {
			reason += " (current version only)"
		}
		t.invalidate(&m, state, reason)
	case "resume":
		if m.RequireHoldout {
			for _, e := range t.effects(m.ID) {
				if h := e.Holdout; h != nil && !h.Passed {
					return Receipt{}, invalid("owner checks rejected the selected change. Start a new mission")
				}
			}
		}
		if m.CrossCheck != nil && m.CrossCheck.State == "different" {
			if m.RepeatPost != "" {
				return Receipt{}, invalid("the repeated calculation disagreed. Inspect both results and stop this check")
			}
			return Receipt{}, invalid("the repeated calculation disagreed. Revise the objective or stop this mission")
		}
		if m.State != "paused" && m.State != "blocked" && m.State != "partial" {
			return Receipt{}, ErrConflict
		}
		if !t.Now.Before(m.Expires) || !t.sourcesClear(m) || t.openIncident(id) {
			return Receipt{}, ErrDenied
		}
		if t.unsettled(id) {
			return Receipt{}, invalid("resolve pending external calls before resuming")
		}
		// After agreement the only remaining work is the approved, zero-cost checker.
		checking := m.Mode == Evaluation && m.Corpus != nil && m.EvaluationChoice != nil && m.EvaluationChoice.Readers != nil && m.Held == 0 && m.Spent == m.Budget
		if !checking && m.Held+m.Spent >= m.Budget && (m.Repairing || len(t.effects(id)) == 0) {
			return Receipt{}, ErrLimit
		}
		if !m.Repairing && len(t.effects(id)) != 0 {
			m.State = "publishing"
		} else {
			m.State = "running"
		}
		m.Generation++
		m.Result = ""
		t.Event(id, "mission.resumed", "Live grants rechecked")
		if m.State == "publishing" {
			t.finishPublication(&m)
		}
		t.putMission(&m)
	case "steer", "clarify":
		// A missing-input answer is a change to the instructions. It cannot
		// resume old work or authorize an effect under the old objective.
		goal := c.Text
		kind := "steer"
		if c.Action == "clarify" {
			goal, err = t.clarifiedGoal(m, c)
			if err != nil {
				return Receipt{}, err
			}
			kind = "clarification"
		}
		if m.RequireCheck && m.CrossCheck != nil {
			return Receipt{}, invalid("the required request is already drafted. Start a new mission to change its objective")
		}
		if m.RepeatPost != "" {
			return Receipt{}, invalid("a comparison is limited to one approved request. Start a new mission for a different objective")
		}
		if !validText(goal, 4000) {
			return Receipt{}, ErrInvalid
		}
		if len(t.effects(id)) > 0 || t.openIncident(id) {
			return Receipt{}, ErrConflict
		}
		t.invalidate(&m, "superseded", "Owner revised the objective")
		// Higher limits were authorized for the previous objective only. Keep
		// actual charges and reservations on the same ledger. A legacy record
		// without an original budget cannot inherit an approved increase.
		if m.BaseBudget == 0 {
			var approved bool
			t.read("SELECT EXISTS(SELECT 1 FROM ensemble.decisions WHERE mission=$1 AND data->>'kind'='budget' AND data->>'state'='approved')", &approved, m.ID)
			if !approved {
				m.BaseBudget = m.Budget
			}
		}
		m.Budget = max(m.BaseBudget, m.Spent+m.Held)
		m.LimitReset = true
		m.PreviewID = ""
		m.AssumptionID = ""
		m.Slots = min(16, t.Workspace.MaxWorkers)
		if m.ApplicationModel != nil {
			m.Slots = min(4, m.Slots)
		}
		if m.LocalModel != "" {
			m.Slots = min(2, m.Slots)
		}
		m.WaitForOwner = false
		m.Revision++
		m.Goal = goal
		m.Result = ""
		m.State = "running"
		if m.Mode == Connected && t.unsettled(m.ID) {
			m.State = "paused"
			m.Result = "Reconcile the previous revision's outstanding calls before resuming."
		}
		m.Context = nil
		if m.CrossCheck != nil {
			// Discard the prior links without refreshing the referral allowance.
			m.CrossCheck = &CrossCheck{State: "closed"}
		}
		m.ForumSeeded = false
		m.Topic = ""
		m.FullTopics = nil
		if err := t.holdForOwner(&m, false, c.Text); err != nil {
			return Receipt{}, err
		}
		if m.Forum && !m.WaitForOwner {
			topic, err := t.CreateThread(NewThread{Title: fmt.Sprintf("Mission · %s · Revision %d", m.ID, m.Revision)})
			if err != nil {
				return Receipt{}, err
			}
			m.Topic = topic.ID
		}
		t.putMission(&m)
		t.say(m, t.Actor.ID, kind, c.Text)
		if err = t.dispatchOrWait(m); err != nil {
			return Receipt{}, err
		}
	case "end_scale_reviews":
		if m.ScaleReview == nil || m.Owner != t.Actor.ID || t.Actor.Role == "service" {
			return Receipt{}, ErrDenied
		}
		t.endScaleReviews(&m)
		t.putMission(&m)
		t.Event(m.ID, "scale.review_ended", "The owner ended automatic proposals")
	case "scale", "budget":
		if m.LocalModel != "" || (c.Action == "scale" && m.RepeatPost != "") {
			return Receipt{}, ErrDenied
		}
		return t.propose(m, c)
	default:
		return Receipt{}, ErrInvalid
	}
	return Receipt{ID: m.ID, State: m.State}, nil
}

// NextWorkerLimit is the largest new ceiling available in a single
// approval. The workspace policy may impose a lower value.
func NextWorkerLimit(slots int) int {
	for _, n := range []int{16, 100, 1000, 5000, 10000, 25000, 35000} {
		if n > slots {
			return n
		}
	}
	return 35000
}

func (t *Tx) increaseTerms(m Mission, c Control) (Decision, Mission, error) {
	if c.Proposed < 1 || !validText(c.Text, 1000) {
		return Decision{}, Mission{}, ErrInvalid
	}
	proposed := m
	switch c.Action {
	case "scale":
		ceiling := min(t.Workspace.MaxWorkers, NextWorkerLimit(m.Slots))
		if c.Proposed <= int64(m.Slots) || c.Proposed > int64(ceiling) {
			return Decision{}, Mission{}, ErrLimit
		}
		if c.Proposed > 1000 && (!t.Workspace.AllowLarge || !c.OptIn) {
			return Decision{}, Mission{}, ErrDenied
		}
		proposed.Slots = int(c.Proposed)
	case "budget":
		if c.Proposed <= m.Budget || c.Proposed > t.Workspace.Budget {
			return Decision{}, Mission{}, ErrLimit
		}
		proposed.Budget = c.Proposed
	default:
		return Decision{}, Mission{}, ErrInvalid
	}
	return Decision{ID: ID("decision"), Mission: m.ID, Revision: m.Revision, Generation: m.Generation, Requester: t.Actor.ID, Kind: c.Action, State: "pending", Proposed: c.Proposed, Rationale: c.Text, Expires: t.Now.Add(15 * time.Minute)}, proposed, nil
}
func (t *Tx) propose(m Mission, c Control) (Receipt, error) {
	d, proposed, err := t.increaseTerms(m, c)
	if err != nil {
		return Receipt{}, err
	}
	estimate, err := t.Forecast(proposed)
	if err != nil {
		return Receipt{}, err
	}
	r := t.saveProposal(m, d, estimate)
	return r, t.failure
}

func (t *Tx) saveProposal(m Mission, d Decision, estimate Forecast) Receipt {
	d.Forecast = &estimate
	d.Digest = t.decisionDigest(m, d)
	t.save("decisions", d.ID, d, m.ID)
	t.Event(m.ID, "decision.requested", fmt.Sprintf("%s · %d", d.Kind, d.Proposed))
	return Receipt{ID: d.ID, State: d.State}
}
func (t *Tx) Respond(id string, response Response) (Receipt, error) {
	var d Decision
	if !t.get("decisions", id, &d) {
		return Receipt{}, ErrMissing
	}
	m, err := t.Mission(d.Mission)
	if err != nil {
		return Receipt{}, err
	}
	if t.Workspace.Frozen || t.Actor.Role == "service" || !t.canControl(m) || (response.Accept && t.Actor.ID != m.Owner) {
		return Receipt{}, ErrDenied
	}
	expected := d.Digest
	live := t.decisionDigest(m, d)
	if d.State != "pending" || m.Terminal() || !t.Now.Before(m.Expires) || t.openIncident(m.ID) || !t.sourcesClear(m) || !t.Now.Before(d.Expires) || d.Generation != m.Generation || d.Revision != m.Revision || live != expected || response.Digest != expected {
		return Receipt{}, ErrConflict
	}
	if !t.ownerAuthorized(m) {
		return Receipt{}, ErrDenied
	}
	if d.ReviewThrough > 0 {
		if !t.reviewMatches(m, d) {
			return Receipt{}, ErrConflict
		}
		if response.Accept && int(d.Proposed) < m.ScaleReview.Through {
			m.ScaleReview.Pending = ""
			m.ScaleReview.CheckAfter = time.Time{}
		} else {
			m.ScaleReview = nil
		}
	} else if response.Accept && m.ScaleReview != nil {
		// A separate change to the terms ends the automatic sequence.
		m.ScaleReview = nil
	}
	d.State = "rejected"
	d.Responder = t.Actor.ID
	if response.Accept {
		if d.Kind == "budget" {
			m.Budget = d.Proposed
			m.LimitReset = false
		} else {
			m.Slots = int(d.Proposed)
		}
		d.State = "approved"
		t.exec(`UPDATE ensemble.decisions SET data=data || '{"state":"superseded"}'::jsonb
		 WHERE mission=$1 AND id<>$2 AND data->>'state'='pending'`, m.ID, id)
	}
	if response.Accept || d.ReviewThrough > 0 {
		t.putMission(&m)
	}
	t.save("decisions", d.ID, d, d.Mission)
	t.Event(m.ID, "decision."+d.State, d.Kind+" · "+d.ID)
	return Receipt{ID: d.ID, State: d.State}, nil
}

// DeviceChecker returns the only checker allowed for this local mission.
func (m Mission) DeviceChecker() string {
	if m.LocalModel != DeviceModel || m.Mode != Local || m.Publish || m.Deliverable != "change" {
		return ""
	}
	if m.Checks != nil && m.Snapshot != fixture.Source().ID {
		return "local/wasi-function-checker"
	}
	if m.Checks == nil && m.Snapshot == fixture.Source().ID {
		return "local/wasi-invite-checker"
	}
	return ""
}
