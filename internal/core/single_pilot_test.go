package core

import (
	"errors"
	"testing"
)

func TestSinglePilotActivation(t *testing.T) {
	s := database(t)
	a, b := deployment(), deployment()
	busy := install(t, s, a, false)
	install(t, s, b, false)
	makeMission(t, busy, Principal{a.Scope, "admin"}, 10000, false)
	for _, candidate := range []Deployment{a, b} {
		changed := copyDeployment(candidate)
		changed.Policy.SinglePilot = true
		err := s.Configure(t.Context(), changed, true)
		if candidate.Scope == a.Scope {
			if !errors.Is(err, ErrConfiguration) {
				t.Fatal("activated on used workspace", err)
			}
			if err := busy.Ready(t.Context()); err != nil {
				t.Fatal("a rejected change disabled the current deployment", err)
			}
			continue
		}
		if err != nil {
			t.Fatal("could not activate on independent workspace", err)
		}
		fresh := install(t, s, changed, false)
		admin := Principal{b.Scope, "admin"}
		if err := fresh.Write(t.Context(), admin, func(tx *Tx) error {
			if !tx.Workspace.SinglePilot {
				t.Fatal("missing policy")
			}
			if _, err := tx.Create(NewMission{Goal: "Practice", Budget: 1000}); err == nil {
				t.Fatal("unexpected scripted start")
			}
			return tx.failure
		}); err != nil {
			t.Fatal(err)
		}
	}
}
