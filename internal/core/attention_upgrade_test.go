package core

import (
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Exercise upgrades on populated tables. scripts/scale provides an empty
// throwaway database. Keep the whole exercise in a rollback transaction.
func TestAttentionUpgrade(t *testing.T) {
	if os.Getenv("ISA_UPGRADE_TEST") != "yes" {
		t.Skip("make scale")
	}
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, os.Getenv("ISA_ADMIN_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var empty bool
	if err = tx.QueryRow(ctx, `SELECT to_regnamespace('isa') IS NULL`).Scan(&empty); err != nil || !empty {
		t.Fatal("requires an empty test database", err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		sql, err := migrations.ReadFile("migrations/" + f.Name())
		if err != nil {
			t.Fatal(err)
		}
		exec(string(sql))
		if strings.HasPrefix(f.Name(), "034_") {
			exec(`INSERT INTO isa.workspaces(tenant,space,data)
    SELECT n,'studio','{"id":"studio","budget":300,"spent":0,"held":120}'::jsonb
    FROM unnest(ARRAY['alpha','beta']) n;
    INSERT INTO isa.missions(tenant,space,id,data)
    SELECT tenant,space,'one',jsonb_build_object('id','one','state','paused','owner',tenant,
       'created',now(),'updated',now(),'expires',now()+interval '10 minutes','revision',1,'generation',2)
    FROM isa.workspaces;
    INSERT INTO isa.decisions(tenant,space,id,mission,data)
    SELECT tenant,space,'offer_'||n,id,jsonb_build_object('id','offer_'||n,'mission',id,'state','pending',
      'revision',1,'generation',n,'expires',now() + interval '20 minutes')
    FROM isa.missions CROSS JOIN generate_series(1,2) n WHERE n=1 OR tenant='alpha';
    INSERT INTO isa.expenses(tenant,space,id,mission,data)
    SELECT tenant,space,'bill_'||n,id,jsonb_build_object('id','bill_'||n,'mission',id,
       'state',CASE WHEN n=3 THEN 'settled' ELSE 'unknown' END,'reserved',60,'at',now())
    FROM isa.missions CROSS JOIN generate_series(1,3) n WHERE tenant='beta';
    INSERT INTO isa.effects(tenant,space,id,mission,data)
    SELECT tenant,space,'write',id,jsonb_build_object('id','write','mission',id,'state','unknown','target','1-change')
    FROM isa.missions WHERE tenant='beta'`)
		}
		if strings.HasPrefix(f.Name(), "058_") {
			// Two customers deliberately share a case key. Only the live
			// mission holds should enter the restricted process projection.
			exec(`INSERT INTO isa.threads(tenant,space,id,data)
 SELECT tenant,space,'private',jsonb_build_object('id','private','title','Sensitive','private',true,'created',now())
 FROM isa.workspaces;
 INSERT INTO isa.posts(tenant,space,id,data)
 SELECT tenant,space,'input',jsonb_build_object('id','input','thread','private','text','Retained confidentially','created',now())
 FROM isa.workspaces;
 INSERT INTO isa.incidents(tenant,space,id,data)
 SELECT tenant,space,v.ticket,jsonb_build_object('id',v.ticket,'source','input','actor','admin',
  'reason','Private case details','state',v.state,'created',now(),
  'missions',CASE WHEN v.ticket='notice' THEN '[]'::jsonb ELSE jsonb_build_array('one',tenant) END)
 FROM isa.workspaces CROSS JOIN (VALUES('current','open'),('past','closed'),('notice','open')) v(ticket,state)`)
		}
		if strings.HasPrefix(f.Name(), "062_") {
			// These legacy rows predate the lookup column. Include identical
			// provider references in both workspaces, free work and manual
			// notes which are not bytea literals.
			exec(`INSERT INTO isa.expenses(tenant,space,id,mission,data)
 SELECT tenant,space,'response_'||n,id,jsonb_build_object('id','response_'||n,'mission',id,
  'attempt','response_'||n,'task','worker','provider',CASE WHEN n=4 THEN 'local/test' ELSE 'openai/test' END,
  'state','settled','at',now(),'reserved',10,'input',20,'charged',CASE WHEN n=2 THEN 0 ELSE 4 END,
  'reference',CASE WHEN n=3 THEN 'manual'||chr(92)||'note' ELSE 'resp_shared' END)
 FROM isa.missions CROSS JOIN generate_series(1,4) n`)
		}
		if strings.HasPrefix(f.Name(), "061_") {
			exec(`UPDATE isa.missions SET data=data||jsonb_build_object('snapshot',tenant||'_source',
     'withheldThrough',CASE WHEN tenant='beta' THEN 1 ELSE 0 END)`)
		}
		if strings.HasPrefix(f.Name(), "041_") {
			exec(`INSERT INTO isa.tasks(tenant,space,id,mission,data)
    SELECT tenant,space,'worker',id,jsonb_build_object('id','worker','mission',id,'revision',1,
      'role','analyst','attempt',tenant||'_attempt','state','running','epoch',7,'partial',96,
      'until',now()+interval '20 seconds','readyAt',now(),'created',now())
    FROM isa.missions`)
		}
	}
	if err = verifyBoundaries(ctx, tx); err != nil {
		t.Fatal(err)
	}
	// Verify the complete installed schema, including tables added after
	// the historical fixtures. An earlier pause is not a witnessed stop.
	var ok bool
	err = tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM isa.recalls)
    AND NOT EXISTS(SELECT FROM isa.recall_pages)
    AND NOT EXISTS(SELECT FROM isa.recalled_work)
    AND NOT EXISTS(SELECT FROM isa.missions WHERE data?'lastRecall')`).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("upgrade fabricated a stop receipt", err)
	}
	err = tx.QueryRow(ctx, `SELECT count(*)=2 AND bool_and(id='worker' AND epoch=7
    AND attempt=tenant||'_attempt' AND partial=96 AND lease_end=now()+interval '20 seconds') FROM isa.live_leases`).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("live lease backfill lost or crossed workspaces", err)
	}
	err = tx.QueryRow(ctx, `SELECT count(*)=2 AND bool_and(touched_at=now()) FROM isa.missions`).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("mission date backfill", err)
	}
	err = tx.QueryRow(ctx, `SELECT count(*)=2 AND bool_and(owner_id=tenant AND state='paused' AND opened_at=now() AND (
  (tenant='alpha' AND source_id='alpha_source' AND priority=3 AND due_at=now()+interval '10 minutes' AND bills=0 AND bill_limit=0 AND writes=0) OR
  (tenant='beta' AND source_id='' AND priority=1 AND due_at IS NULL AND bills=2 AND bill_limit=120 AND writes=1)))
  FROM isa.owner_attention`).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("backfill lost or crossed workspaces", err)
	}
	// Execute the upgraded control operation as the restricted service
	// user. The two workspaces intentionally share mission and task IDs.
	exec("SET LOCAL SESSION AUTHORIZATION isa_runtime")
	exec("SELECT set_config('isa.tenant','alpha',true),set_config('isa.space','studio',true)")
	err = tx.QueryRow(ctx, `SELECT count(*)=4 AND count(response_digest)=1 AND
  bool_and(tenant='alpha' AND ((id='response_1' AND response_digest=sha256('resp_shared'::bytea)) OR
    (id<>'response_1' AND response_digest IS NULL)))
 FROM isa.expenses WHERE id LIKE 'response_%'`).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("response digest upgrade leaked, omitted or indexed an ineligible reference", err)
	}
	// Change the source without changing the open decision's deadline.
	exec(`UPDATE isa.missions SET data=data||'{"snapshot":"revised_source"}'::jsonb WHERE id='one'`)
	err = tx.QueryRow(ctx, `SELECT count(*)=1 AND bool_and(source_id='revised_source'
      AND due_at=now()+interval '10 minutes') FROM isa.owner_attention`).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("changing the source moved a pending deadline", err)
	}
	// Real customer keys on both sides of the migration, including an
	// independently resolvable active hold with the same case ID.
	err = tx.QueryRow(ctx, `SELECT count(*)=1 AND bool_and(ticket='current' AND affected='["one","alpha"]'::jsonb)
 FROM isa.incident_blocks`).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("wrong workspace hold backfill", err)
	}
	exec(`UPDATE isa.incidents SET data=data||jsonb_build_object('state','closed','resolvedAt',now()) WHERE id='current'`)
	err = tx.QueryRow(ctx, `SELECT count(*)=1 AND bool_and(affected='[]'::jsonb) FROM isa.incident_blocks`).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("pre-migration case was not cleared", err)
	}
	exec("SELECT set_config('isa.tenant','beta',true)")
	err = tx.QueryRow(ctx, `SELECT count(*)=1 AND bool_and(ticket='current' AND affected='["one","beta"]'::jsonb) FROM isa.incident_blocks`).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("unrelated workspace lost its hold", err)
	}
	exec("SELECT set_config('isa.tenant','alpha',true)")
	err = tx.QueryRow(ctx, `SELECT count(*)=1 AND bool_and(tenant='alpha'
    AND (data->>'partial')::int=96 AND (data->>'until')::timestamptz=now()+interval '20 seconds')
    AND isa.task_clock('beta','studio','worker','one','beta_attempt',7) IS NULL
    AND isa.task_clock('alpha','studio','worker','one','alpha_attempt',8) IS NULL
    AND isa.task_clock('alpha','studio','worker','other','alpha_attempt',7) IS NULL
    FROM isa.live_tasks`).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("live task view lost an active clock or exposed a foreign one", err)
	}
	exec("SELECT isa.fence_work('beta','studio','one',1,true)")
	exec("SELECT isa.fence_work('alpha','studio','one',1,false)")
	exec("RESET SESSION AUTHORIZATION")
	err = tx.QueryRow(ctx, `SELECT
     (SELECT count(*)=1 AND bool_and(tenant='beta') FROM isa.live_leases)
     AND (SELECT count(*)=2 AND bool_and(
       (tenant='alpha' AND worker_state='ready' AND (data->>'epoch')::int=8 AND NOT data?'partial') OR
       (tenant='beta' AND worker_state='running' AND (data->>'epoch')::int=7)) FROM isa.tasks)`).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("upgraded pause crossed workspaces", err)
	}
}
