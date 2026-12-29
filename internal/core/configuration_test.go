package core

import (
	"errors"
	"maps"
	"slices"
	"testing"
)

func deployment() Deployment {
	d := Deployment{Scope: Scope{ID("customer"), "design"}, Policy: Workspace{ID: "design", Name: "Studio", Budget: 50_000, MaxWorkers: 2000, AllowLarge: true}, Binding: Digest([]byte("connection settings")), Principals: map[string]string{}, Members: []Member{
		{ID: "admin", Name: "Admin", Role: "admin"}, {ID: "security", Name: "Reviewer", Role: "security"},
		{ID: "member", Name: "Member", Role: "member"}, {ID: "other", Name: "Former worker", Role: "member"},
	}}
	for _, m := range d.Members {
		d.Principals[m.ID] = Digest([]byte("issuer-and-subject-" + m.ID))
	}
	d.Digest = fingerprint(d)
	return d
}
func copyDeployment(d Deployment) Deployment {
	d.Members = slices.Clone(d.Members)
	d.Principals = maps.Clone(d.Principals)
	d.Digest = ID("change")
	d.Digest = fingerprint(d)
	return d
}
func install(t *testing.T, s *Store, d Deployment, update bool) *Store {
	t.Helper()
	if err := s.Configure(t.Context(), d, update); err != nil {
		t.Fatal(err)
	}
	db, err := s.Bind(t.Context(), []Deployment{d})
	if err != nil {
		t.Fatal(err)
	}
	return db
}
func TestDeploymentChangeAndRollback(t *testing.T) {
	s := database(t)
	a := deployment()
	old := install(t, s, a, false)
	admin := Principal{a.Scope, "admin"}
	member := Principal{a.Scope, "member"}
	removed := Principal{a.Scope, "other"}
	sec := Principal{a.Scope, "security"}
	session := Digest([]byte("test login"))
	mustWrite(t, old, member, func(tx *Tx) error { return tx.StartSession(session, a.Binding, "member") })
	mustWrite(t, old, admin, func(tx *Tx) error {
		if _, err := tx.ChangeAccess("security", SafetyChange{Action: "suspend", Reason: "investigation"}); err != nil {
			return err
		}
		return nil
	})
	id := makeMission(t, old, removed, 3000, false)
	j := take(t, old, removed, 49)
	complete(t, old, j, Action{Kind: "note", Text: "Initial observation"}, 35)
	j = take(t, old, removed, 60)
	// Reapplying an identical deployment must not change sessions or work.
	install(t, s, a, true)
	if err := old.Renew(t.Context(), j); err != nil {
		t.Fatal("no-op deployment revoked live work", err)
	}
	b := copyDeployment(a)
	b.Members = b.Members[:3]
	delete(b.Principals, "other")
	b.Policy.MaxWorkers = 5
	b.Policy.Budget = 94
	b.Policy.AllowLarge = false
	if err := s.Configure(t.Context(), b, false); !errors.Is(err, ErrConfiguration) {
		t.Fatal("implicit update", err)
	}
	if err := s.Configure(t.Context(), b, true); !errors.Is(err, ErrLimit) {
		t.Fatal("lowered budget below unbilled cost", err)
	}
	if err := old.Ready(t.Context()); err != nil {
		t.Fatal("failed update leaked", err)
	}
	b.Policy.Budget = 1000
	next := install(t, s, b, true)
	if err := old.Ready(t.Context()); !errors.Is(err, ErrConfiguration) {
		t.Fatal("old pool remained ready", err)
	}
	if err := old.Renew(t.Context(), j); !errors.Is(err, ErrConfiguration) {
		t.Fatal("old pool remained authorized", err)
	}
	if err := next.Renew(t.Context(), j); !errors.Is(err, ErrStale) {
		t.Fatal("new pool accepted stale work", err)
	}
	if _, err := s.Bind(t.Context(), []Deployment{a}); !errors.Is(err, ErrConfiguration) {
		t.Fatal("stale config could boot")
	}
	for _, p := range []Principal{removed, sec, {Scope{ID("another"), "design"}, "invalid"}} {
		if err := next.View(t.Context(), p, func(*Tx) error { return nil }); !errors.Is(err, ErrDenied) {
			t.Fatal("membership accessible", p, err)
		}
	}
	mustWrite(t, next, member, func(tx *Tx) error {
		if err := tx.CheckSession(session, a.Binding, false); !errors.Is(err, ErrSignIn) {
			t.Fatal("old session remained authorized", err)
		}
		if tx.Workspace.Budget != 1000 || tx.Workspace.Held != 60 || tx.Workspace.Spent != 35 || tx.Workspace.MaxWorkers != 5 || tx.Workspace.AllowLarge {
			t.Fatal("wrong workspace state", tx.Workspace)
		}
		return nil
	})
	detail := inspect(t, next, admin, id)
	if detail.Mission.Slots != 5 || detail.Mission.Spent != 35 || detail.Mission.Held != 60 || detail.Mission.State != "paused" {
		t.Fatal(detail.Mission)
	}
	if !slices.ContainsFunc(detail.Expenses, func(e Expense) bool { return e.Attempt == j.Task.Attempt && e.State == "unknown" }) {
		t.Fatal("lost liability")
	}
	// Rolling the file back must not allow a pre-update process to re-enter.
	current := install(t, s, a, true)
	if err := old.Ready(t.Context()); !errors.Is(err, ErrConfiguration) {
		t.Fatal("rollback revived old node", err)
	}
	if err := current.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := current.View(t.Context(), sec, func(*Tx) error { return nil }); !errors.Is(err, ErrDenied) {
		t.Fatal("interactive suspension lost", err)
	}
	if err := current.Complete(t.Context(), j, Outcome{Charge: 58}); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	if m := inspect(t, current, admin, id).Mission; m.Spent != 93 || m.Held != 0 || m.Slots != 5 || m.State != "paused" {
		t.Fatal("bad reconciliation", m)
	}
}
func TestPermanentIdentityBinding(t *testing.T) {
	s := database(t)
	d := deployment()
	bound := install(t, s, d, false)
	for _, change := range []func(*Deployment){
		func(a *Deployment) { a.Principals["member"] = Digest([]byte("different user")) },
		func(a *Deployment) {
			a.Members[2].ID = "alias"
			a.Principals["alias"] = a.Principals["member"]
			delete(a.Principals, "member")
		},
	} {
		next := copyDeployment(d)
		change(&next)
		if err := s.Configure(t.Context(), next, true); !errors.Is(err, ErrConflict) {
			t.Fatal("silent transfer of identity", err)
		}
	}
	noAdmin := copyDeployment(d)
	noAdmin.Members[0].Disabled = true
	if err := s.Configure(t.Context(), noAdmin, true); !errors.Is(err, ErrInvalid) {
		t.Fatal("lost administrator", err)
	}
	if err := bound.Ready(t.Context()); err != nil {
		t.Fatal("failed policy edit affected live version")
	}
}
func TestRouteChangeCannotResumeOldAuthority(t *testing.T) {
	s := database(t)
	d := deployment()
	before := install(t, s, d, false)
	p := Principal{d.Scope, "admin"}
	var mission string
	mustWrite(t, before, p, func(tx *Tx) error {
		r, err := tx.Create(NewMission{Mode: Connected, Binding: d.Binding, Goal: "Inspect system"})
		mission = r.ID
		return err
	})
	next := copyDeployment(d)
	next.Binding = Digest([]byte("second destination"))
	after := install(t, s, next, true)
	m := inspect(t, after, p, mission).Mission
	mustWrite(t, after, p, func(tx *Tx) error {
		if _, err := tx.CommandMission(m.ID, Control{Action: "resume", Revision: m.Revision, Generation: m.Generation}); !errors.Is(err, ErrDenied) {
			t.Fatal("route change allowed", err)
		}
		if _, err := tx.Create(NewMission{Mode: Connected, Goal: "New job", Binding: d.Binding}); !errors.Is(err, ErrDenied) {
			t.Fatal("stale route allowed", err)
		}
		return nil
	})
}
