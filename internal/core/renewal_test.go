package core

import (
	"errors"
	"testing"
	"time"
)

func TestRecentProofStartsAtIssuerEvent(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	binding := Digest([]byte("issuer/subject"))
	old := Digest([]byte("old"))
	next := Digest([]byte("next"))
	mustWrite(t, s, p, func(tx *Tx) error {
		for _, delta := range []time.Duration{-6 * time.Minute, 2 * time.Minute} {
			if err := tx.StartAuthenticatedSession(old, binding, "admin", tx.Now.Add(delta), ""); !errors.Is(err, ErrDenied) {
				t.Fatal("accepted out of range claim", err)
			}
		}
		if err := tx.StartAuthenticatedSession(old, binding, "admin", tx.Now.Add(-4*time.Minute), ""); err != nil {
			return err
		}
		tx.Now = tx.Now.Add(7 * time.Minute)
		if !errors.Is(tx.CheckSession(old, binding, true), ErrStepUp) || tx.CheckSession(old, binding, false) != nil {
			t.Fatal("issuer time ignored")
		}
		if err := tx.StartAuthenticatedSession(next, binding, "admin", tx.Now, old); err != nil {
			return err
		}
		if !errors.Is(tx.CheckSession(old, binding, false), ErrSignIn) || tx.CheckSession(next, binding, true) != nil {
			t.Fatal("wrong session after rotation")
		}
		return nil
	})
}
