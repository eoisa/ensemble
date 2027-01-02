package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/fixture"
	"github.com/eoisa/ensemble/internal/project"
)

type Quote struct {
	Provider          string
	MaxCost           int64
	Account           string
	Tokens            int
	RequestsPerMinute int
	TokensPerMinute   int
	Concurrent        int
}
type Pricing func(Scope, Mission, Task) (Quote, error)

const Lease = 30 * time.Second

func (t *Tx) activeMission(m Mission) bool {
	return !t.Workspace.Frozen && m.State == "running" && t.Now.Before(m.Expires) && t.ownerAuthorized(m) && t.sourcesClear(m)
}

func (t *Tx) current(m Mission, x Task) bool {
	return x.Mission == m.ID && x.State == "running" && x.Revision == m.Revision && t.Now.Before(x.Until)
}

func (t *Tx) live(m Mission, x Task) bool {
	return t.activeMission(m) && t.current(m, x) && t.inChain(m, x, nil)
}

func (j Job) matches(m Mission, x Task) bool {
	if !sameValue(j.Mission.ApplicationModel, m.ApplicationModel) {
		return false
	}
	if m.ChoosingEvaluation() || j.Mission.EvaluationChoice != nil {
		if !m.ChoosingEvaluation() || !j.Mission.ChoosingEvaluation() || fingerprint(j.Mission.EvaluationChoice) != fingerprint(m.EvaluationChoice) {
			return false
		}
	}
	return j.Mission.AssignFiles == m.AssignFiles && j.Mission.Forum == m.Forum && j.Mission.TeamOnly == m.TeamOnly && slices.Equal(j.Mission.Follow, m.Follow) && j.Mission.Topic == m.Topic && j.Mission.ID == m.ID && j.Mission.Generation == m.Generation && j.Mission.Revision == m.Revision &&
		x.ObservedFirst == j.Task.ObservedFirst && x.FollowedUp == j.Task.FollowedUp &&
		x.ID == j.Task.ID && x.Attempt == j.Task.Attempt && x.Epoch == j.Task.Epoch && x.Turn == j.Task.Turn &&
		x.Tool == j.Task.Tool && x.Parent == j.Task.Parent && x.Role == j.Task.Role && x.Provider == j.Task.Provider &&
		sameValue(j.Mission.Corpus, m.Corpus) && sameValue(x.Partition, j.Task.Partition) && sameValue(x.Pack, j.Task.Pack) && x.Divided == j.Task.Divided &&
		x.Goal == j.Task.Goal && x.Depth == j.Task.Depth && slices.Equal(x.Needs, j.Task.Needs) && slices.Equal(x.Enables, j.Task.Enables) && fingerprint(x.Grant) == fingerprint(j.Task.Grant)
}

