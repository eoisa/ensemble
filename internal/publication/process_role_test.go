package publication

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func openPool(t *testing.T, login string, ds []core.Deployment) *core.Store {
	t.Helper()
	ctx := t.Context()
	dsn := os.Getenv("ENSEMBLE_DATABASE_URL")
	if login != "" {
		dsn = strings.Replace(dsn, "user=ensemble_runtime", "user="+login, 1)
	}
	pool, err := core.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Pool.Close)
	if login != "" {
		if err := pool.CheckPool(ctx, login, ds, true); err != nil {
			t.Fatal(err)
		}
	}
	if login != "" && len(ds) == 1 && ds[0].ProcessLogins != nil {
		expected, err := ds[0].ProcessLogins.Role(login)
		if err != nil || pool.ProcessRole() != expected || pool.HandlesTasks() || pool.HandlesPublication() {
			t.Fatal("unbound split process granted work")
		}
		missing := ds[0]
		missing.ProcessLogins = nil
		if _, err := pool.Bind(ctx, []core.Deployment{missing}); !errors.Is(err, core.ErrPoolLogin) {
			t.Fatal("split login bound without role policy", err)
		}
		if err := pool.View(ctx, core.Principal{Scope: ds[0].Scope, User: "owner"}, func(*core.Tx) error { return nil }); !errors.Is(err, core.ErrDenied) {
			t.Fatal("unbound split pool accessed member data", err)
		}
	}
	bound, err := pool.Bind(ctx, ds)
	if err != nil {
		t.Fatal(err)
	}
	return bound
}

type splitStores struct {
	api, tasks, publisher *core.Store
}

func (s splitStores) verify(t *testing.T, scope core.Scope) {
	t.Helper()
	ctx := t.Context()
	denied := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, core.ErrDenied) {
			t.Fatal("missing process denial", what, err)
		}
	}
	for expected, pool := range map[core.ProcessRole]*core.Store{core.APIProcess: s.api, core.TaskProcess: s.tasks, core.PublisherProcess: s.publisher} {
		if pool.ProcessRole() != expected || pool.HandlesTasks() != (expected == core.TaskProcess) || pool.HandlesPublication() != (expected == core.PublisherProcess) {
			t.Fatal("wrong process identity", expected)
		}
		if expected != core.APIProcess {
			denied("challenge", pool.BeginLogin(ctx, scope, strings.Repeat("a", 64)))
			denied("member", pool.View(ctx, core.Principal{Scope: scope, User: "owner"}, func(*core.Tx) error { return nil }))
		}
		if expected != core.TaskProcess {
			_, err := pool.ClaimBatch(ctx, scope, nil, 1)
			denied("claim", err)
			denied("complete", pool.Complete(ctx, core.Job{}, core.Outcome{}))
		}
		if expected != core.PublisherProcess {
			_, err := pool.NextEffect(ctx, scope)
			denied("release", err)
			d := core.Dispatch{Scope: scope}
			denied("authorize", pool.AuthorizeRelease(ctx, d))
			denied("confirm", pool.Confirm(ctx, d, core.Result{}))
		}
	}
}

// Exercise PostgreSQL's own row policies independently of Store entry
// points. The database and login names are unique to this synthetic trial.
// Even the positive controls always roll back.
func splitTransaction(t *testing.T, pool *core.Store, scope core.Scope, f func(pgx.Tx) error) error {
	t.Helper()
	ctx := t.Context()
	tx, err := pool.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT set_config('ensemble.tenant',$1,true),set_config('ensemble.space',$2,true)", scope.Tenant, scope.Space); err != nil {
		t.Fatal(err)
	}
	return f(tx)
}

func (s splitStores) verifyReports(t *testing.T, scope core.Scope) {
	t.Helper()
	ctx := t.Context()
	for role, pool := range map[core.ProcessRole]*core.Store{core.APIProcess: s.api, core.TaskProcess: s.tasks, core.PublisherProcess: s.publisher} {
		if err := splitTransaction(t, pool, scope, func(tx pgx.Tx) error {
			var sessionCount int
			var loginRole core.ProcessRole
			err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM ensemble.sessions), process_role FROM ensemble.pool_logins WHERE principal=session_user`).Scan(&sessionCount, &loginRole)
			if err != nil {
				return err
			}
			if loginRole != role || (sessionCount > 0) != (role == core.APIProcess) {
				t.Fatal("wrong session visibility", role)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if role == core.APIProcess {
			if !errors.Is(pool.ReportWorker(ctx, scope, 1, 1), core.ErrDenied) {
				t.Fatal("API reported worker slots")
			}
			continue
		}
		slots := 6
		if role == core.PublisherProcess {
			slots = 2
		}
		if err := pool.ReportWorker(ctx, scope, slots, 1); err != nil {
			t.Fatal(err)
		}
		err := splitTransaction(t, pool, scope, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "UPDATE ensemble.worker_checkins SET process_role='' WHERE process_role=$1", role)
			return err
		})
		requireSplitDenial(t, err)
	}
	if err := s.api.View(ctx, core.Principal{Scope: scope, User: "owner"}, func(tx *core.Tx) error {
		f, err := tx.Fleet("")
		if err != nil {
			return err
		}
		if !f.SeparatePublisher || f.PublisherSlots != 2 || f.ExclusiveSlots != 6 || f.Assigned != 2 || f.Recent != 2 || len(f.Items) != 2 || f.Items[0].ProcessRole == f.Items[1].ProcessRole {
			t.Fatal("role counts disagree", f.Recent, f.PublisherSlots, f.ExclusiveSlots)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func requireSplitDenial(t *testing.T, err error) {
	t.Helper()
	var denied *pgconn.PgError
	if !errors.As(err, &denied) || denied.Code != "42501" {
		t.Fatal("expected PostgreSQL process denial", err)
	}
}

func (s splitStores) verifyReleasePolicy(t *testing.T, scope core.Scope) {
	t.Helper()
	for role, pool := range map[core.ProcessRole]*core.Store{core.APIProcess: s.api, core.TaskProcess: s.tasks, core.PublisherProcess: s.publisher} {
		for _, statement := range []string{
			`UPDATE ensemble.effects SET data=data||'{"state":"dispatching"}'::jsonb`,
			`UPDATE ensemble.effects SET data=data||'{"state":"confirmed"}'::jsonb`,
			`UPDATE ensemble.effects SET data=data||'{"state":"pending","holdout":{"passed":true,"attempt":"control"}}'::jsonb`,
		} {
			err := splitTransaction(t, pool, scope, func(tx pgx.Tx) error {
				tag, err := tx.Exec(t.Context(), statement)
				if err == nil && tag.RowsAffected() != 4 {
					t.Fatal("missing publication controls")
				}
				return err
			})
			if role == core.PublisherProcess {
				if err != nil {
					t.Fatal(err)
				}
			} else {
				requireSplitDenial(t, err)
			}
		}
	}
}
