package core

import (
	"errors"
	"time"
)

var (
	ErrSignIn = errors.New("session invalid or expired")
	ErrStepUp = errors.New("recent authentication required")
)

func (t *Tx) StartSession(id, binding, role string) error {
	return t.StartAuthenticatedSession(id, binding, role, t.Now, "")
}

// StartAuthenticatedSession measures recent authentication from the
// issuer's signed event. Renewal replaces the exact previous session only
// while that same member, binding and session remain authorized.
func (t *Tx) StartAuthenticatedSession(id, binding, role string, authenticated time.Time, prior string) error {
	if authenticated.Before(t.Now.Add(-5*time.Minute)) || authenticated.After(t.Now.Add(time.Minute)) {
		return ErrDenied
	}
	if authenticated.After(t.Now) {
		authenticated = t.Now
	}
	if role == "service" || role != t.Actor.Role || len(id) != 64 || len(binding) != 64 {
		return ErrDenied
	}
	if prior != "" {
		if prior == id || t.CheckSession(prior, binding, false) != nil {
			return ErrSignIn
		}
		if err := t.EndSession(prior); err != nil {
			return err
		}
	}
	t.exec(`INSERT INTO ensemble.sessions(tenant,space,id,member,role,binding,created,expires,fresh_until)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, t.Tenant, t.Space, id, t.Actor.ID, t.Actor.Role, binding, t.Now, t.Now.Add(8*time.Hour), authenticated.Add(10*time.Minute))
	kind := "session.opened"
	if prior != "" {
		kind = "session.renewed"
	}
	t.record(Event{Kind: kind, Private: true})
	return t.failure
}
func (t *Tx) CheckSession(id, binding string, fresh bool) error {
	var recent bool
	if !t.read(`SELECT fresh_until>$5 FROM ensemble.sessions WHERE id=$1 AND member=$2 AND role=$3 AND binding=$4 AND expires>$5 AND revoked IS NULL`, &recent, id, t.Actor.ID, t.Actor.Role, binding, t.Now) {
		return ErrSignIn
	}
	if fresh && !recent {
		return ErrStepUp
	}
	return nil
}
func (t *Tx) EndSession(id string) error {
	var closed bool
	if t.read(`UPDATE ensemble.sessions SET revoked=$1 WHERE id=$2 AND member=$3 AND revoked IS NULL RETURNING true`, &closed, t.Now, id, t.Actor.ID) {
		t.record(Event{Kind: "session.closed", Private: true})
	}
	return t.failure
}

type SafetyChange struct {
	Reason   string `json:"reason"`
	Action   string `json:"action"`
	Revision int    `json:"revision"`
}

// Freeze closes both dispatch paths. Reopening does not resume a single
// mission or reinstate an in-flight decision.
func (t *Tx) Safety(c SafetyChange) (Receipt, error) {
	if !t.Actor.Security() {
		return Receipt{}, ErrDenied
	}
	if !validText(c.Reason, 240) {
		return Receipt{}, ErrInvalid
	}
	switch c.Action {
	case "freeze":
		if t.Workspace.Frozen {
			return Receipt{ID: t.Space, State: "frozen"}, nil
		}
		t.signalStop("freeze")
		t.Workspace.Frozen = true
		t.suspendWorkflows("")
		for _, m := range list[Mission](t, `SELECT data FROM ensemble.missions WHERE data->>'state' NOT IN ('cancelled','delivered','failed','archived')`) {
			t.invalidate(&m, "paused", "Workspace admission suspended")
		}
	case "reopen":
		if !t.Actor.Admin() {
			return Receipt{}, ErrDenied
		}
		if !t.Workspace.Frozen || c.Revision != t.Workspace.Revision {
			return Receipt{}, ErrConflict
		}
		t.Workspace.Frozen = false
	default:
		return Receipt{}, ErrInvalid
	}
	t.Workspace.Revision++
	state := "open"
	if t.Workspace.Frozen {
		state = "frozen"
	}
	t.record(Event{Kind: "workspace." + state, Detail: c.Reason, Private: true})
	t.Event("", "admission."+state, "Workspace controls changed")
	return Receipt{ID: t.Space, State: state}, nil
}

// Suspend preserves receipts and pending bills. Restoration is a new human
// decision and never reactivates a previous session, review grant or mission.
func (t *Tx) ChangeAccess(id string, c SafetyChange) (Receipt, error) {
	if !t.Actor.Admin() || id == t.Actor.ID {
		return Receipt{}, ErrDenied
	}
	if !validText(c.Reason, 240) {
		return Receipt{}, ErrInvalid
	}
	var m Member
	if !t.get("members", id, &m) || m.Disabled {
		return Receipt{}, ErrMissing
	}
	if m.Revision != c.Revision {
		return Receipt{}, ErrConflict
	}
	switch c.Action {
	case "suspend":
		if m.Suspended {
			return Receipt{}, ErrConflict
		}
		m.Suspended = true
		t.revokeAuthority(id)
	case "restore":
		if !m.Suspended {
			return Receipt{}, ErrConflict
		}
		m.Suspended = false
	default:
		return Receipt{}, ErrInvalid
	}
	m.Revision++
	t.save("members", m.ID, m)
	t.record(Event{Kind: "membership." + c.Action, Subject: id, Detail: c.Reason, Private: true})
	t.Event("", "membership.changed", "Workspace access changed")
	return Receipt{ID: id, State: c.Action}, nil
}
func (t *Tx) revokeAuthority(user string) {
	t.suspendWorkflows(user)
	t.exec(`UPDATE ensemble.sessions SET revoked=$1 WHERE member=$2 AND revoked IS NULL`, t.Now, user)
	for _, grant := range list[Review](t, `SELECT data FROM ensemble.reviews WHERE (data->>'reviewer'=$1 OR data->>'approver'=$1) AND (data->>'expires')::timestamptz>$2`, user, t.Now) {
		grant.Expires = t.Now
		t.save("reviews", grant.ID, grant)
		t.notifyViewer(grant.Reviewer)
	}
	for _, m := range list[Mission](t, `SELECT data FROM ensemble.missions WHERE data->>'owner'=$1 AND data->>'state' NOT IN ('cancelled','delivered','failed','archived')`, user) {
		t.invalidate(&m, "paused", "Mission owner's access changed")
	}
}
