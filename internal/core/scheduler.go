package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/eoisa/isa-harness/internal/project"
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

func (t *Tx) live(m Mission, task Task) bool {
	if t.Workspace.Frozen || task.State != "running" || !t.Now.Before(task.Until) || task.Revision != m.Revision || !t.Now.Before(m.Expires) || m.State != "running" || !t.sourcesClear(m) {
		return false
	}
	if !t.ownerAuthorized(m) {
		return false
	}
	return t.ancestors(m, task)
}
func (t *Tx) ancestors(m Mission, task Task) bool {
	for i := 0; i <= MaxDepth; i++ {
		if task.Parent == "" {
			return task.Role == "lead" && task.Depth == 1
		}
		var parent Task
		if !t.get("tasks", task.Parent, &parent) || parent.Mission != m.ID || parent.State != "waiting" || parent.Revision != m.Revision || parent.Depth+1 != task.Depth {
			return false
		}
		if task.Role != "verifier" && !slices.Contains(parent.Grant.Delegate, task.Role) {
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
	}
	t.save("expenses", e.ID, e, e.Mission)
}
func (t *Tx) unsettled(id string) bool {
	var yes bool
	t.read(`SELECT EXISTS(SELECT 1 FROM isa.expenses WHERE mission=$1 AND data->>'state'='unknown')
   OR EXISTS(SELECT 1 FROM isa.effects WHERE mission=$1 AND data->>'state' IN ('dispatching','unknown'))`, &yes, id)
	return yes
}
func (t *Tx) settle(m *Mission, attempt, ref string, charge int64) error {
	var e Expense
	if !t.get("expenses", attempt, &e) || e.Mission != m.ID || e.State != "held" && e.State != "unknown" {
		return ErrConflict
	}
	if charge < 0 || charge > e.Reserved {
		return ErrLimit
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
	t.save("expenses", attempt, e, m.ID)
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
func (t *Tx) slots(m Mission) bool {
	var used struct {
		All   int `json:"all"`
		Owner int `json:"owner"`
		Mine  int `json:"mine"`
		Limit int `json:"limit"`
	}
	t.read(`SELECT jsonb_build_object('all',coalesce(sum(a.leased),0),'mine',coalesce(sum(a.leased) FILTER(WHERE a.mission=$1),0),
   'owner',coalesce(sum(a.leased) FILTER(WHERE b.data->>'owner'=$2),0),
   'limit',coalesce(max((b.data->>'slots')::int) FILTER(WHERE b.data->>'owner'=$2),0))
   FROM isa.task_counts a JOIN isa.missions b ON b.tenant=a.tenant AND b.space=a.space AND a.mission=b.id
   WHERE a.leased>0`, &used, m.ID, m.Owner)
	return used.All < t.Workspace.MaxWorkers && used.Mine < m.Slots && used.Owner < max(used.Limit, m.Slots)
}
func (t *Tx) expire(m *Mission) {
	expired := list[Task](t, `SELECT data FROM isa.tasks WHERE mission=$1 AND data->>'state'='running'
 AND lease_end<=$2 ORDER BY lease_end LIMIT 8`, m.ID, t.Now)
	for _, x := range expired {
		if m.Mode == Connected {
			t.invalidate(m, "paused", "A worker lease expired. Reconcile any provider charges.")
			return
		}
		// The sealed local executor performs no paid calls or remote writes.
		if err := t.settle(m, x.Attempt, "local lease expired", 0); err != nil {
			t.fail(err)
			return
		}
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
func (s *Store) Claim(ctx context.Context, scope Scope, pricing Pricing) (Job, error) {
	var j Job
	err := s.system(ctx, scope, func(t *Tx) error {
		if t.Workspace.Frozen {
			return nil
		}
		for _, m := range list[Mission](t, `SELECT data FROM isa.missions WHERE data->>'state'='running'
    ORDER BY (data->>'updated')::timestamptz,id`) {
			if !t.ownerAuthorized(m) || !t.Now.Before(m.Expires) || !t.sourcesClear(m) {
				t.invalidate(&m, "paused", "Authority, time or source eligibility changed")
				continue
			}
			t.expire(&m)
			if m.State != "running" || !t.slots(m) {
				continue
			}
			var x Task
			if !t.read(`SELECT data FROM isa.tasks WHERE mission=$1 AND data->>'state'='ready'
     AND (data->>'revision')::int=$2 AND ready_at<=$3
     ORDER BY (data->>'role'='verifier') DESC,ready_at,id LIMIT 1`, &x, m.ID, m.Revision, t.Now) {
				continue
			}
			if !t.ancestors(m, x) {
				t.invalidate(&m, "blocked", "Delegation chain changed")
				continue
			}
			quote, err := pricing(scope, m, x)
			if err != nil || quote.MaxCost < 0 || !validText(quote.Provider, 140) {
				t.invalidate(&m, "blocked", "No eligible model or tool route for "+x.Name)
				continue
			}
			if quote.MaxCost > m.Budget-m.Held-m.Spent || quote.MaxCost > t.Workspace.Budget-t.Workspace.Held-t.Workspace.Spent {
				if m.Held == 0 {
					t.invalidate(&m, "blocked", "Insufficient capacity for the next cost reservation")
				}
				continue
			}
			if !t.withinRate(quote) {
				x.ReadyAt = t.Now.Add(2 * time.Second)
				t.putTask(&x)
				continue
			}
			x.State = "running"
			x.Epoch++
			x.Attempt = ID("attempt")
			x.Until = t.Now.Add(Lease)
			x.Provider = quote.Provider
			m.Held += quote.MaxCost
			t.Workspace.Held += quote.MaxCost
			e := Expense{Account: quote.Account, Tokens: quote.Tokens, ID: x.Attempt, Attempt: x.Attempt, Task: x.ID, Mission: m.ID, State: "held", Provider: x.Provider, Reserved: quote.MaxCost, At: t.Now}
			t.save("expenses", e.ID, e, m.ID)
			posts := t.expose(&m, x)
			t.putTask(&x)
			t.putMission(&m)
			t.record(Event{Actor: x.Attempt, Kind: "task.started", Mission: m.ID, Subject: x.ID, Detail: x.Name + " · " + x.Provider})
			snapshot, err := t.Snapshot(m.Snapshot)
			if err != nil {
				return err
			}
			j = Job{Scope: scope, Mission: m, Task: x, Reservation: quote.MaxCost, Snapshot: snapshot, Posts: posts}
			if x.Role != "verifier" && x.Role != "reviewer" {
				j.Children = list[Task](t, `SELECT data-'history' FROM isa.tasks WHERE mission=$1 AND data->>'parent'=$2 AND (data->>'revision')::int=$3 ORDER BY id`, m.ID, x.ID, m.Revision)
				for _, message := range t.messages(m.ID) {
					if message.Revision == m.Revision && message.Kind != "question" && message.Kind != "answer" {
						j.Messages = append(j.Messages, message)
					}
				}
			}
			for _, artifact := range t.artifacts(m.ID) {
				if x.Role != "reviewer" && artifact.Revision == m.Revision && (x.Role != "verifier" || artifact.ID == x.Artifact) {
					j.Artifacts = append(j.Artifacts, artifact)
				}
			}
			t.recordInputs(j)
			return nil
		}
		return nil
	})
	if err == nil && j.Task.ID == "" {
		err = ErrIdle
	}
	return j, err
}
func (t *Tx) match(j Job) (Mission, Task, bool) {
	m, err := t.Mission(j.Mission.ID)
	var x Task
	ok := err == nil && t.get("tasks", j.Task.ID, &x) && x.Mission == m.ID && x.Attempt == j.Task.Attempt && x.Epoch == j.Task.Epoch && m.Generation == j.Mission.Generation && t.live(m, x) && t.inputMatch(j)
	return m, x, ok
}
func (s *Store) Renew(ctx context.Context, j Job) error {
	return s.system(ctx, j.Scope, func(t *Tx) error {
		_, x, ok := t.match(j)
		if !ok {
			return ErrStale
		}
		x.Until = t.Now.Add(Lease)
		t.putTask(&x)
		return nil
	})
}

// Complete settles a late bill even when its result has lost the right to commit.
func (s *Store) Complete(ctx context.Context, j Job, out Outcome) error {
	var status error
	err := s.system(ctx, j.Scope, func(t *Tx) error {
		m, x, ok := t.match(j)
		if !ok {
			var e Exposure
			if !t.get("exposures", j.Task.Attempt, &e) || e.InputDigest != fingerprint(j) {
				return ErrStale
			}
		}
		var e Expense
		if !t.get("expenses", j.Task.Attempt, &e) || e.Mission != m.ID || e.Task != j.Task.ID || e.State == "settled" {
			return ErrStale
		}
		if out.Uncertain || out.Charge > e.Reserved || out.Charge < 0 {
			t.markUnknown(e.Attempt)
			if ok {
				t.invalidate(&m, "paused", "Provider receipt missing or above reserved maximum")
			}
			return nil
		}
		e.Input, e.Output = out.Input, out.Output
		t.save("expenses", e.ID, e, m.ID)
		if err := t.settle(&m, j.Task.Attempt, out.Reference, out.Charge); err != nil {
			return err
		}
		if !ok {
			if x.Attempt == j.Task.Attempt && x.State == "running" {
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
		x.Until = time.Time{}
		x.Turn++
		if out.Failure != "" {
			x.Failures++
			x.State = "ready"
			x.ReadyAt = t.Now.Add(time.Second * time.Duration(1<<min(6, x.Failures)))
			t.putTask(&x)
			if !out.Retryable || x.Failures >= 3 {
				t.invalidate(&m, "blocked", out.Failure)
			} else {
				t.Event(m.ID, "attempt.retry", out.Failure)
			}
		} else if x.Turn > MaxTurn {
			x.State = "ready"
			t.putTask(&x)
			t.invalidate(&m, "blocked", "Step limit reached. Review the objective.")
		} else {
			if err := t.apply(&m, &x, out); err != nil {
				if !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrDenied) && !errors.Is(err, ErrConflict) && !errors.Is(err, ErrLimit) {
					return err
				}
				x.Failures++
				x.State = "ready"
				x.History = append(x.History, "Action rejected: "+err.Error())
				x.ReadyAt = t.Now
				t.putTask(&x)
				t.record(Event{Mission: m.ID, Actor: j.Task.Attempt, Subject: x.ID, Kind: "attempt.denied", Detail: err.Error()})
				if x.Failures >= 3 || errors.Is(err, ErrDenied) {
					t.invalidate(&m, "blocked", "Worker requested an invalid or unauthorized action")
				}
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
func (t *Tx) artifact(m Mission, x Task, a Artifact) Artifact {
	a.ID = ID("artifact")
	a.Mission = m.ID
	a.Revision = m.Revision
	a.Task = x.ID
	a.Author = x.Attempt
	a.Created = t.Now
	if a.Hash == "" {
		a.Hash = fingerprint(a.Body)
	}
	t.save("artifacts", a.ID, a, m.ID)
	t.record(Event{Actor: x.Attempt, Subject: a.ID, Mission: m.ID, Kind: "artifact." + a.Kind, Detail: a.Title})
	return a
}
func (t *Tx) accept(m Mission, x *Task, report string) {
	x.State = "accepted"
	x.Output = report
	t.putTask(x)
	t.record(Event{Actor: x.Attempt, Subject: x.ID, Mission: m.ID, Kind: "task.accepted", Detail: x.Name})
	if x.Parent == "" {
		return
	}
	var p Task
	if !t.get("tasks", x.Parent, &p) || p.State != "waiting" {
		t.fail(ErrConflict)
		return
	}
	var waiting bool
	t.read(`SELECT EXISTS(SELECT 1 FROM isa.tasks WHERE mission=$1 AND data->>'parent'=$2 AND data->>'state'<>'accepted')`, &waiting, m.ID, p.ID)
	if !waiting {
		p.State = "ready"
		p.ReadyAt = t.Now
		t.putTask(&p)
	}
}
func (t *Tx) apply(m *Mission, x *Task, out Outcome) error {
	a := out.Action
	if !project.SafeText(a.Text, 8000) {
		return ErrInvalid
	}
	x.ReadyAt = t.Now
	x.State = "ready"
	switch a.Kind {
	case "fork":
		if !x.Grant.Plan {
			return ErrDenied
		}
		if len(a.Team) == 0 || len(a.Team) > 40 || x.Depth >= MaxDepth {
			return ErrInvalid
		}
		names := map[string]bool{}
		for _, c := range a.Team {
			if !slices.Contains(x.Grant.Delegate, c.Role) {
				return ErrDenied
			}
			if !validText(c.Goal, 5000) || !validText(c.Name, 96) || names[c.Name] {
				return ErrInvalid
			}
			names[c.Name] = true
		}
		for _, c := range a.Team {
			if _, err := t.spawn(*m, *x, c); err != nil {
				return err
			}
		}
		x.State = "waiting"
		if a.Text != "" {
			x.History = append(x.History, a.Text)
			if x.Role == "lead" {
				t.say(*m, "lead", "plan", a.Text)
			}
		}
	case "read":
		snap, err := t.Snapshot(m.Snapshot)
		if err != nil {
			return err
		}
		v, ok := snap.Files[a.Path]
		if !ok || !x.Grant.Read {
			return invalid("select a listed file")
		}
		x.History = append(x.History, "File "+a.Path+"\n"+v)
	case "note":
		if !validText(a.Text, 4000) {
			return ErrInvalid
		}
		x.History = append(x.History, a.Text)
		if x.Role == "lead" {
			t.say(*m, "lead", "progress", a.Text)
		}
	case "alert":
		if err := t.workerReport(*m, *x, a.Post, a.Category); err != nil {
			return err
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
		r, err := t.post(th, NewPost{Text: a.Text, Intent: a.Intent}, x.ID, m.ID, x.Attempt)
		if errors.Is(err, ErrLimit) {
			x.History = append(x.History, "Forum budget exhausted. Continue without posting. Direct alerts remain available.")
			t.record(Event{Mission: m.ID, Actor: x.Attempt, Kind: "forum.limited", Detail: x.ID})
			break
		}
		if err != nil {
			return err
		}
		x.History = append(x.History, "Posted "+r.ID)
	case "report":
		if x.Role == "lead" || x.Role == "verifier" || !validText(a.Text, 8000) {
			return ErrInvalid
		}
		t.artifact(*m, *x, Artifact{Kind: "finding", Title: x.Name, Body: a.Text})
		t.accept(*m, x, a.Text)
		return nil
	case "patch":
		if !x.Grant.Edit || x.Parent == "" {
			return ErrDenied
		}
		snap, err := t.Snapshot(m.Snapshot)
		if err != nil {
			return err
		}
		next, diff, err := snap.Apply(a.Edits)
		if err != nil {
			return invalid(err.Error())
		}
		patch := t.artifact(*m, *x, Artifact{Kind: "patch", Title: x.Name, Body: diff, Edits: a.Edits, Base: snap.Hash(), Hash: next.Hash()})
		x.Artifact = patch.ID
		// Only the runtime can appoint an independent verifier. The builder is
		// unable to select its reviewer, grading inputs, or verification result.
		check := Task{ID: ID("task"), Mission: m.ID, Parent: x.Parent, Revision: m.Revision, Role: "verifier", Name: "Protected checks", Goal: "Test the exact candidate against the original criteria.", Depth: x.Depth, Grant: grant("verifier", false), State: "ready", Artifact: patch.ID, Created: t.Now, ReadyAt: t.Now}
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
		t.artifact(*m, *x, Artifact{Kind: "verdict", Title: "Independent verification", Body: a.Text, Verifies: src.ID, Passed: out.Verified, Hash: src.Hash, Base: src.Base})
		t.accept(*m, x, a.Text)
		return nil
	case "deliver":
		if x.Role != "lead" || x.Parent != "" || !validText(a.Text, 8000) {
			return ErrDenied
		}
		if !t.sourcesClear(*m) || t.unsettled(m.ID) {
			return ErrConflict
		}
		var open int
		t.read("SELECT count(*) FROM isa.tasks WHERE mission=$1 AND id<>$2 AND data->>'state' NOT IN ('accepted','cancelled')", &open, m.ID, x.ID)
		if open != 0 {
			return ErrConflict
		}
		var verified, patch Artifact
		for _, v := range t.artifacts(m.ID) {
			if v.Revision != m.Revision {
				continue
			}
			if v.Kind == "patch" && (v.ID == a.Artifact || a.Artifact == "") {
				patch = v
			}
			if v.Kind == "verdict" && v.Passed && v.Verifies == patch.ID && v.Hash == patch.Hash && v.Base == patch.Base {
				verified = v
			}
		}
		if a.Artifact != "" && patch.ID == "" {
			return invalid("select a patch from this revision")
		}
		if patch.ID != "" && (verified.ID == "" || verified.Verifies != patch.ID) {
			return invalid("a passing independent verdict is required")
		}
		if m.Publish && patch.ID == "" {
			return invalid("publication needs an approved patch")
		}
		if patch.ID == "" {
			t.artifact(*m, *x, Artifact{Kind: "report", Title: "Lead report", Body: a.Text})
		}
		t.accept(*m, x, a.Text)
		m.Result = a.Text
		if patch.ID != "" && (m.Publish || m.Mode == Local) {
			m.State = "publishing"
			for _, target := range []string{"1-branch", "2-pull-request", "3-checks", "4-issue"} {
				e := Effect{ID: ID("effect"), Target: target, Mission: m.ID, Revision: m.Revision, Artifact: patch.ID, Verdict: verified.ID, State: "pending"}
				t.save("effects", e.ID, e, m.ID)
			}
			t.Event(m.ID, "publication.requested", "Verified candidate "+patch.Hash)
		} else {
			m.State = "delivered"
			t.say(*m, "lead", "result", m.Result)
			t.Event(m.ID, "mission.delivered", "Workspace output recorded")
		}
		return nil
	case "block":
		if !validText(a.Text, 2000) {
			return ErrInvalid
		}
		t.putTask(x)
		t.invalidate(m, "blocked", a.Text)
		t.say(*m, "lead", "blocked", a.Text)
		return nil
	default:
		return invalid(fmt.Sprintf("unsupported action for %s", x.Role))
	}
	t.putTask(x)
	return nil
}

// Rate limits share the workspace lock with cost and lease admission. Keep
// worst-case token reservations in the rolling minute even after a call settles.
func (t *Tx) withinRate(q Quote) bool {
	if q.Account == "" {
		return true
	}
	var ok bool
	t.read(`WITH complete AS (
    SELECT coalesce(sum(requests),0) AS r,coalesce(sum(tokens),0) AS t
    FROM isa.account_seconds WHERE account=$1 AND bucket>date_trunc('second',$2::timestamptz)
 ), edge AS (
    SELECT count(*) AS r,coalesce(sum((data->>'tokens')::bigint),0) AS t
    FROM isa.expenses WHERE data->>'account'=$1 AND reserved_at>$2
      AND reserved_at<date_trunc('second',$2::timestamptz)+interval '1 second'
 )
 SELECT complete.r+edge.r<$3::bigint AND complete.t+edge.t<=$4::bigint
   AND coalesce((SELECT active FROM isa.account_load WHERE account=$1),0)<$5::bigint
 FROM complete,edge`, &ok, q.Account, t.Now.Add(-time.Minute), q.RequestsPerMinute, q.TokensPerMinute-q.Tokens, q.Concurrent)
	return ok
}
