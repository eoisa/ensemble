package core

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"
)

func database(t *testing.T) *Store {
	t.Helper()
	if testing.Short() {
		t.Skip("requires isolated PostgreSQL")
	}
	admin, url := os.Getenv("ENSEMBLE_ADMIN_URL"), os.Getenv("ENSEMBLE_DATABASE_URL")
	if admin == "" || url == "" {
		t.Skip("use make test to include PostgreSQL")
	}
	if err := Migrate(t.Context(), admin); err != nil {
		t.Fatal(err)
	}
	s, err := Open(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Pool.Close)
	return s
}
func seed(t *testing.T, s *Store) Principal {
	t.Helper()
	p := Principal{Scope{ID("tenant"), "studio"}, "alex"}
	members := []Member{{ID: "alex", Name: "Alex", Role: "admin"}, {ID: "sam", Name: "Sam", Role: "member"}, {ID: "zoe", Name: "Zoe", Role: "security"}, {ID: "bot", Name: "CI", Role: "service"}}
	if err := s.Provision(t.Context(), p.Scope, Workspace{ID: p.Space, Name: "Studio", Budget: 100_000_000, MaxWorkers: 50000, AllowLarge: true}, members); err != nil {
		t.Fatal(err)
	}
	return p
}
func TestStorageIsolation(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	q := seed(t, s)
	if err := s.Write(t.Context(), p, func(tx *Tx) error { tx.Event("", "private", "one customer"); return nil }); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := s.Pool.QueryRow(t.Context(), "SELECT count(*) FROM ensemble.events").Scan(&count); err != nil || count != 0 {
		t.Fatal("unscoped read", err, count)
	}
	if err := s.View(t.Context(), q, func(tx *Tx) error {
		if tx.Head() != 0 || len(tx.Events("", 0, 10)) != 0 {
			t.Fatal("cross-tenant read")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Write(t.Context(), p, func(tx *Tx) error { tx.exec("UPDATE ensemble.workspaces SET tenant=$1", ID("other")); return nil }); err == nil {
		t.Fatal("cross-tenant write")
	}
	if err := s.Write(t.Context(), p, func(tx *Tx) error { tx.exec("UPDATE ensemble.events SET data='{}'"); return nil }); err == nil {
		t.Fatal("modifiable audit log")
	}
	if err := s.View(t.Context(), Principal{Scope: p.Scope}, func(*Tx) error { return nil }); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
}
func TestRetryAndRollback(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	call := func(payload string) error {
		return s.Write(ctx, p, func(tx *Tx) error {
			_, err := tx.Command("same", "demo", payload, func() (Receipt, error) { tx.Event("", "changed", payload); return Receipt{ID: "test"}, nil })
			return err
		})
	}
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Go(func() {
			if err := call("single"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if !errors.Is(call("different"), ErrConflict) {
		t.Fatal("reused key ignored")
	}
	if err := s.Write(ctx, p, func(tx *Tx) error { tx.Event("", "discard", ""); return ErrInvalid }); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if err := s.View(ctx, p, func(tx *Tx) error {
		if tx.Head() != 1 {
			t.Fatal("not atomic", tx.Head())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
