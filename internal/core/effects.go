package core

import (
	"context"
	"errors"
	"time"

	"github.com/eoisa/ensemble/internal/project"
)

type Dispatch struct {
	Previous  *Artifact `json:",omitempty"`
	Executor  string
	Scope     Scope
	Mission   Mission
	Effect    Effect
	Candidate Artifact
	Verdict   Artifact
	Snapshot  project.Snapshot
	Steps     []Effect
	Reconcile bool
}
type Result struct {
	Holdout      *HoldoutReceipt `json:",omitempty"`
	FailedChecks []CheckFailure
	Reference    string
	Head         string
	Detail       string
	Unknown      bool
	Failed       bool
	Pending      bool
}

func (t *Tx) validEffect(m Mission, e Effect) (Artifact, Artifact, bool) {
	var a, v Artifact
	ok := !t.Workspace.Frozen && !m.Repairing && e.Round == len(m.Repairs) && e.Mission == m.ID && e.Revision == m.Revision &&
		t.get("artifacts", e.Artifact, &a) && t.get("artifacts", e.Verdict, &v) &&
		a.Mission == m.ID && v.Mission == m.ID && a.Revision == m.Revision && v.Revision == m.Revision &&
		a.Kind == "patch" && v.Kind == "verdict" && v.Passed && a.Author != v.Author &&
		v.Verifies == a.ID && v.Hash == a.Hash && v.Base == a.Base &&
		(m.Mode == Local || m.Publish) && (m.Candidate == "" || m.Candidate == a.ID) && m.Withheld < m.Revision && t.sourcesClear(m) && t.Now.Before(m.Expires) && !t.openIncident(m.ID)
	return a, v, ok && t.ownerAuthorized(m)
}

const publishingExists = "SELECT EXISTS(SELECT 1 FROM ensemble.missions WHERE data->>'state'='publishing')"
const publishingMissions = "SELECT data FROM ensemble.missions WHERE data->>'state'='publishing' ORDER BY data->>'updated'"

func (s *Store) NextEffect(ctx context.Context, scope Scope) (Dispatch, error) {
	if !s.HandlesPublication() {
		return Dispatch{}, ErrDenied
	}
	var d Dispatch
	// An empty publication queue is the common case during dispatch.
	// A negative snapshot can miss a newly queued effect for at most a
	// poll. A positive snapshot never authorizes or reserves a write.
	var pending bool
	err := s.run(ctx, Principal{Scope: scope}, txRead, func(t *Tx) error {
		if !t.Workspace.Frozen {
			t.read(publishingExists, &pending)
		}
		return t.failure
	})
	if err != nil {
		return d, err
	}
	if !pending {
		return d, ErrIdle
	}
	err = s.system(ctx, scope, func(t *Tx) error {
		if t.Workspace.Frozen {
			return nil
		}
		for _, m := range list[Mission](t, publishingMissions) {
			steps := t.effects(m.ID)
			for _, e := range steps {
				if e.State == "confirmed" {
					continue
				}
				if t.Now.Before(e.Until) {
					break
				}
				a, v, ok := t.validEffect(m, e)
				if !ok {
					state := "partial"
					if m.CheckOnly != "" {
						state = "paused"
					}
					t.invalidate(&m, state, "Publication eligibility changed")
					break
				}
				snap, err := t.Snapshot(m.Snapshot)
				if err == ErrDenied {
					t.invalidate(&m, "partial", "Source paths no longer meet policy. Review outstanding publication receipts.")
					break
				}
				if err != nil {
					return err
				}
				d.Reconcile = e.State == "dispatching" || e.State == "unknown"
				if m.CheckOnly != "" && (m.CheckOnly != e.ID || !d.Reconcile) {
					t.invalidate(&m, "paused", "Read-back finished. Review publication status before resuming.")
					break
				}
				e.State = "dispatching"
				kind := "effect.dispatching"
				e.Attempt = ID("release")
				if !releasePassed(m, steps) {
					// Before the first external attempt, use a separate
					// read-only lease. Its loss can never require a GitHub read.
					if e.Target != "1-branch" || d.Reconcile || e.Holdout != nil || e.Head != "" || e.Reference != "" ||
						m.Candidate != e.Artifact || m.Mode != Connected || !m.Publish || m.SourceReview == "" {
						t.invalidate(&m, "partial", "Publication requires owner acceptance on the exact candidate")
						break
					}
					kind = "publication.owner_checking"
					e.State = "checking"
					e.Attempt = ID("accept")
					e.Detail = "Checking the selected change against extra owner examples"
				}
				e.Until = t.Now.Add(90 * time.Second)
				e.Generation = m.Generation
				d = Dispatch{Executor: t.executor, Scope: scope, Mission: m, Effect: e, Candidate: a, Verdict: v, Steps: steps, Snapshot: snap, Reconcile: d.Reconcile}
				if e.Round > 0 && e.Target == "1-branch" {
					before, err := t.previousPublication(m)
					if err != nil {
						return err
					}
					d.Previous = &before
				}
				e.DispatchDigest = d.digest()
				d.Effect = e
				t.save("effects", e.ID, e, m.ID)
				t.record(Event{Actor: "publisher", Kind: kind, Mission: m.ID, Subject: e.Attempt, Detail: e.Target})
				return nil
			}
		}
		return nil
	})
	if err == nil && d.Effect.ID == "" {
		err = ErrIdle
	}
	return d, err
}

