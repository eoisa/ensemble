package core

import (
	"errors"
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
)

func TestPriorSourcePaths(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	old := project.Snapshot{ID: ID("src"), Name: "Previously accepted", Files: map[string]string{"secrets/old.txt": "placeholder"}}
	var stalled string
	mustWrite(t, s, p, func(tx *Tx) error {
		if _, err := tx.Import(old); err == nil {
			t.Fatal("new submission accepted")
		}
		tx.save("snapshots", old.ID, storedSource{Snapshot: old})
		if _, err := tx.Snapshot(old.ID); !errors.Is(err, ErrDenied) {
			t.Fatal("old selection still usable", err)
		}
		if _, err := tx.Create(NewMission{Snapshot: old.ID, Goal: "Inspect files"}); !errors.Is(err, ErrDenied) {
			t.Fatal("old source accepted on launch", err)
		}
		if tx.allows(Exposure{}, Job{Snapshot: old}) {
			t.Fatal("old lease remains eligible")
		}
		// Simulate an existing, running mission bound to a legacy snapshot.
		r, err := tx.Create(NewMission{Goal: "Check a legacy data source"})
		if err != nil {
			return err
		}
		stalled = r.ID
		m, err := tx.Mission(r.ID)
		if err != nil {
			return err
		}
		m.Snapshot = old.ID
		tx.putMission(&m)
		return tx.failure
	})
	current := makeMission(t, s, p, 100, false)
	j := take(t, s, p, 1)
	if j.Mission.ID != current || inspect(t, s, p, stalled).Mission.State != "blocked" {
		t.Fatal("legacy work interfered with a valid run")
	}
	if err := s.AuthorizeRelease(t.Context(), Dispatch{Scope: p.Scope, Snapshot: old}); !errors.Is(err, ErrDenied) {
		t.Fatal("old publication preflight", err)
	}
}
