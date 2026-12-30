package core

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func providerDeployment(id, key string) Deployment {
	d := deployment()
	d.ProviderKeys = map[string]string{key: id}
	d.Digest = fingerprint(d)
	return d
}

func TestProviderBindingAcrossDeploymentFiles(t *testing.T) {
	s := database(t)
	account, key := Digest([]byte(ID("account"))), Digest([]byte(ID("key")))
	d := providerDeployment(account, key)
	active := install(t, s, d, false)
	for name, other := range map[string]Deployment{
		"same credential": providerDeployment(Digest([]byte(ID("account"))), key),
		"same account":    providerDeployment(account, Digest([]byte(ID("key")))),
	} {
		t.Run(name, func(t *testing.T) {
			err := s.Configure(t.Context(), other, false)
			if !errors.Is(err, ErrConflict) {
				t.Fatal("duplicate binding", err)
			}
			if err := active.Ready(t.Context()); err != nil {
				t.Fatal("existing deployment affected", err)
			}
			if _, err = s.Bind(t.Context(), []Deployment{other}); !errors.Is(err, ErrDenied) {
				t.Fatal("failed setup left a workspace accessible", err)
			}
		})
	}
	updated := copyDeployment(d)
	updated.ProviderKeys = map[string]string{key: Digest([]byte(ID("account")))}
	if err := s.Configure(t.Context(), updated, true); !errors.Is(err, ErrConflict) {
		t.Fatal("credential was reassigned", err)
	}
	if err := active.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestProviderRegistrationRace(t *testing.T) {
	s := database(t)
	for _, sameAccount := range []bool{false, true} {
		key, account := Digest([]byte(ID("key"))), Digest([]byte(ID("account")))
		a := providerDeployment(account, key)
		if sameAccount {
			key = Digest([]byte(ID("key")))
		} else {
			account = Digest([]byte(ID("account")))
		}
		b := providerDeployment(account, key)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		var wg sync.WaitGroup
		var results [2]error
		start := make(chan struct{})
		for i, d := range []Deployment{a, b} {
			wg.Go(func() { <-start; results[i] = s.Configure(ctx, d, false) })
		}
		close(start)
		wg.Wait()
		cancel()
		successes, conflicts := 0, 0
		for _, err := range results {
			if err == nil {
				successes++
			} else if errors.Is(err, ErrConflict) {
				conflicts++
			} else {
				t.Fatal(err)
			}
		}
		if successes != 1 || conflicts != 1 {
			t.Fatal("wrong race result", results)
		}
	}
}

func TestRotateWhileAccountBusy(t *testing.T) {
	s := database(t)
	id := Digest([]byte(ID("acct")))
	old := Digest([]byte(ID("key")))
	a := providerDeployment(id, old)
	active := install(t, s, a, false)
	p := Principal{a.Scope, "admin"}
	makeMission(t, active, p, 500, false)
	price := func(Scope, Mission, Task) (Quote, error) {
		return Quote{Provider: "openai/synthetic", Account: id, Tokens: 20, MaxCost: 100, RequestsPerMinute: 1, TokensPerMinute: 20, Concurrent: 1}, nil
	}
	j, err := active.Claim(t.Context(), a.Scope, price)
	if err != nil {
		t.Fatal(err)
	}
	b := copyDeployment(a)
	b.ProviderKeys = map[string]string{Digest([]byte(ID("key"))): id}
	rotated := install(t, s, b, true)
	if err = active.Renew(t.Context(), j); !errors.Is(err, ErrConfiguration) {
		t.Fatal("old service retained access", err)
	}
	d := inspect(t, rotated, p, j.Mission.ID)
	if d.Mission.State != "paused" || d.Mission.Held != 100 || d.Expenses[0].State != "unknown" {
		t.Fatal("lost liability", d.Mission)
	}
	if err := rotated.View(t.Context(), p, func(tx *Tx) error {
		use := tx.usage(id)
		if use != (accountUse{Requests: 1, Tokens: 20, Active: 1}) {
			return fmt.Errorf("quota lost %+v", use)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	makeMission(t, rotated, p, 500, false)
	if _, err = rotated.Claim(t.Context(), p.Scope, price); !errors.Is(err, ErrIdle) {
		t.Fatal("admitted after key rotation", err)
	}
	other := providerDeployment(Digest([]byte(ID("other"))), old)
	if err = s.Configure(t.Context(), other, false); !errors.Is(err, ErrConflict) {
		t.Fatal("rotation released a retired key", err)
	}
}

func TestLegacyQuotaCannotReset(t *testing.T) {
	s := database(t)
	a := deployment()
	legacy := install(t, s, a, false)
	p := Principal{a.Scope, "admin"}
	makeMission(t, legacy, p, 500, false)
	_, err := legacy.Claim(t.Context(), p.Scope, func(Scope, Mission, Task) (Quote, error) {
		return Quote{Provider: "anthropic/synthetic", Account: "legacy", Tokens: 1, MaxCost: 100, RequestsPerMinute: 1, TokensPerMinute: 1, Concurrent: 1}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	b := copyDeployment(a)
	b.ProviderKeys = map[string]string{Digest([]byte(ID("key"))): Digest([]byte(ID("account")))}
	if err = s.Configure(t.Context(), b, true); !errors.Is(err, ErrConflict) {
		t.Fatal("forgot old commitments", err)
	}
}