// Confirm records the observed result even when a pause won the race after
// dispatch. It never advances another external step on that stale generation.
func (s *Store) Confirm(ctx context.Context, d Dispatch, r Result) error {
	if !s.HandlesPublication() {
		return ErrDenied
	}
	return s.system(ctx, d.Scope, func(t *Tx) error {
		var e Effect
		if t.executor == "" || t.executor != d.Executor || !t.get("effects", d.Effect.ID, &e) || e.Attempt != d.Effect.Attempt || !d.matches(e) || e.State != "dispatching" && e.State != "unknown" && e.State != "checking" {
			return ErrStale
		}
		m, err := t.Mission(e.Mission)
		if err != nil {
			return err
		}
		if e.State == "checking" {
			return t.confirmHoldout(d, m, e, r)
		}
		if r.Holdout != nil || !d.ReleasePassed() || m.RequireHoldout && !releasePassed(m, t.effects(m.ID)) {
			return ErrDenied
		}
		if !project.SafeText(r.Detail, 2000) || !project.SafeText(r.Reference, 500) || !project.SafeText(r.Head, 100) {
			r = Result{Unknown: true, Detail: "Unable to validate publication receipt"}
		}
		if d.Reconcile && (r.Pending || r.Failed) {
			r = Result{Unknown: true, Detail: "Read-back inconclusive. No write was attempted."}
		}
		e.FailedChecks = nil
		if len(r.FailedChecks) > 0 {
			if d.Reconcile || e.Target != "3-checks" || !r.Failed || r.Pending || r.Unknown || !ValidFailures(r.FailedChecks) {
				r = Result{Unknown: true, Detail: "Unable to validate failed-check receipt"}
			} else {
				e.FailedChecks = r.FailedChecks
			}
		}
		e.DispatchDigest = ""
		e.Detail = r.Detail
		e.Reference = r.Reference
		e.Head = r.Head
		e.Until = time.Time{}
		switch {
		case r.Unknown:
			e.State = "unknown"
			e.Until = t.Now.Add(5 * time.Second)
		case r.Failed:
			e.State = "failed"
		case r.Pending:
			e.State = "pending"
			e.Until = t.Now.Add(10 * time.Second)
		case r.Reference == "" || r.Head == "":
			return errors.New("publication requires a read-back reference and commit")
		default:
			e.State = "confirmed"
		}
		t.save("effects", e.ID, e, m.ID)
		t.record(Event{Actor: "publisher", Mission: m.ID, Kind: "effect." + e.State, Detail: e.Target + " · " + e.Detail, Subject: e.Attempt})
		if m.Generation != e.Generation || m.State != "publishing" {
			return nil
		}
		if m.CheckOnly != "" {
			if m.CheckOnly != e.ID || !d.Reconcile {
				return ErrConflict
			}
			m.CheckOnly = ""
			m.State = "paused"
			m.Result = "Remote status checked. The mission remains paused."
			t.Event(m.ID, "publication.checked", e.Target+" · "+e.State)
		} else if len(e.FailedChecks) > 0 && t.Now.Before(d.Effect.Until) && t.beginCorrection(&m, e) {
			// Previous publication receipts are now immutable mission history.
		} else if r.Failed || d.Reconcile && r.Unknown {
			m.State = "partial"
			m.Result = "Publication incomplete · " + r.Detail
			t.say(m, "lead", "blocked", m.Result)
		} else if e.Target == "4-issue" && e.State == "confirmed" {
			if !t.finishPublication(&m) {
				return ErrConflict
			}
		}
		t.putMission(&m)
		return nil
	})
}

// RetryReadback is deliberately read-only with respect to the remote service.
// An unresolved write cannot be resent with a fresh idempotency key.
func (t *Tx) RetryReadback(id string) (Receipt, error) {
	var e Effect
	if !t.get("effects", id, &e) {
		return Receipt{}, ErrMissing
	}
	m, err := t.Mission(e.Mission)
	if err != nil {
		return Receipt{}, err
	}
	if !t.canControl(m) || (m.State != "partial" && m.State != "paused") || e.State != "unknown" {
		return Receipt{}, ErrDenied
	}
	if _, _, ok := t.validEffect(m, e); !ok {
		return Receipt{}, ErrDenied
	}
	if m.State == "paused" {
		m.CheckOnly = id
	}
	e.Until = time.Time{}
	e.Attempt = ""
	e.DispatchDigest = ""
	t.save("effects", id, e, m.ID)
	m.State = "publishing"
	t.putMission(&m)
	t.Event(m.ID, "publication.reconciling", id)
	return Receipt{ID: id, State: e.State}, nil
}

