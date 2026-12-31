package core

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Never create database roles outside the private, disposable role drill.
// The cluster uses a local Unix socket. No password is involved.
func poolFixture(t *testing.T) (*Store, *pgx.Conn) {
	t.Helper()
	if os.Getenv("ISA_LOGIN_DRILL") != "yes" {
		t.Skip("make isolation")
	}
	cfg, err := pgx.ParseConfig(os.Getenv("ISA_ADMIN_URL"))
	if err != nil || cfg.User != "isa_setup" || !strings.HasPrefix(cfg.Database, "isa_drill_") ||
		!strings.HasSuffix(cfg.Host, "/.local/pg") || cfg.Port != 55439 {
		t.Fatal("requires scripts/scale isolation")
	}
	s := database(t)
	conn, err := pgx.ConnectConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	return s, conn
}
func fixtureRole(t *testing.T, conn *pgx.Conn) (string, string) {
	t.Helper()
	name := ID("isa_pool_test")
	createFixtureRole(t, conn, name)
	return name, strings.Replace(os.Getenv("ISA_DATABASE_URL"), "user=isa_runtime", "user="+name, 1)
}
func createFixtureRole(t *testing.T, conn *pgx.Conn, login string) {
	t.Helper()
	if !poolName.MatchString(login) || !strings.HasPrefix(login, "isa_pool_test_") {
		t.Fatal("unsafe name")
	}
	role := pgx.Identifier{login}.Sanitize()
	if _, err := conn.Exec(t.Context(), "CREATE ROLE "+role+" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS INHERIT"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := conn.Exec(context.Background(), "DROP ROLE IF EXISTS "+role); err != nil {
			t.Error(err)
		}
	})
	if _, err := conn.Exec(t.Context(), "GRANT isa_runtime TO "+role+" WITH INHERIT TRUE, SET FALSE"); err != nil {
		t.Fatal(err)
	}
}
func expectSQLDenied(t *testing.T, err error) {
	t.Helper()
	var db *pgconn.PgError
	if !errors.As(err, &db) || db.Code != "42501" {
		t.Fatal("expected database permission denial", err)
	}
}
func TestLoginBoundaries(t *testing.T) {
	s, conn := poolFixture(t)
	ctx, admin := t.Context(), os.Getenv("ISA_ADMIN_URL")
	a, b, c := deployment(), deployment(), deployment()
	b.Scope.Tenant = a.Tenant
	b.Scope.Space = "elsewhere"
	b.Policy.ID = b.Space
	b = copyDeployment(b)
	for _, d := range []Deployment{a, b, c} {
		install(t, s, d, false)
	}
	name, url := fixtureRole(t, conn)
	if _, err := Open(ctx, url); !errors.Is(err, ErrPoolLogin) {
		t.Fatal("unregistered login", err)
	}
	if _, err := PoolAccess(ctx, admin, "allow", name, "CASE-1", &Deployment{Scope: a.Scope, Digest: b.Digest}); !errors.Is(err, ErrConfiguration) {
		t.Fatal("wrong policy", err)
	}
	var tag string
	for range 2 {
		got, err := PoolAccess(ctx, admin, "allow", name, "CASE-1", &a)
		if err != nil || !got.IdentityMatches || got.Login != name || got.Space != a.Space || got.Tenant != a.Tenant || got.RetiredAt != nil || len(got.PoolTag) != 36 || tag != "" && tag != got.PoolTag {
			t.Fatal(got, err)
		}
		tag = got.PoolTag
	}
	if _, err := PoolAccess(ctx, admin, "allow", name, "CASE-1", &b); !errors.Is(err, ErrConflict) {
		t.Fatal("login was reassigned", err)
	}
	pool, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Pool.Close()
	if err := pool.CheckPool(ctx, name, []Deployment{a}, true); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		s     *Store
		login string
		d     []Deployment
		serve bool
	}{
		{pool, "", []Deployment{a}, true}, {s, name, []Deployment{a}, true}, {pool, name, []Deployment{c}, true}, {pool, name, []Deployment{a, b}, true}, {pool, name, []Deployment{a}, false},
	} {
		if err := test.s.CheckPool(ctx, test.login, test.d, test.serve); !errors.Is(err, ErrPoolLogin) {
			t.Fatal("wrong process", err)
		}
	}
	bound, err := pool.Bind(ctx, []Deployment{a})
	if err != nil {
		t.Fatal(err)
	}
	if bound.poolTag != tag || bound.instance != pool.instance || s.poolTag != "shared" {
		t.Fatal("executor identity lost or switched")
	}
	if _, err := pool.Bind(ctx, []Deployment{b}); err == nil {
		t.Fatal("wrong binding")
	}
	if err := bound.ReportWorker(ctx, a.Scope, 4, 0); err != nil {
		t.Fatal(err)
	}
	p := Principal{a.Scope, "member"}
	id := makeMission(t, bound, p, 2500, false)
	if d := inspect(t, bound, p, id); d.Mission.ID != id {
		t.Fatal(d.Mission)
	}
	raw, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close(ctx)
	for _, d := range []Deployment{b, c, a} {
		if _, err := raw.Exec(ctx, "SELECT set_config('isa.tenant',$1,false),set_config('isa.space',$2,false)", d.Tenant, d.Space); err != nil {
			t.Fatal(err)
		}
		var count int
		if err := raw.QueryRow(ctx, "SELECT count(*) FROM isa.members").Scan(&count); err != nil {
			t.Fatal(err)
		}
		if d.Scope == a.Scope {
			if count != len(a.Members) {
				t.Fatal("valid access denied", count)
			}
		} else {
			if count != 0 {
				t.Fatal("cross-scope access", d.Scope, count)
			}
			_, err := raw.Exec(ctx, `INSERT INTO isa.threads(tenant,space,id,data) VALUES ($1,$2,'x','{"id":"x"}')`, d.Tenant, d.Space)
			expectSQLDenied(t, err)
			tag, err := raw.Exec(ctx, "UPDATE isa.members SET data=data")
			if err != nil || tag.RowsAffected() != 0 {
				t.Fatal("cross-scope update", tag, err)
			}
		}
	}
	// A different login for this same workspace cannot confirm a stopped
	// worker, even with its correct attempt ID and the privilege to write
	// receipts for its own jobs.
	central, err := s.Bind(ctx, []Deployment{a})
	if err != nil {
		t.Fatal(err)
	}
	claim := take(t, central, p, 5)
	runCommand(t, central, p, id, Control{Action: "pause"})
	_, err = raw.Exec(ctx, `INSERT INTO isa.recalled_work(tenant,space,mission,generation,attempt,returned_at)
 VALUES($1,$2,$3,2,$4,clock_timestamp())`, a.Tenant, a.Space, id, claim.Task.Attempt)
	expectSQLDenied(t, err)
	if err = central.ReturnRecalled(ctx, []Job{claim}); err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(ctx, `UPDATE isa.recalled_work SET returned_at=clock_timestamp() WHERE attempt=$1`, claim.Task.Attempt)
	expectSQLDenied(t, err)
	for _, label := range []string{"", "shared", ID("pool")} {
		_, err := raw.Exec(ctx, `INSERT INTO isa.exposures(tenant,space,id,data)
         VALUES($1,$2,'x',jsonb_build_object('poolTag',$3::text))`, a.Tenant, a.Space, label)
		expectSQLDenied(t, err)
		_, err = raw.Exec(ctx, `INSERT INTO isa.worker_checkins(tenant,space,executor,pool_tag,config_version,incarnation,slots,shared,assigned)
  VALUES($1,$2,'executor_00000000000000000000000000000000',$3,1,'',4,false,0)`, a.Tenant, a.Space, label)
		expectSQLDenied(t, err)
	}
	for _, sql := range []string{"UPDATE isa.worker_checkins SET pool_tag='shared'", "UPDATE isa.worker_checkins SET seen_at=clock_timestamp()+interval '1 hour'"} {
		_, err := raw.Exec(ctx, sql)
		expectSQLDenied(t, err)
	}
	if tag, err := raw.Exec(ctx, "DELETE FROM isa.worker_checkins"); err != nil || tag.RowsAffected() != 0 {
		t.Fatal("erased recent worker", tag, err)
	}
	for _, sql := range []string{"SET ROLE isa_runtime", "SELECT approval FROM isa.pool_logins", "DELETE FROM isa.pool_logins",
		"UPDATE isa.pool_logins SET retired_at=NULL"} {
		_, err := raw.Exec(ctx, sql)
		expectSQLDenied(t, err)
	}
	for range 2 {
		rec, err := PoolAccess(ctx, admin, "revoke", name, "CASE-2", nil)
		if err != nil || rec.RetiredAt == nil || rec.Retirement == nil || *rec.Retirement != "CASE-2" {
			t.Fatal(rec, err)
		}
	}
	if err := bound.ReportWorker(ctx, a.Scope, 4, 1); err == nil {
		t.Fatal("retired worker could still report")
	}
	if err := bound.Ready(ctx); err == nil {
		t.Fatal("retired login ready")
	}
	var n int
	if err := raw.QueryRow(ctx, "SELECT count(*) FROM isa.members").Scan(&n); err != nil || n != 0 {
		t.Fatal("continued access", n, err)
	}
	if _, err := PoolAccess(ctx, admin, "allow", name, "CASE-1", &a); !errors.Is(err, ErrConflict) {
		t.Fatal("reactivation", err)
	}
}