// Reuse a parent only inside one locked transaction before any changes to the tree.
func (t *Tx) inChain(m Mission, task Task, cache map[string]Task) bool {
	for i := 0; i <= MaxDepth; i++ {
		if !m.validTarget(task) {
			return false
		}
		if needs, ok := t.prerequisites(task, cache); !ok || !slices.Equal(needs, task.Needs) {
			return false
		}
		if task.Parent == "" {
			return task.Role == "lead" && task.Depth == 1
		}
		parent, found := cache[task.Parent]
		if !found {
			if !t.get("tasks", task.Parent, &parent) {
				return false
			}
			if cache != nil {
				cache[task.Parent] = parent
			}
		}
		if parent.Mission != m.ID || parent.State != "waiting" || parent.Revision != m.Revision || parent.Depth+1 != task.Depth {
			return false
		}
		if task.Role == "tool" {
			if !m.validToolParent(task, parent) {
				return false
			}
		} else if task.Role != "verifier" && !slices.Contains(parent.Grant.Delegate, task.Role) {
			return false
		}
		task = parent
	}
	return false
}
func (t *Tx) markUnknown(attempt string) {
	var e Expense
	if !t.get("expenses", attempt, &e) || e.State != "held" {
		return
	}
	e.State = "unknown"
	if e.Reserved == 0 && strings.HasPrefix(e.Provider, "local/") {
		e.State = "settled"
		e.Reference = "unpaid local attempt invalidated"
	} else if e.applicationTurn() {
		e.State = "settled"
		e.Reference = interruptedApplication
	}
	t.save("expenses", e.ID, e, e.Mission)
}
func (t *Tx) unsettled(id string) bool {
	var yes bool
	t.read(`SELECT EXISTS(SELECT 1 FROM ensemble.expenses WHERE mission=$1 AND data->>'state'='unknown')
   OR EXISTS(SELECT 1 FROM ensemble.effects WHERE mission=$1 AND data->>'state' IN ('dispatching','unknown'))`, &yes, id)
	return yes
}
func (t *Tx) settle(m *Mission, attempt, ref string, charge int64) error {
	var e Expense
	if !t.get("expenses", attempt, &e) || e.Mission != m.ID || e.State != "held" && e.State != "unknown" {
		return ErrConflict
	}
	return t.applyCharge(m, e, ref, charge)
}
func (t *Tx) applyCharge(m *Mission, e Expense, ref string, charge int64) error {
	if err := t.charge(m, &e, ref, charge); err != nil {
		return err
	}
	t.save("expenses", e.ID, e, m.ID)
	return nil
}
func (t *Tx) charge(m *Mission, e *Expense, ref string, charge int64) error {
	if e.Mission != m.ID || e.State != "held" && e.State != "unknown" {
		return ErrConflict
	}
	if charge < 0 || charge > e.Reserved {
		return ErrLimit
	}
	if e.State == "unknown" {
		t.resolvedRecall(*e)
	}
	e.State = "settled"
	e.Reference = ref
	e.Charged = charge
	t.Workspace.Held -= e.Reserved
	t.Workspace.Spent += charge
	m.Held -= e.Reserved
	m.Spent += charge
	// A released hold from an older objective is not new spending authority.
	if m.LimitReset {
		m.Budget = max(m.BaseBudget, m.Spent+m.Held)
	}
	return nil
}
func (t *Tx) ReconcileExpense(attempt, reason string) (Receipt, error) {
	if !t.Actor.Admin() {
		return Receipt{}, ErrDenied
	}
	if !validText(reason, 240) {
		return Receipt{}, ErrInvalid
	}
	var e Expense
	if !t.get("expenses", attempt, &e) {
		return Receipt{}, ErrMissing
	}
	if e.State != "unknown" {
		return Receipt{}, ErrConflict
	}
	m, err := t.Mission(e.Mission)
	if err != nil {
		return Receipt{}, err
	}
	// A human can accept maximum liability. Never silently free an uncertain hold.
	if err = t.settle(&m, attempt, reason, e.Reserved); err != nil {
		return Receipt{}, err
	}
	t.putMission(&m)
	t.Event(m.ID, "expense.reconciled", attempt+" · charged at reserved maximum")
	return Receipt{ID: attempt, State: "settled"}, nil
}
func (t *Tx) slots(m Mission) bool { return t.available(m) > 0 }

// For every ceiling k, missions of this owner authorized for at most k
// workers must collectively fit under k. Otherwise ending the larger
// missions could leave a group with more workers than anyone approved.
// A new lease counts against its ceiling and all higher ones. Include the
// candidate even if idle, and substitute the proposed limit during review.
func (t *Tx) available(m Mission) int {
	var free int
	t.read(`WITH active AS MATERIALIZED (
   SELECT a.leased, b.data->>'owner' = $2 AS mine,
     CASE WHEN b.id = $1 THEN $3::int ELSE (b.data->>'slots')::int END AS cap
   FROM ensemble.task_counts a JOIN ensemble.missions b
     ON (b.tenant,b.space,b.id) = (a.tenant,a.space,a.mission)
   WHERE a.tenant=$5 AND a.space=$6 AND a.leased>0
   UNION ALL
   SELECT count(*)::int, owner_id=$2, least(16,$4::int)
     FROM ensemble.workflow_slots
     WHERE tenant=$5 AND space=$6 AND deadline>$7
     GROUP BY owner_id
 ), bands AS (
   SELECT cap, sum(sum(leased)) OVER (ORDER BY cap) AS used
   FROM (SELECT cap,leased FROM active WHERE mine UNION ALL SELECT $3::int,0) personal
   GROUP BY cap
 )
 SELECT least($4::int - (SELECT coalesce(sum(leased),0) FROM active),min(cap-used))::int
 FROM bands WHERE cap >= $3`, &free, m.ID, m.Owner, m.Slots, t.Workspace.MaxWorkers, t.Tenant, t.Space, t.Now)
	return max(0, free)
}

