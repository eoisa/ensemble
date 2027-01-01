package core

import (
	"strings"
	"time"
)

// A fresh human can request an offline review. No HTTP or worker operation
// has authority to execute the deletion.
type RetirementChange struct {
	Scope
	Action    string `json:"action"`
	Revision  int    `json:"revision"`
	Case      string `json:"case,omitempty"`
	Request   string `json:"request,omitempty"`
	Authorize bool   `json:"authorizeWorkspaceErasure,omitempty"`
}

type RetirementStatus struct {
	State   string     `json:"state"`
	Request string     `json:"request,omitempty"`
	Case    string     `json:"case,omitempty"`
	By      string     `json:"by,omitempty"`
	Expires *time.Time `json:"expires,omitempty"`
}

func retirementAuthorization(s Scope, w Workspace, p configPin, actor Member, id, ticket string) string {
	return fingerprint([]any{"retirement-v1", s, w.Revision, p, actor.ID, actor.Revision, id, ticket})
}

const retirementLatest = `SELECT data FROM ensemble.events WHERE tenant=$1 AND space=$2
 AND data->>'kind' IN ('retirement.requested','retirement.withdrawn') ORDER BY seq DESC LIMIT 1`

func retirementStatus(s Scope, w Workspace, p configPin, e Event, actor Member, now time.Time) RetirementStatus {
	if e.Kind == "" {
		return RetirementStatus{State: "none"}
	}
	if e.Kind == "retirement.withdrawn" {
		return RetirementStatus{State: "withdrawn", Request: e.Subject, By: e.Actor}
	}
	ref, sig, _ := strings.Cut(e.Detail, ":")
	until := e.At.Add(time.Hour)
	r := RetirementStatus{State: "invalidated", Request: e.Subject, Case: ref, By: e.Actor, Expires: &until}
	if !w.Frozen || p.Pending || !e.Private || !actor.Admin() || actor.ID != e.Actor || actor.Suspended || actor.Disabled ||
		!ValidID(ref) || !ValidID(e.Subject) || sig != retirementAuthorization(s, w, p, actor, e.Subject, ref) || now.Before(e.At) {
		return r
	}
	r.State = "pending"
	if !now.Before(until) {
		r.State = "expired"
	}
	return r
}

func (t *Tx) Retirement() (RetirementStatus, error) {
	if !t.Actor.Admin() {
		return RetirementStatus{}, ErrDenied
	}
	var e Event
	if !t.read(retirementLatest, &e, t.Tenant, t.Space) {
		return RetirementStatus{State: "none"}, t.failure
	}
	actor, _ := t.member(e.Actor)
	return retirementStatus(t.Scope, t.Workspace, t.pin(), e, actor, t.Now), t.failure
}

func (t *Tx) ChangeRetirement(c RetirementChange) (Receipt, error) {
	if !t.Actor.Admin() || t.Scope != c.Scope {
		return Receipt{}, ErrDenied
	}
	if c.Revision != t.Workspace.Revision {
		return Receipt{}, ErrConflict
	}
	r, err := t.Retirement()
	if err != nil {
		return Receipt{}, err
	}
	switch c.Action {
	case "request":
		if !c.Authorize || !ValidID(c.Case) || c.Request != "" {
			return Receipt{}, ErrInvalid
		}
		p := t.pin()
		if !t.Workspace.Frozen || p.Pending || r.State == "pending" {
			return Receipt{}, ErrConflict
		}
		id := ID("retirement")
		t.record(Event{Kind: "retirement.requested", Subject: id, Private: true, Detail: c.Case + ":" + retirementAuthorization(t.Scope, t.Workspace, p, t.Actor, id, c.Case)})
		return Receipt{ID: id, State: "pending"}, t.failure
	case "withdraw":
		if c.Authorize || c.Case != "" || !ValidID(c.Request) {
			return Receipt{}, ErrInvalid
		}
		if r.State != "pending" || r.Request != c.Request {
			return Receipt{}, ErrConflict
		}
		t.record(Event{Kind: "retirement.withdrawn", Subject: c.Request, Private: true})
		return Receipt{ID: c.Request, State: "withdrawn"}, t.failure
	default:
		return Receipt{}, ErrInvalid
	}
}