func TestLoginRetirement(t *testing.T) {
	s, admin := poolFixture(t)
	ctx, url := t.Context(), os.Getenv("ISA_ADMIN_URL")
	a, b := deployment(), deployment()
	install(t, s, a, false)
	install(t, s, b, false)
	issue := func(d Deployment) (string, *Store) {
		name, uri := fixtureRole(t, admin)
		if _, err := PoolAccess(ctx, url, "allow", name, "APPROVED", &d); err != nil {
			t.Fatal(err)
		}
		access, err := Open(ctx, uri)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(access.Pool.Close)
		bound, err := access.Bind(ctx, []Deployment{d})
		if err != nil {
			t.Fatal(err)
		}
		return name, bound
	}
	first, active := issue(a)
	second, isolated := issue(b)
	if err := s.Configure(ctx, a, true); err != nil {
		t.Fatal(err)
	}
	if err := active.Ready(ctx); err != nil {
		t.Fatal("no-op sync retired login", err)
	}
	updated := copyDeployment(a)
	install(t, s, updated, true)
	retired := func(login string, db *Store, why string) {
		t.Helper()
		if err := db.Ready(ctx); err == nil {
			t.Fatal("old pool remained authorized")
		}
		got, err := PoolAccess(ctx, url, "show", login, "", nil)
		if err != nil || got.Retirement == nil || *got.Retirement != why || got.RetiredAt == nil {
			t.Fatal("missing retirement", got, err)
		}
	}
	retired(first, active, "policy-change")
	if err := isolated.Ready(ctx); err != nil {
		t.Fatal("unrelated workspace changed", err)
	}
	_, current := issue(updated)
	if err := s.QuarantineRestore(ctx, b.Scope, "RESTORE"); err != nil {
		t.Fatal(err)
	}
	retired(second, isolated, "restore")
	if err := current.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	next, _ := fixtureRole(t, admin)
	if _, err := PoolAccess(ctx, url, "allow", next, "NEW", &b); !errors.Is(err, ErrConfiguration) {
		t.Fatal("grant in recovery", err)
	}
	// Same login text, distinct PostgreSQL identity.
	name, uri := fixtureRole(t, admin)
	if _, err := PoolAccess(ctx, url, "allow", name, "ORIGINAL", &updated); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "DROP ROLE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	createFixtureRole(t, admin, name)
	got, err := PoolAccess(ctx, url, "show", name, "", nil)
	if err != nil || got.IdentityMatches {
		t.Fatal("reused role", got, err)
	}
	if _, err := Open(ctx, uri); !errors.Is(err, ErrPoolLogin) {
		t.Fatal("replacement admitted", err)
	}
	raw, err := pgx.Connect(ctx, uri)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close(ctx)
	if _, err := raw.Exec(ctx, "SELECT set_config('isa.tenant',$1,false),set_config('isa.space',$2,false)", updated.Tenant, updated.Space); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := raw.QueryRow(ctx, "SELECT count(*) FROM isa.members").Scan(&rows); err != nil || rows != 0 {
		t.Fatal("identity reused", rows, err)
	}
	if _, err := PoolAccess(ctx, url, "allow", name, "ORIGINAL", &updated); !errors.Is(err, ErrConflict) {
		t.Fatal("stale registration", err)
	}
	if _, err := PoolAccess(ctx, url, "revoke", name, "DISABLED", nil); err != nil {
		t.Fatal(err)
	}
}