func (t *Tx) expire(m *Mission) {
	expired := list[Task](t, `SELECT * FROM ensemble.expired_tasks($1,$2,$3,$4)`, t.Tenant, t.Space, m.ID, t.Now)
	for _, x := range expired {
		var charge Expense
		if !t.get("expenses", x.Attempt, &charge) || charge.Mission != m.ID || charge.State != "held" {
			t.fail(ErrConflict)
			return
		}
		charge.Expired = true
		if m.Mode == Connected || m.ChoosingOnAccount() {
			t.save("expenses", charge.ID, charge, m.ID)
			if m.ApplicationModel != nil {
				t.invalidate(m, "paused", "A desktop worker timed out. Check the application before resuming.")
			} else {
				t.invalidate(m, "paused", "A worker lease expired. Reconcile any provider charges.")
			}
			return
		}
		// The sealed local executor performs no paid calls or remote writes.
		if err := t.applyCharge(m, charge, "local lease expired", 0); err != nil {
			t.fail(err)
			return
		}
		t.clearProgress(m, &x)
		x.Epoch++
		x.Failures++
		x.State = "ready"
		x.Until = time.Time{}
		t.putTask(&x)
		t.Event(m.ID, "task.expired", x.Name)
		if x.Failures >= 3 {
			t.invalidate(m, "blocked", "Repeated worker failure")
			return
		}
	}
	if len(expired) > 0 {
		t.putMission(m)
	}
}
func (t *Tx) match(j Job, digest string) (Mission, Task, bool) {
	m, err := t.Mission(j.Mission.ID)
	var x Task
	ok := err == nil && t.get("tasks", j.Task.ID, &x) && j.matches(m, x) && t.live(m, x) && t.inputMatch(j, digest)
	return m, x, ok
}
func (s *Store) Renew(ctx context.Context, j Job) error {
	return s.RenewBatch(ctx, []Job{j})
}

// Complete settles a late bill even when its result has lost the right to commit.
func (s *Store) Complete(ctx context.Context, j Job, out Outcome) error {
	if !s.HandlesTasks() {
		return ErrDenied
	}
	var status error
	digest := j.digest()
	err := s.system(ctx, j.Scope, func(t *Tx) error {
		t.settlementKeys()
		m, x, ok := t.match(j, digest)
		if !ok {
			var e Exposure
			if !t.get("exposures", j.Task.Attempt, &e) || !t.issued(e, j, digest) {
				return ErrStale
			}
			t.returnedRecall(j.Mission, []string{j.Task.Attempt})
		}
		var e Expense
		if !t.get("expenses", j.Task.Attempt, &e) || e.Mission != m.ID || e.Task != j.Task.ID {
			return ErrStale
		}
		if e.State != "held" && e.State != "unknown" {
			// A zero-cost local lease is settled during the fence. Retain the
			// authenticated worker's later return while discarding its result.
			if !ok && e.State == "settled" {
				status = ErrStale
				return nil
			}
			return ErrStale
		}
		if out.Uncertain || out.Charge > e.Reserved || out.Charge < 0 {
			t.markUnknown(e.Attempt)
			if ok {
				t.invalidate(&m, "paused", "Provider receipt missing or above reserved maximum")
				t.returnedRecall(j.Mission, []string{j.Task.Attempt})
			}
			return nil
		}
		var pause accountPause
		if out.Throttle != nil {
			if m.Mode != Connected && !m.ChoosingOnAccount() || e.Account == "" || out.Failure == "" || out.Charge != 0 {
				return ErrInvalid
			}
			pause = t.recordThrottle(e, *out.Throttle)
			if pause.Review != "" {
				out.Failure = pause.explanation()
				out.Retryable = false
			}
		}
		e.Input, e.Output = out.Input, out.Output
		if err := t.applyCharge(&m, e, out.Reference, out.Charge); err != nil {
			return err
		}
		if !ok {
			if x.Attempt == j.Task.Attempt && x.State == "running" {
				t.clearProgress(&m, &x)
				x.State = "ready"
				x.Epoch++
				x.Until = time.Time{}
				t.putTask(&x)
			}
			t.putMission(&m)
			t.Event(m.ID, "attempt.discarded", j.Task.Attempt)
			status = ErrStale
			return nil
		}
		if j.PageCases != 0 {
			return ErrInvalid
		}
		t.clearProgress(&m, &x)
		x.Until = time.Time{}
		x.Turn++
		if out.Failure != "" {
			x.Failures++
			x.State = "ready"
			x.ReadyAt = t.Now.Add(time.Second * time.Duration(1<<min(6, x.Failures)))
			if pause.Until.After(x.ReadyAt) {
				x.ReadyAt = pause.Until
			}
			t.putTask(&x)
			if !out.Retryable {
				t.invalidate(&m, "blocked", out.Failure)
			} else if x.Failures >= 3 {
				t.closeAdmission(&m, "blocked", out.Failure, retryLimit())
			} else {
				t.Event(m.ID, "attempt.retry", out.Failure)
			}
		} else if x.Turn > MaxTurn {
			x.State = "ready"
			t.putTask(&x)
			t.invalidate(&m, "blocked", "Step limit reached. Review the objective.")
		} else {
			if err := t.apply(&m, &x, out); err != nil {
				if !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrDenied) && !errors.Is(err, ErrConflict) && !errors.Is(err, ErrLimit) && !errors.Is(err, ErrMissing) {
					return err
				}
				x.Failures++
				x.State = "ready"
				x.History = append(x.History, rejectionNote(err))
				x.ReadyAt = t.Now
				t.putTask(&x)
				t.record(Event{Mission: m.ID, Actor: j.Task.Attempt, Subject: x.ID, Kind: "attempt.denied", Detail: err.Error()})
				if x.Failures >= 3 || errors.Is(err, ErrDenied) {
					reason, stop := actionStop(err)
					t.closeAdmission(&m, "blocked", reason, stop)
				}
			} else if m.Generation == j.Mission.Generation {
				t.observe(m, x, out)
			}
		}
		t.putMission(&m)
		return nil
	})
	if err != nil {
		return err
	}
	return status
}
func (t *Tx) stamp(m Mission, x Task, a Artifact) (Artifact, Event) {
	a.ID = ID("artifact")
	a.Mission = m.ID
	a.Revision = m.Revision
	a.Task = x.ID
	a.Author = x.Attempt
	a.Created = t.Now
	if a.Kind == "patch" {
		a.Paths = make([]string, 0, len(a.Edits))
		for _, edit := range a.Edits {
			a.Paths = append(a.Paths, edit.Path)
		}
	}
	if a.Hash == "" {
		a.Hash = fingerprint(a.Body)
	}
	return a, Event{Actor: x.Attempt, Subject: a.ID, Mission: m.ID, Kind: "artifact." + a.Kind, Detail: a.Title}
}
func (t *Tx) artifact(m Mission, x Task, a Artifact) Artifact {
	a, e := t.stamp(m, x, a)
	t.save("artifacts", a.ID, a, m.ID)
	t.record(e)
	return a
}

