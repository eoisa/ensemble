package core

import (
	"errors"
	"slices"
	"testing"
)

func TestWatchBoundary(t *testing.T) {
	s := database(t)
	p, q := seed(t, s), seed(t, s)
	id := makeMission(t, s, p, Micro, false)
	other := makeMission(t, s, q, Micro, false)
	a := Watch{Mission: id, Revision: 1, Generation: 1}
	b, c, d, e := a, a, a, a
	b.Revision++
	c.Generation++
	d.Publishing = true
	e.Mission = other
	all := []Watch{a, b, c, d, e}
	assert := func(want ...Watch) {
		t.Helper()
		got, err := s.Revoked(t.Context(), p.Scope, all)
		if err != nil || len(got) != len(want) {
			t.Fatal(got, err, want)
		}
		for _, w := range want {
			if !slices.Contains(got, w) {
				t.Fatal(got, want)
			}
		}
	}
	assert(b, c, d, e)
	for _, keys := range [][]Watch{nil, {{}}, make([]Watch, 513)} {
		if _, err := s.Revoked(t.Context(), p.Scope, keys); !errors.Is(err, ErrInvalid) {
			t.Fatal("expected invalid watch", err)
		}
	}
	runCommand(t, s, p, id, Control{Action: "pause"})
	assert(all...)
	m := inspect(t, s, p, id).Mission
	runCommand(t, s, p, id, Control{Action: "resume", Revision: m.Revision, Generation: m.Generation})
	m = inspect(t, s, p, id).Mission
	fresh := Watch{Mission: id, Revision: m.Revision, Generation: m.Generation}
	all = append(all, fresh)
	assert(a, b, c, d, e)
	// Use a controlled publication state. Matching the generation of a
	// write must never keep a model request alive and vice versa.
	mustWrite(t, s, p, func(tx *Tx) error { m.State = "publishing"; tx.putMission(&m); return tx.failure })
	pub := fresh
	pub.Publishing = true
	all = append(all, pub)
	assert(a, b, c, d, e, fresh)
	// Exercise the workspace-level guard independently from the mission
	// state change that a normal emergency freeze performs.
	mustWrite(t, s, p, func(tx *Tx) error { tx.Workspace.Frozen = true; return nil })
	assert(all...)
	mustWrite(t, s, p, func(tx *Tx) error { tx.Workspace.Frozen = false; return nil })
	assert(a, b, c, d, e, fresh)
	mustWrite(t, s, p, func(tx *Tx) error { m.Expires = tx.Now; tx.putMission(&m); return tx.failure })
	assert(all...)
}
