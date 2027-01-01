-- Request and token capacity is consumed at admission. Only a settlement
-- releases concurrency. A one-second rollup and an exact raw edge preserve
-- the original rolling-minute rule even at microsecond boundaries.
ALTER TABLE ensemble.expenses NO FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.expenses ADD COLUMN reserved_at timestamptz;
CREATE FUNCTION ensemble.expense_time() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
BEGIN
 IF TG_OP='UPDATE' AND (
   (OLD.tenant,OLD.space,OLD.mission,OLD.id,OLD.data->>'account',OLD.data->>'tokens',
    OLD.data->>'reserved',OLD.data->>'attempt',OLD.data->>'task',OLD.data->>'provider')
      IS DISTINCT FROM
   (NEW.tenant,NEW.space,NEW.mission,NEW.id,NEW.data->>'account',NEW.data->>'tokens',
    NEW.data->>'reserved',NEW.data->>'attempt',NEW.data->>'task',NEW.data->>'provider')
   OR (OLD.reserved_at IS NOT NULL AND OLD.reserved_at<>(NEW.data->>'at')::timestamptz)) THEN
     RAISE EXCEPTION 'a quota reservation cannot be reassigned';
 END IF;
 NEW.reserved_at:=(NEW.data->>'at')::timestamptz;
 RETURN NEW;
END $$;
CREATE TRIGGER expense_time BEFORE INSERT OR UPDATE ON ensemble.expenses
 FOR EACH ROW EXECUTE FUNCTION ensemble.expense_time();
UPDATE ensemble.expenses SET reserved_at=NULL;
ALTER TABLE ensemble.expenses ALTER COLUMN reserved_at SET NOT NULL;
CREATE INDEX account_window ON ensemble.expenses(tenant,space,(data->>'account'),reserved_at);
CREATE INDEX expense_page ON ensemble.expenses(tenant,space,mission,reserved_at DESC,id DESC);

CREATE TABLE ensemble.account_load (
 tenant text NOT NULL,space text NOT NULL,account text NOT NULL,
 active bigint NOT NULL CHECK(active>=0),
 PRIMARY KEY(tenant,space,account),
 FOREIGN KEY(tenant,space) REFERENCES ensemble.workspaces
);
CREATE TABLE ensemble.account_seconds (
 tenant text NOT NULL,space text NOT NULL,account text NOT NULL,
 bucket timestamptz NOT NULL,
 requests bigint NOT NULL CHECK(requests>=0),
 tokens bigint NOT NULL CHECK(tokens>=0),
 PRIMARY KEY(tenant,space,account,bucket),
 FOREIGN KEY(tenant,space) REFERENCES ensemble.workspaces
);
INSERT INTO ensemble.account_load
 SELECT tenant,space,data->>'account',count(*) FILTER(WHERE data->>'state'<>'settled')
 FROM ensemble.expenses WHERE data ? 'account' GROUP BY 1,2,3;
INSERT INTO ensemble.account_seconds
 SELECT tenant,space,data->>'account',date_trunc('second',reserved_at),count(*),
        coalesce(sum((data->>'tokens')::bigint),0)
 FROM ensemble.expenses WHERE data ? 'account' GROUP BY 1,2,3,4;
ALTER TABLE ensemble.expenses FORCE ROW LEVEL SECURITY;
DO $$
DECLARE tab text;
BEGIN
 FOREACH tab IN ARRAY ARRAY['account_load','account_seconds']
 LOOP
   EXECUTE format('ALTER TABLE ensemble.%I ENABLE ROW LEVEL SECURITY',tab);
   EXECUTE format('ALTER TABLE ensemble.%I FORCE ROW LEVEL SECURITY',tab);
   EXECUTE format('CREATE POLICY workspace_boundary ON ensemble.%I
       USING (tenant=current_setting(''ensemble.tenant'', true) AND space=current_setting(''ensemble.space'', true))
       WITH CHECK (tenant=current_setting(''ensemble.tenant'', true) AND space=current_setting(''ensemble.space'', true))',tab);
   EXECUTE format('GRANT SELECT, INSERT, UPDATE ON ensemble.%I TO ensemble_runtime',tab);
 END LOOP;
END $$;

CREATE FUNCTION ensemble.count_expense_inserts() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
BEGIN
 IF NOT EXISTS (SELECT 1 FROM issued WHERE data ? 'account') THEN RETURN NULL; END IF;
 INSERT INTO ensemble.account_load AS a
   SELECT tenant,space,data->>'account',count(*) FILTER(WHERE data->>'state'<>'settled')
   FROM issued WHERE data ? 'account' GROUP BY 1,2,3
 ON CONFLICT(tenant,space,account) DO UPDATE SET active=a.active+excluded.active;
 INSERT INTO ensemble.account_seconds AS s
   SELECT tenant,space,data->>'account',date_trunc('second',reserved_at),count(*),
          coalesce(sum((data->>'tokens')::bigint),0)
   FROM issued WHERE data ? 'account' GROUP BY 1,2,3,4
 ON CONFLICT(tenant,space,account,bucket) DO UPDATE SET
   requests=s.requests+excluded.requests,tokens=s.tokens+excluded.tokens;
 RETURN NULL;
END $$;
CREATE FUNCTION ensemble.count_expense_updates() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
BEGIN
 IF NOT EXISTS (SELECT 1 FROM revised WHERE data ? 'account') THEN RETURN NULL; END IF;
 WITH shifts AS (
    SELECT tenant,space,data->>'account' AS account,-1 AS n FROM prior
      WHERE data ? 'account' AND data->>'state'<>'settled'
    UNION ALL
    SELECT tenant,space,data->>'account',1 FROM revised
      WHERE data ? 'account' AND data->>'state'<>'settled'
 ), delta AS (
   SELECT tenant,space,account,sum(n) AS active FROM shifts GROUP BY 1,2,3
 )
 UPDATE ensemble.account_load a SET active=a.active+d.active FROM delta d
    WHERE (a.tenant,a.space,a.account)=(d.tenant,d.space,d.account) AND d.active<>0;
 RETURN NULL;
END $$;
CREATE TRIGGER count_expense_inserts AFTER INSERT ON ensemble.expenses
 REFERENCING NEW TABLE AS issued FOR EACH STATEMENT EXECUTE FUNCTION ensemble.count_expense_inserts();
CREATE TRIGGER count_expense_updates AFTER UPDATE ON ensemble.expenses
 REFERENCING OLD TABLE AS prior NEW TABLE AS revised FOR EACH STATEMENT EXECUTE FUNCTION ensemble.count_expense_updates();
