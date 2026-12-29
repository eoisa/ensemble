package core

import (
	"context"
	"errors"
	"time"

	"github.com/eoisa/isa-harness/internal/project"
)

type Dispatch struct {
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
	Reference string
	Head      string
	Detail    string
	Unknown   bool
	Failed    bool
	Pending   bool
}

func (t *Tx) validEffect(m Mission, e Effect) (Artifact, Artifact, bool) {
	var a, v Artifact
	ok := !t.Workspace.Frozen && e.Mission == m.ID && e.Revision == m.Revision &&
		t.get("artifacts", e.Artifact, &a) && t.get("artifacts", e.Verdict, &v) &&
		a.Mission == m.ID && v.Mission == m.ID && a.Revision == m.Revision && v.Revision == m.Revision &&
		a.Kind == "patch" && v.Kind == "verdict" && v.Passed && a.Author != v.Author &&
		v.Verifies == a.ID && v.Hash == a.Hash && v.Base == a.Base &&
		(m.Mode == Local || m.Publish) && t.sourcesClear(m) && t.Now.Before(m.Expires) && !t.openIncident(m.ID)
	member, live := t.member(m.Owner)
	return a, v, ok && live && (m.Mode == Local || member.Admin())
}
func (s *Store) NextEffect(ctx context.Context, scope Scope) (Dispatch, error) {
	var d Dispatch
	err := s.system(ctx, scope, func(t *Tx) error {
		if t.Workspace.Frozen {
			return nil
		}
		for _, m := range list[Mission](t, "SELECT data FROM isa.missions WHERE data->>'state'='publishing' ORDER BY data->>'updated'") {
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
					t.invalidate(&m, "partial", "Publication eligibility changed")
					break
				}
				snap, err := t.Snapshot(m.Snapshot)
				if err != nil {
					return err
				}
				d.Reconcile = e.State == "dispatching" || e.State == "unknown"
				e.State = "dispatching"
				e.Attempt = ID("release")
				e.Until = t.Now.Add(90 * time.Second)
				e.Generation = m.Generation
				t.save("effects", e.ID, e, m.ID)
				t.record(Event{Actor: "publisher", Kind: "effect.dispatching", Mission: m.ID, Subject: e.Attempt, Detail: e.Target})
				d = Dispatch{Scope: scope, Mission: m, Effect: e, Candidate: a, Verdict: v, Steps: steps, Snapshot: snap, Reconcile: d.Reconcile}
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
	return s.system(ctx, d.Scope, func(t *Tx) error {
		var e Effect
		if !t.get("effects", d.Effect.ID, &e) || e.Attempt != d.Effect.Attempt || e.State != "dispatching" && e.State != "unknown" {
			return ErrStale
		}
		m, err := t.Mission(e.Mission)
		if err != nil {
			return err
		}
		if !project.SafeText(r.Detail, 2000) || !project.SafeText(r.Reference, 500) || !project.SafeText(r.Head, 100) {
			r = Result{Unknown: true, Detail: "Unable to validate publication receipt"}
		}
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
		case r.Reference == "":
			return errors.New("publication requires a read-back reference")
		default:
			e.State = "confirmed"
		}
		t.save("effects", e.ID, e, m.ID)
		t.record(Event{Actor: "publisher", Mission: m.ID, Kind: "effect." + e.State, Detail: e.Target + " · " + e.Detail, Subject: e.Attempt})
		if m.Generation != e.Generation || m.State != "publishing" {
			return nil
		}
		if r.Failed || d.Reconcile && r.Unknown {
			m.State = "partial"
			m.Result = "Publication incomplete · " + r.Detail
			t.say(m, "lead", "blocked", m.Result)
		} else if e.Target == "4-issue" && e.State == "confirmed" {
			for _, prior := range t.effects(m.ID) {
				if prior.State != "confirmed" {
					return ErrConflict
				}
			}
			m.State = "delivered"
			if m.Mode == Local {
				m.Result += " The pull request and issue update were simulated locally."
			} else {
				m.Result += " Verified the pull request and issue update."
			}
			t.say(m, "lead", "result", m.Result)
			t.Event(m.ID, "mission.delivered", "All publication receipts confirmed")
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
	if !t.canControl(m) || m.State != "partial" || e.State != "unknown" {
		return Receipt{}, ErrDenied
	}
	if _, _, ok := t.validEffect(m, e); !ok {
		return Receipt{}, ErrDenied
	}
	e.Until = time.Time{}
	t.save("effects", id, e, m.ID)
	m.State = "publishing"
	t.putMission(&m)
	t.Event(m.ID, "publication.reconciling", id)
	return Receipt{ID: id, State: e.State}, nil
}

// AuthorizeRelease is the last local gate before each connector request,
// including writes performed as substeps of an in-flight publication.
func (s *Store) AuthorizeRelease(ctx context.Context, d Dispatch) error {
	return s.system(ctx, d.Scope, func(t *Tx) error {
		m, err := t.Mission(d.Mission.ID)
		if err != nil {
			return err
		}
		var e Effect
		if !t.get("effects", d.Effect.ID, &e) || m.State != "publishing" || e.State != "dispatching" || e.Attempt != d.Effect.Attempt || !t.Now.Before(e.Until) || e.Generation != m.Generation || m.Binding != d.Mission.Binding {
			return ErrStale
		}
		a, v, ok := t.validEffect(m, e)
		if !ok || a.Hash != d.Candidate.Hash || v.ID != d.Verdict.ID {
			return ErrDenied
		}
		return nil
	})
}