func TestLoginPolicies(t *testing.T) {
	s, conn := poolFixture(t)
	ctx, url := t.Context(), os.Getenv("ISA_ADMIN_URL")
	// Every later application table needs both independent policies.
	var total, covered int
	if err := conn.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE c.relrowsecurity AND c.relforcerowsecurity
   AND EXISTS(SELECT 1 FROM pg_policy p WHERE p.polrelid=c.oid AND p.polname='workspace_boundary' AND p.polpermissive)
   AND EXISTS(SELECT 1 FROM pg_policy p WHERE p.polrelid=c.oid AND p.polname='pool_boundary' AND NOT p.polpermissive AND p.polwithcheck IS NOT NULL))
   FROM pg_class c WHERE c.relnamespace='isa'::regnamespace AND c.relkind IN ('r','p')
     AND c.relname NOT IN ('migrations','pool_logins','retired_ids')`).Scan(&total, &covered); err != nil || total < 35 || total != covered {
		t.Fatal("policy coverage", total, covered, err)
	}
	t.Logf("Independent workspace and authenticated login policies on %d data tables", total)
	for _, stmt := range []string{
		"DROP POLICY pool_boundary ON isa.posts",
		"DROP POLICY api_process ON isa.sessions",
		"DROP POLICY api_process ON isa.forum_samples",
		"DROP POLICY open_review ON isa.forum_samples",
		"GRANT UPDATE(reviewer) ON isa.forum_samples TO isa_runtime",
		"GRANT UPDATE(source,attempt) ON isa.forum_samples TO isa_runtime",
		"REVOKE UPDATE(edge) ON isa.forum_positions FROM isa_runtime",
		"GRANT UPDATE(reviewer) ON isa.forum_positions TO isa_runtime",
		"DROP POLICY api_process ON isa.forum_positions",
		"REVOKE UPDATE(finished_at) ON isa.forum_samples FROM isa_runtime",
		"GRANT INSERT(decision) ON isa.forum_samples TO isa_runtime",
		"DROP POLICY visible_post ON isa.posts",
		"DROP POLICY visible_thread ON isa.threads",
		"DROP POLICY visible_challenge ON isa.objections",
		"DROP POLICY public_events ON isa.events",
		"DROP POLICY api_process ON isa.releases",
		"DROP POLICY case_read ON isa.incidents",
		"DROP POLICY mirror_insert ON isa.incident_blocks",
		"ALTER TABLE isa.incidents DISABLE TRIGGER sync_incident_blocks",
		"GRANT DELETE ON isa.incident_blocks TO isa_runtime",
		"DROP POLICY release_insert ON isa.effects",
		"DROP POLICY release_update ON isa.effects",
		"DROP POLICY checkin_process_update ON isa.worker_checkins",
		"DROP TRIGGER guard_owner_receipt ON isa.effects",
		"GRANT UPDATE(process_role) ON isa.pool_logins TO isa_runtime",
		"DROP POLICY pool_boundary ON isa.live_leases",
		"DROP POLICY pool_boundary ON isa.recall_pages",
		"GRANT UPDATE ON isa.recalls TO isa_runtime",
		"GRANT UPDATE(attempt) ON isa.recalled_work TO isa_runtime",
		"ALTER FUNCTION isa.capture_recall(text,text,text,integer) SECURITY DEFINER",
		"ALTER FUNCTION isa.keep_first_return() RESET search_path",
		"ALTER FUNCTION isa.task_lease_change() RESET ALL",
		"ALTER TABLE isa.recalled_work DISABLE TRIGGER keep_first_return",
		"ALTER VIEW isa.live_tasks SET (security_invoker=false)",
		"GRANT UPDATE ON isa.live_tasks TO isa_runtime",
		"ALTER TABLE isa.tasks DISABLE TRIGGER task_lease_update",
		"ALTER FUNCTION isa.task_lease_change() SECURITY DEFINER",
		"ALTER FUNCTION isa.task_clock(text,text,text,text,text,integer) SECURITY DEFINER",
		"ALTER FUNCTION isa.fence_work(text,text,text,integer,boolean) RESET search_path",
		"ALTER FUNCTION isa.record_model_starts(text,text,text[],timestamptz) SECURITY DEFINER",
		"DROP POLICY executor_pool ON isa.exposures",
		"ALTER TABLE isa.reviews NO FORCE ROW LEVEL SECURITY",
		"CREATE TABLE isa.new_work(tenant text,space text,id text)",
		"ALTER TABLE isa.pool_logins DISABLE ROW LEVEL SECURITY",
		"GRANT UPDATE ON isa.pool_logins TO isa_runtime",
		"GRANT SELECT(value) ON isa.retired_ids TO isa_runtime",
		"GRANT EXECUTE ON FUNCTION isa.reject_retired() TO isa_runtime",
		"ALTER TABLE isa.workspaces DISABLE TRIGGER reject_retired",
	} {
		trial, err := conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := trial.Exec(ctx, stmt); err != nil {
			_ = trial.Rollback(ctx)
			t.Fatal(err)
		}
		err = verifyBoundaries(ctx, trial)
		if rollback := trial.Rollback(ctx); rollback != nil {
			t.Fatal(rollback)
		}
		if err == nil || !strings.Contains(err.Error(), "missing database") {
			t.Fatal(stmt, err)
		}
	}
	if err := verifyBoundaries(ctx, conn); err != nil {
		t.Fatal(err)
	}
	d := deployment()
	install(t, s, d, false)
	name, _ := fixtureRole(t, conn)
	if _, err := conn.Exec(ctx, "GRANT isa_runtime TO "+pgx.Identifier{name}.Sanitize()+" WITH SET TRUE"); err != nil {
		t.Fatal(err)
	}
	if _, err := PoolAccess(ctx, url, "allow", name, "WRONG", &d); !errors.Is(err, ErrPoolLogin) {
		t.Fatal("excess role rights", err)
	}
	if _, err := PoolAccess(ctx, os.Getenv("ISA_DATABASE_URL"), "allow", name, "RUNTIME", &d); !errors.Is(err, ErrDenied) {
		t.Fatal("non-owner approved", err)
	}
}

// Exercise the fallback with a real ACL change inside the disposable drill
// database. Leave the cluster, role memberships and other databases alone.
func TestLoginLockVisibility(t *testing.T) {
	s, admin := poolFixture(t)
	ctx := t.Context()
	if !s.stopHints {
		t.Fatal("expected ordinary PostgreSQL monitoring privileges in the drill")
	}
	p := seed(t, s)
	id := makeMission(t, s, p, Micro, false)
	if _, err := admin.Exec(ctx, "REVOKE SELECT ON pg_catalog.pg_locks FROM PUBLIC"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "GRANT SELECT ON pg_catalog.pg_locks TO PUBLIC"); err != nil {
			t.Error(err)
		}
	})
	limited, err := Open(ctx, os.Getenv("ISA_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer limited.Pool.Close()
	if limited.stopHints {
		t.Fatal("unreadable pg_locks was enabled")
	}
	if _, err = limited.Pool.Exec(ctx, "SELECT 1 FROM pg_catalog.pg_locks LIMIT 0"); err == nil {
		t.Fatal("lock metadata still accessible")
	}
	watch := []Watch{{Mission: id, Revision: 1, Generation: 1}}
	if stopped, err := limited.Revoked(ctx, p.Scope, watch); err != nil || len(stopped) != 0 {
		t.Fatal("unexpected cancellation", stopped, err)
	}
	runCommand(t, limited, p, id, Control{Action: "pause"})
	if stopped, err := limited.Revoked(ctx, p.Scope, watch); err != nil || len(stopped) != 1 || stopped[0] != watch[0] {
		t.Fatal("missing durable stop", stopped, err)
	}
}
