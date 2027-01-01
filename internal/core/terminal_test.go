package core

import (
	"errors"
	"testing"
	"time"
)

func TestTerminalDeadlines(t *testing.T) {
	s := database(t)
	p, q := seed(t, s), seed(t, s)
	hash := func() string { return Digest([]byte(ID("unique"))) }
	browser, binding, token := hash(), hash(), hash()
	var ref string
	if err := s.Write(t.Context(), p, func(tx *Tx) error {
		now := tx.Now
		if err := tx.StartSession(browser, binding, tx.Actor.Role); err != nil {
			return err
		}
		for i := range 9 {
			err := tx.ApproveTerminal(browser, binding, hash(), hash(), false)
			if i < 8 && err != nil || i == 8 && !errors.Is(err, ErrLimit) {
				t.Fatal("number of open connections", i, err)
			}
		}
		tx.Now = now.Add(time.Minute)
		if len(tx.Terminals()) != 0 {
			t.Fatal("pending ticket survived one minute")
		}
		request, code := hash(), hash()
		if err := tx.ApproveTerminal(browser, binding, request, code, true); err != nil {
			return err
		}
		tx.Now = tx.Now.Add(time.Minute)
		if _, err := tx.ExchangeTerminal(binding, request, code, hash(), true); !errors.Is(err, ErrSignIn) {
			t.Fatal("late approval")
		}
		request, code = hash(), hash()
		if err := tx.ApproveTerminal(browser, binding, request, code, true); err != nil {
			return err
		}
		tx.Now = tx.Now.Add(time.Minute - time.Microsecond)
		if _, err := tx.ExchangeTerminal(binding, request, code, hash(), false); !errors.Is(err, ErrSignIn) {
			t.Fatal("changed rights")
		}
		expires, err := tx.ExchangeTerminal(binding, request, code, token, true)
		if err != nil || !expires.Equal(now.Add(62*time.Minute)) {
			t.Fatal(expires, err)
		}
		ref = tx.Terminals()[0].ID
		tx.Now = now.Add(10 * time.Minute)
		if err := tx.ApproveTerminal(browser, binding, hash(), hash(), false); !errors.Is(err, ErrStepUp) {
			t.Fatal("stale parent approved a connection")
		}
		if err := tx.CheckTerminal(token, binding, true); err != nil {
			t.Fatal(err)
		}
		tx.Now = expires
		if err := tx.CheckTerminal(token, binding, true); !errors.Is(err, ErrSignIn) || len(tx.Terminals()) != 0 {
			t.Fatal("terminal survived deadline")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Write(t.Context(), q, func(tx *Tx) error {
		if len(tx.Terminals()) != 0 {
			t.Fatal("cross-tenant grants")
		}
		if err := tx.CheckTerminal(token, binding, true); !errors.Is(err, ErrSignIn) {
			t.Fatal("cross-tenant token")
		}
		if _, err := tx.RevokeTerminal(ref); !errors.Is(err, ErrMissing) {
			t.Fatal("cross-tenant revocation")
		}
		var count int
		if !tx.read("SELECT count(*) FROM ensemble.terminals", &count) || count != 0 {
			t.Fatal("unscoped disclosure")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
