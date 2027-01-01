-- A split login is granted an immutable process role by the same offline
-- owner that binds its workspace, role OID, database OID and policy version.
-- The empty value preserves existing combined pools and restore operations.
ALTER TABLE ensemble.pool_logins
 ADD COLUMN process_role text NOT NULL DEFAULT ''
 CHECK(process_role IN ('','api','tasks','publisher'));
GRANT SELECT(process_role) ON ensemble.pool_logins TO ensemble_runtime;

-- A dedicated task or release login has no browser or terminal session
-- business. The existing tenant and active pool restrictions still apply.
DO $$
DECLARE target regclass;
BEGIN
 FOREACH target IN ARRAY ARRAY['ensemble.login_challenges'::regclass,
                                'ensemble.sessions'::regclass,
                                'ensemble.terminals'::regclass] LOOP
  EXECUTE format('CREATE POLICY api_process ON %s AS RESTRICTIVE TO ensemble_runtime
   USING (session_user=''ensemble_runtime'' OR EXISTS (
    SELECT 1 FROM ensemble.pool_logins WHERE principal=session_user AND process_role IN ('''',''api'')))',target);
 END LOOP;
END $$;

-- Task results may enqueue pending effects. A stop may make one unknown.
-- Only the release process can start a check, authorize a dispatch, or
-- record confirmation. Guard the resulting row on either UPSERT path.
DO $$
DECLARE op text;
BEGIN
 FOREACH op IN ARRAY ARRAY['INSERT','UPDATE'] LOOP
  EXECUTE format('CREATE POLICY %I ON ensemble.effects AS RESTRICTIVE FOR %s TO ensemble_runtime
    WITH CHECK ((data->>''state'') NOT IN (''checking'',''dispatching'',''confirmed'')
     OR session_user=''ensemble_runtime'' OR EXISTS (
       SELECT 1 FROM ensemble.pool_logins WHERE principal=session_user AND process_role IN ('''',''publisher'')))',
    'release_'||lower(op),op);
 END LOOP;
END $$;

-- A successful extra check returns the branch to pending. A regular task
-- login must not fabricate or replace that receipt on a pending row.
CREATE FUNCTION ensemble.guard_owner_receipt() RETURNS trigger LANGUAGE plpgsql
 SET search_path=pg_catalog,pg_temp AS $$
BEGIN
 IF session_user='ensemble_runtime' OR NOT (NEW.data ? 'holdout')
    OR (TG_OP='UPDATE' AND NEW.data->'holdout' IS NOT DISTINCT FROM OLD.data->'holdout') THEN
  RETURN NULL;
 END IF;
 IF NOT EXISTS (SELECT 1 FROM ensemble.pool_logins WHERE principal=session_user AND process_role IN ('','publisher')) THEN
  RAISE EXCEPTION 'Publication login required' USING ERRCODE='42501';
 END IF;
 RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION ensemble.guard_owner_receipt() FROM PUBLIC,ensemble_runtime;
CREATE TRIGGER guard_owner_receipt AFTER INSERT OR UPDATE ON ensemble.effects
 FOR EACH ROW EXECUTE FUNCTION ensemble.guard_owner_receipt();

-- Reporting a publisher as a spare task slot could send an operator in
-- the wrong direction during a stalled mission. Enforce the reported role
-- separately from the already enforced pool tag and scope.
ALTER TABLE ensemble.worker_checkins ADD COLUMN process_role text NOT NULL DEFAULT ''
 CHECK (process_role IN ('','tasks','publisher') AND (process_role <> 'publisher' OR slots<=512));
GRANT INSERT(process_role),UPDATE(process_role) ON ensemble.worker_checkins TO ensemble_runtime;
DO $$
DECLARE op text;
BEGIN
 FOREACH op IN ARRAY ARRAY['INSERT','UPDATE'] LOOP
  EXECUTE format('CREATE POLICY %I ON ensemble.worker_checkins AS RESTRICTIVE FOR %s TO ensemble_runtime
    WITH CHECK (process_role=CASE WHEN session_user=''ensemble_runtime'' THEN ''''
     ELSE (SELECT process_role FROM ensemble.pool_logins WHERE principal=session_user) END)',
    'checkin_process_'||lower(op),op);
 END LOOP;
END $$;