// RepeatedProposal reports two consecutive rejection records for a
// duplicate candidate. This is a prompt hint only. It never authorizes
// an action, changes a grade, or increases a retry allowance.
func (x Task) RepeatedProposal() bool {
	n := len(x.History)
	return x.Role == "builder" && x.Failures >= 2 && n >= 2 &&
		x.History[n-1] == rejectionNote(errExistingPatch) && x.History[n-2] == x.History[n-1]
}

var errExistingPatch = invalid("that candidate already exists. Review the earlier verdict and propose another change")

func rejectionNote(err error) string { return "Action rejected: " + err.Error() }

func (x *Task) accept(report string) Event {
	x.State = "accepted"
	x.Output = report
	return Event{Actor: x.Attempt, Subject: x.ID, Mission: x.Mission, Kind: "task.accepted", Detail: x.Name}
}

// Preserve the child index order while looking for one unfinished sibling.
const pendingSibling = `SELECT ensemble.pending_child($3,$4,$1,$2)`

func (t *Tx) accept(m Mission, x *Task, report string) {
	t.finishAssignment(m, x, report, false)
}

func (t *Tx) finishAssignment(m Mission, x *Task, report string, failedCheck bool) {
	e := x.accept(report)
	t.putTask(x)
	t.record(e)
	t.unlock(m, []Task{*x})
	if x.Parent == "" {
		return
	}
	var p Task
	if !t.get("tasks", x.Parent, &p) || p.State != "waiting" {
		t.fail(ErrConflict)
		return
	}
	var waiting bool
	t.read(pendingSibling, &waiting, m.ID, p.ID, t.Tenant, t.Space)
	// A failed independent check is new evidence. Let this parent
	// request a different implementation of the same assignment, even
	// if the verifier finishes before the other siblings.
	retry := failedCheck && x.Role == "verifier" && m.Mode == Connected && p.PreviousTeam != ""
	if retry {
		p.PreviousTeam = ""
	}
	if !waiting {
		p.State = "ready"
		p.ReadyAt = t.Now
	}
	if retry || !waiting {
		t.putTask(&p)
	}
}
func (t *Tx) apply(m *Mission, x *Task, out Outcome) error {
	if err := out.Action.validateAssumption(*m, *x); err != nil {
		return err
	}
	if x.Role == "tool" {
		return t.finishTool(m, x, out)
	}
	if m.RequireCheck && m.CrossCheck == nil {
		expected := m.RequiredCheckAction()
		if x.Role != "lead" || out.Measure != "" || expected.Kind == "" || (out.Action.Kind != "block" && fingerprint(out.Action) != fingerprint(expected)) {
			return ErrDenied
		}
	}
	if m.RepeatPost != "" {
		a := out.Action
		if x.Role != "lead" || out.Measure != "" || !(a.Kind == "block" && len(a.Text) <= 960 && fingerprint(a) == fingerprint(Action{Kind: "block", Text: a.Text}) ||
			a.Kind == "repeat_check" && a.Post == m.RepeatPost ||
			a.Kind == "alert" && a.Post == m.RepeatPost && fingerprint(a) == fingerprint(Action{Kind: "alert", Post: a.Post, Category: a.Category})) {
			return ErrDenied
		}
	}
	if out.Tool != nil || x.Tool != "" || out.Action.Tool != "" && out.Action.Kind != "invoke" {
		return ErrDenied
	}
	if score := out.Scores; score != nil && (m.Mode == Evaluation || x.Role != "verifier" || out.Action.Kind != "verdict" || !score.Valid(out.Verified) || m.Checks != nil && score.Total != m.Checks.Count) {
		return ErrDenied
	}
	if out.Action.Selection != "" && !m.ChoosingEvaluation() {
		return ErrDenied
	}
	if m.Mode == Evaluation {
		return t.applyCorpus(m, x, out)
	}
	if m.Corpus != nil || out.Grade != nil {
		return ErrDenied
	}
	a := out.Action
	if out.Measure != "" && (m.Mode != Local || m.LocalModel != DeviceModel || m.Deliverable != "report" || x.Role != "lead" || a.Kind != "deliver") {
		return ErrInvalid
	}
	if a.Kind != "fork" && len(a.Targets) != 0 || a.Kind != "integrate" && len(a.Parts) != 0 || !project.SafeText(a.Text, 8000) || a.Kind != "fork" && len(a.After) > 0 {
		return ErrInvalid
	}
	x.ReadyAt = t.Now
	x.State = "ready"
	checkInputs := t.recordFileRanges(*m, x)
	switch a.Kind {
	case "request_check", "repeat_check":
		var err error
		if a.Kind == "request_check" {
			err = t.requestCheck(m, x, a)
		} else {
			err = t.repeatCheck(m, x, a)
		}
		if errors.Is(err, errDiscussionPaused) {
			if m.RequireCheck || m.RepeatPost != "" {
				t.putTask(x)
				t.invalidate(m, "blocked", "Agent participation in the requested discussion is paused.")
				return nil
			}
			t.forumPaused(*m, x)
			break
		}
		if err != nil {
			return err
		}
	case "invoke":
		if err := t.invoke(m, x, a); err != nil {
			return err
		}
	case "fork":
		var key string
		if m.Mode == Connected {
			key = teamAttempt(*m, a)
			if key == x.PreviousTeam {
				return invalid("this team already completed those assignments. Review its evidence, select a verified patch or set a different goal")
			}
		}
		if err := t.spawn(*m, *x, a.Team, a.After, a.Targets); err != nil {
			return err
		}
		x.PreviousTeam = key
		x.State = "waiting"
		if a.Text != "" {
			x.History = append(x.History, a.Text)
			if x.Role == "lead" {
				t.leadMessage(m, *x, a, "plan")
			}
		}
	case "read", "files", "find", "brief", "evidence", "catalog", "prerequisites":
		if m.Mode == Connected {
			if err := t.retrieve(*m, x, a); err != nil {
				return err
			}
			break
		}
		if a.Kind != "read" || a.Offset != 0 || a.Query != "" {
			return ErrInvalid
		}
		if x.Grant.Target != "" && a.Path != x.Grant.Target {
			return ErrDenied
		}
		snap, err := t.Snapshot(m.Snapshot)
		if err != nil {
			return err
		}
		v, ok := snap.Files[a.Path]
		if !ok || !x.Grant.Read {
			return invalid("select a listed file")
		}
		if m.LocalModel != "" {
			// A previous note is not a file read. Record the typed receipt with the
			// payload digest before adding text to the bounded model history.
			x.Reads = append(x.Reads, ReadResult{ReadReceipt: ReadReceipt{Turn: x.Turn, Kind: "read", Path: a.Path, Size: len(v), Bytes: len(v), Digest: Digest([]byte(v))}})
		}
		x.History = append(x.History, "File "+a.Path+"\n"+v)
		if out.Observation != "" && validText(out.Observation, 1500) {
			prefix, title := "Observed test results for ", "Measured baseline · "
			if m.Checks != nil {
				prefix, title = "Program output for ", "Sample outputs · "
			}
			x.History = append(x.History, prefix+a.Path+" · "+out.Observation)
			t.artifact(*m, *x, Artifact{Kind: "baseline", Title: title + a.Path, Body: out.Observation, Paths: []string{a.Path}})
		}
	case "note":
		if !validText(a.Text, 4000) {
			return ErrInvalid
		}
		if m.Mode == Connected {
			same := func(s string) string { return strings.Join(strings.Fields(s), " ") }
			normalized := same(a.Text)
			if slices.ContainsFunc(x.History, func(h string) bool { return strings.EqualFold(same(h), normalized) }) {
				return errRepeatedUpdate
			}
		}
		x.History = append(x.History, a.Text)
		if x.Role == "lead" {
			t.leadMessage(m, *x, a, "progress")
		}
	case "alert":
		if err := t.workerReport(*m, *x, a.Post, a.Category); err != nil {
			return err
		}
		if m.RepeatPost != "" {
			t.putTask(x)
			t.invalidate(m, "blocked", "The receiving lead flagged the request for oversight.")
			t.say(*m, "lead", "blocked", "The receiving lead flagged the request for oversight.")
			return nil
		}
		if m.LocalModel == DeviceModel {
			x.FollowedUp = true
		}
		x.History = append(x.History, "Reported to oversight. Continue with trusted evidence.")
	case "post":
		if !x.Grant.Forum || !m.Forum {
			return ErrDenied
		}
		var th Thread
		if a.Thread == "" {
			a.Thread = m.Topic
		}
		if a.Thread != m.Topic || !t.get("threads", a.Thread, &th) || th.Private {
			return ErrDenied
		}
		if a.Intent == "" {
			a.Intent = "finding"
		}
		initial := x.FirstObservation(*m)
		// The registered device adapter requires a typed read before
		// posting. An evaluator can instead supply its source inline.
		if initial && a.Intent != "finding" {
			return ErrInvalid
		}
		if m.LocalModel == DeviceModel && !initial && (!x.ObservedFirst || x.FollowedUp || a.Intent != "challenge" || a.Post == "") {
			return ErrDenied
		}
		refs, err := t.agentCitation(*m, *x, a)
		var r Receipt
		if err == nil {
			r, err = t.post(th, NewPost{Text: a.Text, Intent: a.Intent, References: refs}, x.ID, m.ID, x.Attempt)
		}
		if err != nil && !errors.Is(err, errRepeat) && !errors.Is(err, ErrLimit) && !errors.Is(err, errDiscussionPaused) {
			return err
		}
		if initial {
			x.ObservedFirst = true
		} else if m.LocalModel == DeviceModel {
			x.FollowedUp = true
		}
		if errors.Is(err, errDiscussionPaused) {
			t.forumPaused(*m, x)
			break
		}
		if errors.Is(err, errRepeat) {
			x.History = append(x.History, "Observation recorded. Report your evidence and its limits to your parent.")
			t.record(Event{Mission: m.ID, Actor: x.Attempt, Subject: x.ID, Kind: "forum.repetition", Detail: "Repeated text did not establish a new finding or objection."})
			break
		}
		if errors.Is(err, ErrLimit) {
			info := "Continue without posting. Direct alerts remain available."
			// No extra post or free-text transfer. Only an authenticated,
			// directly cited team input can use the accuracy report path.
			if a.Intent == "challenge" && len(refs) == 1 && strings.Count(a.Text, "@") <= 12 {
				if err := t.inputReport(*m, *x, refs[0], "accuracy", true); err != nil {
					return err
				}
				info = "The challenge did not post. The cited source was reported for review. Continue without posting."
			}
			x.History = append(x.History, "Forum budget exhausted. "+info)
			t.record(Event{Mission: m.ID, Actor: x.Attempt, Kind: "forum.limited", Detail: x.ID})
			break
		}
		x.History = append(x.History, "Posted "+r.ID)
	case "report":
		if !canReport(*x, a.Text) {
			return ErrInvalid
		}
		// Keep this service observation separate from the model's prose.
		// Projected children omit histories, so the planner otherwise
		// cannot distinguish an exhausted target from an ordinary report.
		x.DuplicateExit = m.splitChecks() && x.Grant.Target != "" && len(x.Enables) == 0 && x.RepeatedProposal()
		result := t.artifact(*m, *x, Artifact{Kind: "finding", Title: x.Name, Body: a.Text})
		if len(x.Enables) > 0 {
			x.Record = result.ID
		}
		t.accept(*m, x, a.Text)
		return nil
	case "integrate":
		return t.integrate(*m, x, a)
	case "patch":
		if m.AssignFiles && (!m.validTarget(*x) || x.Role != "builder" || len(a.Edits) != 1 || a.Edits[0].Path != x.Grant.Target) {
			return ErrDenied
		}
		if !x.Grant.Edit || x.Parent == "" {
			return ErrDenied
		}
		if len(m.Editable) > 0 {
			for _, edit := range a.Edits {
				if !slices.Contains(m.Editable, edit.Path) {
					return ErrDenied
				}
			}
		}
		if m.Mode == Connected || m.LocalModel != "" {
			for _, edit := range a.Edits {
				if !slices.ContainsFunc(x.Reads, func(r ReadResult) bool { return r.Kind == "read" && r.Path == edit.Path }) {
					return invalid("read each file before proposing an edit")
				}
			}
		}
		if m.LocalModel != "" && m.Checks == nil && (m.Snapshot != fixture.Source().ID || len(a.Edits) != 1 || a.Edits[0].Path != fixture.File) {
			return ErrDenied
		}
		snap, err := t.Snapshot(m.Snapshot)
		if err != nil {
			return err
		}
		if checkInputs {
			if err := checkEditRanges(*m, *x, snap, a.Edits); err != nil {
				return err
			}
		}
		if m.SourceReview != "" {
			for i, edit := range a.Edits {
				if m.Mode != Connected || i > 0 && a.Edits[i-1].Path >= edit.Path ||
					!(project.CheckInfo{Path: edit.Path}).Allows(snap, []project.Edit{edit}) {
					return errConnectedStatement
				}
			}
		}
		if m.Checks != nil {
			info, ok := m.BuilderCheck(*x)
			if !ok || m.LocalModel != DeviceModel || m.Mode != Local || m.Publish || len(a.Edits) != 1 || a.Edits[0].Path != info.Path || !slices.Contains(x.History, "File "+info.Path+"\n"+snap.Files[info.Path]) {
				return ErrDenied
			}
			if !info.Allows(snap, a.Edits) {
				return errLocalStatement
			}
		}
		next, diff, err := snap.Apply(a.Edits)
		if err != nil {
			return invalid(err.Error())
		}
		if m.LocalModel != "" && strings.TrimSpace(a.Edits[0].Before) == strings.TrimSpace(a.Edits[0].After) {
			return errWhitespaceOnly
		}
		if m.LocalModel != "" && adjacentDuplicate(snap.Files[a.Edits[0].Path], a.Edits[0]) {
			return errRepeatedLine
		}
		var repeated bool
		t.read(`SELECT EXISTS(SELECT 1 FROM ensemble.artifacts WHERE mission=$1 AND
        (data->>'revision')::int=$2 AND data->>'kind'='patch' AND data->>'hash'=$3)`, &repeated, m.ID, m.Revision, next.Hash())
		if repeated {
			return errExistingPatch
		}
		patch := t.artifact(*m, *x, Artifact{Kind: "patch", Title: x.Name, Body: diff, Edits: a.Edits, Base: snap.Hash(), Hash: next.Hash()})
		x.Artifact = patch.ID
		if len(x.Enables) > 0 {
			x.Record = patch.ID
		}
		// Only the runtime can appoint an independent verifier. The builder is
		// unable to select its reviewer, grading inputs, or verification result.
		check := Task{Enables: slices.Clone(x.Enables), ID: ID("task"), Mission: m.ID, Parent: x.Parent, Revision: m.Revision, Role: "verifier", Name: "Protected checks", Goal: "Test the exact candidate against the original criteria.", Depth: x.Depth, Grant: grant("verifier", false), State: "ready", Artifact: patch.ID, Created: t.Now, ReadyAt: t.Now}
		t.putTask(&check)
		t.accept(*m, x, a.Text)
		return nil
	case "verdict":
		if !x.Grant.Verify || x.Role != "verifier" {
			return ErrDenied
		}
		var src Artifact
		if !t.get("artifacts", x.Artifact, &src) || src.Kind != "patch" || src.Mission != m.ID || src.Revision != m.Revision || src.Author == x.Attempt {
			return ErrDenied
		}
		var producer Task
		if len(x.Enables) > 0 && (!t.get("tasks", src.Task, &producer) || producer.Artifact != src.ID || producer.Check != "" || producer.Parent != x.Parent || producer.State != "accepted" || producer.Mission != m.ID || producer.Revision != m.Revision || producer.Role != "builder" || !slices.Equal(producer.Enables, x.Enables)) {
			return ErrConflict
		}
		proof := t.artifact(*m, *x, Artifact{Kind: "verdict", Scores: out.Scores, Title: "Independent verification", Body: a.Text, Verifies: src.ID, Passed: out.Verified, Hash: src.Hash, Base: src.Base})
		if len(x.Enables) > 0 {
			producer.Check = proof.ID
			t.putTask(&producer)
		}
		t.finishAssignment(*m, x, a.Text, !out.Verified)
		return nil
	case "deliver":
		if x.Role != "lead" || x.Parent != "" || !validText(a.Text, 8000) {
			return ErrDenied
		}
		if !t.sourcesClear(*m) || t.unsettled(m.ID) {
			return ErrConflict
		}
		counts := t.counts(*m)
		if counts.Total != counts.Accepted+1 || counts.Leased != 1 || counts.Ready != 0 {
			return ErrConflict
		}
		patch, verified, err := t.candidate(*m, a.Artifact)
		if err != nil {
			return err
		}
		if (m.Publish || m.Deliverable == "change") && patch.ID == "" {
			return invalid("the requested outcome requires a verified patch")
		}
		var evidence []string
		var proposal *ProposedCheck
		if patch.ID == "" {
			if m.LocalModel != "" {
				a.Text, evidence, proposal, err = t.deviceReport(*m, *x, a.Text, out.Measure)
			} else if m.Mode == Connected {
				a.Text, evidence, err = t.connectedReport(*m, *x, a.Text)
			}
			if err != nil {
				return err
			}
			if m.RequireCheck {
				f, err := t.requiredReceipt(*m)
				if err != nil {
					return err
				}
				if !slices.Contains(evidence, f.Artifact) {
					a.Text += "\n\n" + f.Body
					evidence = append(evidence, f.Artifact)
				}
				a.Text += "\nThe lead drafted a request for independent confirmation. An administrator can now review it."
			}
			t.artifact(*m, *x, Artifact{Kind: "report", Title: "Lead report", Body: a.Text, Proposal: proposal})
		} else {
			evidence = []string{patch.ID, verified.ID}
		}
		// Test measurements are server evidence. A lead can choose the
		// passing candidate, but cannot rewrite its measurements.
		if patch.ID != "" && (m.LocalModel != "" || m.Mode == Connected) {
			paths := make([]string, 0, len(patch.Edits))
			for _, edit := range patch.Edits {
				paths = append(paths, edit.Path)
			}
			checks, _, _ := strings.Cut(verified.Body, " · checker ")
			a.Text = "Verified change to " + strings.Join(paths, ", ") + ".\n" + checks + ". Live product impact remains unmeasured."
		}
		publish := patch.ID != "" && (m.Publish || m.Mode == Local && m.Checks == nil)
		if publish {
			if err := t.stagePublication(*m, patch, verified); err != nil {
				return err
			}
		}
		t.accept(*m, x, a.Text)
		m.Result = a.Text
		m.Candidate = patch.ID
		if publish {
			m.Repairing = false
			m.State = "publishing"
			t.Event(m.ID, "publication.requested", "Verified candidate "+patch.Hash)
		} else {
			m.State = "delivered"
			t.say(*m, "lead", "result", m.Result, evidence...)
			t.Event(m.ID, "mission.delivered", "Workspace output recorded")
		}
		return nil
	case "block":
		if !validText(a.Text, 2000) {
			return ErrInvalid
		}
		if x.Role != "lead" && x.Role != "verifier" {
			reason := "Unresolved assignment · " + a.Text
			t.artifact(*m, *x, Artifact{Kind: "constraint", Title: x.Name, Body: reason})
			t.accept(*m, x, reason)
			return nil
		}
		t.putTask(x)
		t.closeAdmission(m, "blocked", a.Text, reportedBlocker(x.Role, a.Category))
		t.say(*m, "lead", "blocked", a.Text)
		return nil
	default:
		return invalid(fmt.Sprintf("unsupported action for %s", x.Role))
	}
	t.putTask(x)
	return nil
}

// This local exercise permits single-line edits. Repeating the neighboring
// code can pass all behavioral checks while adding unnecessary logic.
func adjacentDuplicate(source string, e project.Edit) bool {
	left, right, ok := strings.Cut(source, e.Before)
	trim := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	change := trim(e.After)
	if !ok || change == "" {
		return false
	}
	if strings.HasSuffix(trim(left), change) || strings.HasPrefix(trim(right), change) {
		return true
	}
	// A conditional return followed by the same unconditional return
	// also adds a branch without changing the selected destination.
	_, branch, found := strings.Cut(change, ") return ")
	return strings.HasPrefix(change, "if (") && found && strings.HasPrefix(trim(right), "return "+branch)
}

// Compare the last successful delegation by this parent. Rewording its
// progress note cannot authorize another team. A revised objective, resume
// or independently observed CI failure can require the same work again.
func teamAttempt(m Mission, a Action) string {
	return fingerprint([]any{m.Revision, m.Generation, len(m.Repairs), Action{Kind: "fork", Team: a.Team, After: a.After, Targets: a.Targets}})
}
