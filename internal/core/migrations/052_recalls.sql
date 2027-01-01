-- The old generation's live assignments are still present immediately
-- before fence_work. Record their identities in that same transaction.
-- Use a separate table so old missions need no rewrite or invented receipt.
CREATE TABLE ensemble.recalls (
 tenant text NOT NULL, space text NOT NULL, mission text NOT NULL,
 generation integer NOT NULL, revision integer NOT NULL, actor text NOT NULL, state text NOT NULL,
 started_at timestamptz NOT NULL, locked_at timestamptz NOT NULL, fenced_at timestamptz NOT NULL,
 assigned integer NOT NULL CHECK(assigned>=0),
 PRIMARY KEY(tenant,space,mission,generation),
 FOREIGN KEY(tenant,space,mission) REFERENCES ensemble.missions
);
-- Store the immutable membership of a stop in small sorted pages. There
-- is no per-worker status row to write until a worker or a bill returns.
CREATE TABLE ensemble.recall_pages (
 tenant text NOT NULL, space text NOT NULL, mission text NOT NULL,
 generation integer NOT NULL, last_attempt text NOT NULL, attempts text[] NOT NULL,
 CHECK (cardinality(attempts) BETWEEN 1 AND 64 AND last_attempt=attempts[cardinality(attempts)]),
 PRIMARY KEY(tenant,space,mission,generation,last_attempt),
 FOREIGN KEY(tenant,space,mission,generation) REFERENCES ensemble.recalls DEFERRABLE INITIALLY DEFERRED
);
CREATE TABLE ensemble.recalled_work (
 tenant text NOT NULL, space text NOT NULL, mission text NOT NULL,
 generation integer NOT NULL, attempt text NOT NULL,
 returned_at timestamptz, resolved_at timestamptz, resolution text,
 CHECK ((resolution IS NULL) = (resolved_at IS NULL)),
 CHECK (resolution IN ('worker','maximum')),
 PRIMARY KEY(tenant,space,mission,generation,attempt),
 CHECK (returned_at IS NOT NULL OR resolved_at IS NOT NULL),
 FOREIGN KEY(tenant,space,mission,generation) REFERENCES ensemble.recalls
);

DO $$
DECLARE tab text;
BEGIN
 FOREACH tab IN ARRAY ARRAY['recalls','recall_pages','recalled_work'] LOOP
  EXECUTE format('ALTER TABLE ensemble.%I ENABLE ROW LEVEL SECURITY',tab);
  EXECUTE format('ALTER TABLE ensemble.%I FORCE ROW LEVEL SECURITY',tab);
  EXECUTE format('CREATE POLICY workspace_boundary ON ensemble.%I
   USING (tenant=current_setting(''ensemble.tenant'', true) AND space=current_setting(''ensemble.space'', true))
   WITH CHECK (tenant=current_setting(''ensemble.tenant'', true) AND space=current_setting(''ensemble.space'', true))',tab);
  EXECUTE format('CREATE POLICY pool_boundary ON ensemble.%I AS RESTRICTIVE TO ensemble_runtime
   USING (session_user=''ensemble_runtime'' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins))
   WITH CHECK (session_user=''ensemble_runtime'' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins))',tab);
  EXECUTE format('GRANT SELECT, INSERT ON ensemble.%I TO ensemble_runtime',tab);
 END LOOP;
END $$;
GRANT UPDATE (returned_at,resolved_at,resolution) ON ensemble.recalled_work TO ensemble_runtime;
CREATE FUNCTION ensemble.keep_first_return() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF TG_OP='UPDATE' AND (
   (OLD.returned_at IS NOT NULL AND NEW.returned_at IS DISTINCT FROM OLD.returned_at)
   OR (OLD.resolved_at IS NOT NULL AND (NEW.resolved_at,NEW.resolution) IS DISTINCT FROM (OLD.resolved_at,OLD.resolution))
 ) THEN RAISE EXCEPTION 'a recall receipt cannot be revised' USING ERRCODE='42501';
 END IF;
 -- A dispatcher and an auditor can have different database logins in the
 -- same workspace. Only the original execution pool can confirm a return.
 IF (NEW.returned_at IS NOT NULL AND (TG_OP='INSERT' OR OLD.returned_at IS NULL))
   OR (NEW.resolution='worker' AND (TG_OP='INSERT' OR OLD.resolved_at IS NULL))
 THEN
  IF NOT EXISTS (
   SELECT 1 FROM ensemble.exposures x
    WHERE x.tenant=NEW.tenant AND x.space=NEW.space AND x.id=NEW.attempt
      AND x.for_mission=NEW.mission AND x.data->>'poolTag'=CASE WHEN session_user='ensemble_runtime' THEN 'shared'
        ELSE (SELECT pool_tag::text FROM ensemble.pool_logins WHERE principal=session_user) END
  ) THEN RAISE EXCEPTION 'wrong worker pool' USING ERRCODE='42501';
  END IF;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER keep_first_return BEFORE INSERT OR UPDATE ON ensemble.recalled_work
 FOR EACH ROW EXECUTE FUNCTION ensemble.keep_first_return();

-- Keep the capture on live_expiry even with cold statistics or a large
-- unrelated tenant. It runs under the workspace writer lock.
CREATE FUNCTION ensemble.capture_recall(text,text,text,integer) RETURNS integer
 LANGUAGE plpgsql VOLATILE SECURITY INVOKER SET search_path=pg_catalog
 SET enable_seqscan=off SET enable_bitmapscan=off SET enable_sort=off SET jit=off AS $$
DECLARE ids text[]; n integer;
BEGIN
 WITH targets AS MATERIALIZED (
  SELECT attempt FROM ensemble.live_leases
  WHERE tenant=$1 AND space=$2 AND mission=$3 ORDER BY lease_end
 )
 SELECT array_agg(attempt ORDER BY attempt) INTO ids FROM targets;
 n:=coalesce(cardinality(ids),0);
 INSERT INTO ensemble.recall_pages(tenant,space,mission,generation,last_attempt,attempts)
 SELECT $1,$2,$3,$4,ids[least(i+63,n)],ids[i:i+63] FROM generate_series(1,n,64) i;
 RETURN n;
END $$;
REVOKE ALL ON FUNCTION ensemble.capture_recall(text,text,text,integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ensemble.capture_recall(text,text,text,integer) TO ensemble_runtime;
