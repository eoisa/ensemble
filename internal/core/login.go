package core

import (
	"context"
	"time"
)

// The authenticated principal is unknown until callback. Only a scoped
// challenge digest is accepted here. No customer records can be read.
func (s *Store) BeginLogin(ctx context.Context, scope Scope, digest string) error {
	if s.process != Combined && s.process != APIProcess {
		return ErrDenied
	}
	if len(digest) != 64 {
		return ErrInvalid
	}
	return s.system(ctx, scope, func(t *Tx) error {
		t.exec("DELETE FROM ensemble.login_challenges WHERE expires<=$1", t.Now)
		var live int
		t.read("SELECT count(*) FROM ensemble.login_challenges", &live)
		if live >= 256 {
			return ErrLimit
		}
		t.exec("INSERT INTO ensemble.login_challenges(tenant,space,id,expires) VALUES($1,$2,$3,$4)", t.Tenant, t.Space, digest, t.Now.Add(5*time.Minute))
		return t.failure
	})
}
func (s *Store) ConsumeLogin(ctx context.Context, scope Scope, digest string) error {
	if s.process != Combined && s.process != APIProcess {
		return ErrDenied
	}
	if len(digest) != 64 {
		return ErrDenied
	}
	return s.system(ctx, scope, func(t *Tx) error {
		var claimed bool
		if !t.read("DELETE FROM ensemble.login_challenges WHERE id=$1 AND expires>$2 RETURNING true", &claimed, digest, t.Now) {
			return ErrDenied
		}
		return nil
	})
}