// AuthorizeRelease is the last local gate before each connector request,
// including writes performed as substeps of an in-flight publication.
func (s *Store) AuthorizeRelease(ctx context.Context, d Dispatch) error {
	if !s.HandlesPublication() {
		return ErrDenied
	}
	if !d.Snapshot.AllowedPaths() {
		return ErrDenied
	}
	return s.system(ctx, d.Scope, func(t *Tx) error {
		m, err := t.Mission(d.Mission.ID)
		if err != nil {
			return err
		}
		var e Effect
		if t.executor == "" || t.executor != d.Executor || !t.get("effects", d.Effect.ID, &e) || m.State != "publishing" || e.State != "dispatching" || e.Attempt != d.Effect.Attempt || !d.matches(e) || !t.Now.Before(e.Until) || e.Generation != m.Generation || m.Binding != d.Mission.Binding {
			return ErrStale
		}
		a, v, ok := t.validEffect(m, e)
		if !ok || a.Hash != d.Candidate.Hash || v.ID != d.Verdict.ID || !d.ReleasePassed() ||
			m.RequireHoldout && !releasePassed(m, t.effects(m.ID)) {
			return ErrDenied
		}
		return nil
	})
}

// candidate verifies identity, not insertion order. A report-only task
// cannot silently discard a candidate. If there are multiple submissions
// the lead must explicitly select an independently verified one.
func (t *Tx) candidate(m Mission, id string) (Artifact, Artifact, error) {
	var a, v Artifact
	if id == "" {
		ids := list[string](t, `SELECT id FROM ensemble.artifacts WHERE mission=$1 AND
      (data->>'revision')::int=$2 AND data->>'kind'='patch' LIMIT 2`, m.ID, m.Revision)
		switch len(ids) {
		case 0:
			return a, v, t.failure
		case 1:
			id = ids[0]
		default:
			return a, v, invalid("select exactly one passing patch by ID")
		}
	}
	a, v, err := t.assessed(m, id)
	if err == nil && !v.Passed {
		err = invalid("a passing independent verdict is required")
	}
	return a, v, err
}

// Assessed patches can supply edits to another check. Only candidate()
// can select a passing result for delivery.
func (t *Tx) assessed(m Mission, id string) (Artifact, Artifact, error) {
	var a, v Artifact
	if !t.get("artifacts", id, &a) || a.Mission != m.ID || a.Revision != m.Revision || a.Kind != "patch" || a.Revision <= m.Withheld {
		return a, v, invalid("select a patch from this revision")
	}
	verdicts := list[Artifact](t, `SELECT data FROM ensemble.artifacts WHERE mission=$1 AND data->>'verifies'=$2
     AND data->>'kind'='verdict' LIMIT 2`, m.ID, id)
	if len(verdicts) != 1 {
		return a, v, invalid("expected one independent verdict for this patch")
	}
	v = verdicts[0]
	if v.Mission != m.ID || v.Revision != m.Revision || v.Hash != a.Hash || v.Base != a.Base || v.Author == a.Author || v.Verifies != a.ID {
		return a, v, invalid("an independent verdict for this patch is required")
	}
	return a, v, t.failure
}

// Seal the complete local dispatch, including the read-only flag, prior
// receipts, exact target, snapshot and edits. Untrusted model output cannot
// select a new target or turn a read-back into a write.
func (d Dispatch) digest() string {
	d.Effect.DispatchDigest = ""
	return fingerprint(d)
}
func (d Dispatch) matches(e Effect) bool {
	return e.DispatchDigest != "" && d.Effect.DispatchDigest == e.DispatchDigest && d.digest() == e.DispatchDigest
}

// A stop can race the final receipt. An explicit resume can finish an
// already-confirmed mission without another external call.
func (t *Tx) finishPublication(m *Mission) bool {
	steps := t.effects(m.ID)
	if len(steps) != 4 || m.Withheld >= m.Revision || m.Repairing || !releasePassed(*m, steps) {
		return false
	}
	for i, expected := range []string{"1-branch", "2-pull-request", "3-checks", "4-issue"} {
		v := steps[i]
		if v.State != "confirmed" || v.Round != len(m.Repairs) || v.Target != expected || v.Artifact != steps[0].Artifact ||
			v.Verdict != steps[0].Verdict || v.Revision != m.Revision || v.Reference == "" ||
			v.Head == "" || v.Head != steps[0].Head {
			return false
		}
	}
	var report string
	if !t.read(`SELECT data->>'output' FROM ensemble.tasks WHERE mission=$1 AND
   (data->>'revision')::int=$2 AND data->>'role'='lead' AND data->>'state'='accepted'`, &report, m.ID, m.Revision) || report == "" {
		t.fail(ErrConflict)
		return false
	}
	m.Result = report
	m.State = "delivered"
	if m.Mode == Local {
		m.Result += " The pull request and issue update were simulated locally."
	} else {
		m.Result += " Verified the pull request and issue update."
	}
	t.say(*m, "lead", "result", m.Result, steps[0].Artifact, steps[0].Verdict)
	t.Event(m.ID, "mission.delivered", "All publication receipts confirmed")
	return true
}
