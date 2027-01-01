package core

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// One backend sees the same user ID in both workspaces. Reuse prepared
// plans, switch scopes, suspend one identity and check the other again.
func TestViewIdentityReuse(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	a, b := seed(t, s), seed(t, s)
	owner := b
	a.User, b.User = "sam", "sam"
	mustWrite(t, s, owner, func(tx *Tx) error {
		tx.Workspace.Budget--
		tx.exec(`UPDATE ensemble.members SET data=data || '{"role":"security"}'::jsonb WHERE id='sam'`)
		return tx.failure
	})
	cfg := s.Pool.Config()
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	reader := &Store{Pool: pool}
	probe := func(p Principal, role string, budget int64) {
		t.Helper()
		called := false
		err := reader.View(ctx, p, func(tx *Tx) error {
			called = true
			if tx.Actor.ID != p.User || tx.Actor.Role != role || tx.Workspace.Budget != budget || tx.Now.IsZero() {
				t.Fatalf("wrong identity for view %s", role)
			}
			var live bool
			if !tx.read(`SELECT current_setting('ensemble.tenant')=$1 AND current_setting('ensemble.space')=$2 AND
				current_setting('transaction_read_only')='on' AND current_setting('transaction_isolation')='repeatable read'`, &live, p.Tenant, p.Space) || !live {
				t.Fatal("wrong session boundary")
			}
			return tx.failure
		})
		if role == "" {
			if called || !errors.Is(err, ErrDenied) {
				t.Fatal("missing or inactive member could open a view", err)
			}
		} else if err != nil || !called {
			t.Fatal("lost access", err)
		}
	}
	for i := 0; i < 10; i++ {
		probe(a, "member", 100_000_000)
		probe(b, "security", 99_999_999)
	}
	probe(Principal{Scope: a.Scope, User: "unknown"}, "", 0)
	probe(Principal{Scope: Scope{Tenant: ID("tenant"), Space: a.Space}, User: a.User}, "", 0)
	for _, state := range []string{`{"suspended":true}`, `{"suspended":false,"disabled":true}`} {
		mustWrite(t, s, owner, func(tx *Tx) error {
			tx.exec(`UPDATE ensemble.members SET data=data || $1::jsonb WHERE id='sam'`, state)
			return tx.failure
		})
		probe(b, "", 0)
		probe(a, "member", 100_000_000)
	}
	var unscoped int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ensemble.members`).Scan(&unscoped); err != nil || unscoped != 0 {
		t.Fatal("leaked scope after a view", err)
	}
}

func TestViewIdentityBatch(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	for _, fail := range []bool{false, true} {
		err := pgx.BeginTxFunc(t.Context(), s.Pool, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(db pgx.Tx) error {
			probe := &detailProbe{Tx: db, breakLast: fail}
			tx := Tx{Scope: p.Scope, ctx: t.Context(), db: probe}
			workspace, member, err := tx.viewIdentity(p.User, "SELECT data FROM ensemble.workspaces", nil)
			if len(probe.sizes) != 1 || probe.sizes[0] != 5 {
				t.Fatal("expected one ordered batch", probe.sizes)
			}
			if !fail && (!workspace || !member || tx.Actor.ID != p.User || tx.Now.IsZero()) {
				t.Fatal("missing view fields", err)
			}
			return err
		})
		if (err != nil) != fail {
			t.Fatal("unexpected batch outcome", err)
		}
	}
}
