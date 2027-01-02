package core

import "time"

type Terminal struct {
	Application string    `json:"application,omitempty"`
	Access      string    `json:"access,omitempty"`
	ID          string    `json:"id"`
	Control     bool      `json:"control"`
	Approved    time.Time `json:"approved"`
	Expires     time.Time `json:"expires"`
	Active      bool      `json:"active"`
}

// Only the owner sees their sessions. Include a pending exchange so it can
// be revoked before redemption. Browser sign-out invalidates all descendants.
func (t *Tx) Terminals() []Terminal {
	return list[Terminal](t, `SELECT jsonb_build_object('id',g.id,'application',g.application,'access',g.access_scope,'control',g.control,'approved',g.approved,
 'expires',CASE WHEN g.exchanged IS NULL THEN LEAST(g.expires,g.approved+interval '1 minute') ELSE g.expires END,
 'active',g.exchanged IS NOT NULL)
 FROM ensemble.terminals g JOIN ensemble.sessions s ON (s.tenant,s.space,s.id)=(g.tenant,g.space,g.browser)
 WHERE g.member=$1 AND s.member=g.member AND s.role=$2 AND g.revoked IS NULL AND s.revoked IS NULL
 AND s.expires>$3 AND g.expires>$3 AND (g.exchanged IS NOT NULL OR g.approved+interval '1 minute'>$3)
 ORDER BY g.approved DESC,g.id`, t.Actor.ID, t.Actor.Role, t.Now)
}
func (t *Tx) ApproveTerminal(browser, binding, request, code string, control bool) error {
	return t.ApproveClient(browser, binding, request, code, control, "", "")
}
func (t *Tx) ApproveClient(browser, binding, request, code string, control bool, app, access string) error {
	if err := t.CheckSession(browser, binding, true); err != nil {
		return err
	}
	if t.Actor.Role == "service" || len(request) != 64 || len(code) != 64 {
		return ErrDenied
	}
	if len(t.Terminals()) >= 8 {
		return ErrLimit
	}
	id := ID("terminal")
	var inserted bool
	if !t.read(`INSERT INTO ensemble.terminals(tenant,space,id,member,browser,control,request_hash,code_hash,approved,expires,application,access_scope)
 SELECT tenant,space,$1,member,id,$2,$3,$4,$5,least(expires,$5::timestamptz+interval '1 hour'),$8,$9
 FROM ensemble.sessions WHERE id=$6 AND member=$7
 ON CONFLICT DO NOTHING RETURNING true`, &inserted, id, control, request, code, t.Now, browser, t.Actor.ID, app, access) {
		return ErrConflict
	}
	rights := "Read"
	if control {
		rights = "Read and control"
	}
	if app != "" {
		rights = app + " / " + access
	}
	t.record(Event{Kind: "terminal.approved", Subject: id, Detail: rights, Private: true})
	return t.failure
}
func (t *Tx) ExchangeTerminal(binding, request, code, token string, control bool) (time.Time, error) {
	if t.Actor.Role == "service" || len(request) != 64 || len(code) != 64 || len(token) != 64 {
		return time.Time{}, ErrSignIn
	}
	var g Terminal
	// Recheck the issuing browser inside the single-use grant transaction.
	if !t.read(`UPDATE ensemble.terminals AS g SET token_hash=$1,exchanged=$2 FROM ensemble.sessions s
 WHERE g.request_hash=$3 AND g.code_hash=$4 AND g.member=$5 AND g.control=$6 AND g.revoked IS NULL
 AND g.exchanged IS NULL AND g.approved <= $2 AND g.approved+interval '1 minute'>$2 AND g.expires>$2
 AND (s.tenant,s.space,s.id,s.member)=(g.tenant,g.space,g.browser,g.member)
 AND s.binding=$7 AND s.role=$8 AND s.revoked IS NULL AND s.expires>$2 AND s.fresh_until>$2
 RETURNING jsonb_build_object('id',g.id,'expires',g.expires)`, &g, token, t.Now, request, code, t.Actor.ID, control, binding, t.Actor.Role) {
		return time.Time{}, ErrSignIn
	}
	t.record(Event{Kind: "terminal.connected", Subject: g.ID, Private: true})
	return g.Expires, t.failure
}
func (t *Tx) CheckTerminal(token, binding string, control bool) error {
	var ok bool
	if t.Actor.Role == "service" || len(token) != 64 || !t.read(`SELECT true FROM ensemble.terminals g
 JOIN ensemble.sessions s ON (s.tenant,s.space,s.id,s.member)=(g.tenant,g.space,g.browser,g.member)
 WHERE g.member=$1 AND g.token_hash=$2 AND g.control=$3 AND g.application='' AND g.revoked IS NULL AND g.exchanged IS NOT NULL
 AND g.expires>$4 AND s.expires>$4 AND s.revoked IS NULL AND s.binding=$5 AND s.role=$6`, &ok, t.Actor.ID, token, control, t.Now, binding, t.Actor.Role) {
		return ErrSignIn
	}
	return t.failure
}
func (t *Tx) RevokeTerminal(id string) (Receipt, error) {
	if !ValidID(id) {
		return Receipt{}, ErrInvalid
	}
	var revoked bool
	if !t.read(`UPDATE ensemble.terminals SET revoked=$1 WHERE id=$2 AND member=$3 AND revoked IS NULL RETURNING true`, &revoked, t.Now, id, t.Actor.ID) {
		return Receipt{}, ErrMissing
	}
	t.record(Event{Kind: "terminal.revoked", Subject: id, Private: true})
	return Receipt{ID: id, State: "revoked"}, t.failure
}
func (t *Tx) CloseTerminal(token string) error {
	var id string
	if len(token) != 64 || !t.read(`SELECT id FROM ensemble.terminals WHERE member=$1 AND token_hash=$2 AND revoked IS NULL`, &id, t.Actor.ID, token) {
		return ErrSignIn
	}
	_, err := t.RevokeTerminal(id)
	return err
}

func (t *Tx) PendingTerminal(request, code string) error {
	var ok bool
	if !t.read(`SELECT true FROM ensemble.terminals WHERE member=$1 AND request_hash=$2 AND code_hash=$3
 AND exchanged IS NULL AND revoked IS NULL AND approved+interval '1 minute'>$4 AND expires>$4`, &ok, t.Actor.ID, request, code, t.Now) {
		return ErrSignIn
	}
	return t.failure
}

// CheckApplication authenticates both the immutable grant and the issuing
// browser on every operation. Privileged actions still require recent login.
func (t *Tx) CheckApplication(token, binding, app, access string, fresh bool) error {
	var browser string
	if t.Actor.Role == "service" || app == "" || !t.read(`SELECT browser FROM ensemble.terminals
 WHERE member=$1 AND token_hash=$2 AND application=$3 AND access_scope=$4
 AND revoked IS NULL AND exchanged IS NOT NULL AND expires>$5`, &browser, t.Actor.ID, token, app, access, t.Now) {
		return ErrSignIn
	}
	return t.CheckSession(browser, binding, fresh)
}
