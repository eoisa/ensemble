-- Separate a mission's stop signal from the confidential case report.
-- During the migration the database owner holds the offline service lock.
-- Only active holds need a row during backfill. Resolving a case erases
-- its affected list here. The original, full record stays in incidents.
CREATE TABLE ensemble.incident_blocks (
 tenant text NOT NULL, space text NOT NULL, ticket text NOT NULL,
 affected jsonb NOT NULL CHECK(jsonb_typeof(affected)='array'),
 PRIMARY KEY (tenant,space,ticket),
 FOREIGN KEY (tenant,space,ticket) REFERENCES ensemble.incidents
);
CREATE INDEX active_incident_blocks ON ensemble.incident_blocks(tenant,space)
 WHERE affected <> '[]'::jsonb;
ALTER TABLE ensemble.incidents NO FORCE ROW LEVEL SECURITY;
INSERT INTO ensemble.incident_blocks
 SELECT tenant,space,id,data->'missions' FROM ensemble.incidents
 WHERE state='open' AND affects_work;
ALTER TABLE ensemble.incidents FORCE ROW LEVEL SECURITY;

ALTER TABLE ensemble.incident_blocks ENABLE ROW LEVEL SECURITY;
ALTER TABLE ensemble.incident_blocks FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON ensemble.incident_blocks
 USING (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true))
 WITH CHECK (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true));
CREATE POLICY pool_boundary ON ensemble.incident_blocks AS RESTRICTIVE TO ensemble_runtime
 USING (session_user='ensemble_runtime' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins))
 WITH CHECK (session_user='ensemble_runtime' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins));
REVOKE ALL ON ensemble.incident_blocks FROM PUBLIC,ensemble_runtime;
GRANT SELECT, INSERT, UPDATE(affected) ON ensemble.incident_blocks TO ensemble_runtime;

-- This runs as the invoking process. A workspace stop or resolution
-- cannot commit if the corresponding list is missing or out of date.
CREATE FUNCTION ensemble.sync_incident_blocks() RETURNS trigger LANGUAGE plpgsql
 SET search_path=pg_catalog AS $$
BEGIN
 IF NEW.state='open' AND NEW.affects_work THEN
   INSERT INTO ensemble.incident_blocks(tenant,space,ticket,affected)
      VALUES (NEW.tenant,NEW.space,NEW.id,NEW.data->'missions')
   ON CONFLICT (tenant,space,ticket) DO UPDATE SET affected=excluded.affected;
 ELSIF TG_OP='UPDATE' AND OLD.state='open' AND OLD.affects_work THEN
   UPDATE ensemble.incident_blocks SET affected='[]'
    WHERE tenant=OLD.tenant AND space=OLD.space AND ticket=OLD.id
      AND affected=OLD.data->'missions';
   IF NOT FOUND THEN RAISE EXCEPTION 'Missing active mission hold'; END IF;
 END IF;
 RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION ensemble.sync_incident_blocks() FROM PUBLIC,ensemble_runtime;
CREATE TRIGGER sync_incident_blocks AFTER INSERT OR UPDATE ON ensemble.incidents
 FOR EACH ROW EXECUTE FUNCTION ensemble.sync_incident_blocks();

-- A writer may only mirror what its own visible case report says.
-- Read-only task and publisher identities never see case reports.
DO $$
DECLARE op text;
BEGIN
 FOREACH op IN ARRAY ARRAY['INSERT','UPDATE'] LOOP
  EXECUTE format('CREATE POLICY %I ON ensemble.incident_blocks AS RESTRICTIVE FOR %s TO ensemble_runtime
    WITH CHECK (EXISTS (SELECT 1 FROM ensemble.incidents i
     WHERE (i.tenant,i.space,i.id)=(incident_blocks.tenant,incident_blocks.space,incident_blocks.ticket)
      AND incident_blocks.affected=CASE WHEN i.state=''open'' AND i.affects_work
       THEN i.data->''missions'' ELSE ''[]''::jsonb END))','mirror_'||lower(op),op);
 END LOOP;
END $$;

-- Read session_user from the login registry. Neither SET ROLE nor
-- caller-controlled ensemble.* settings can select a different audience.
DO $$
DECLARE
 api text := $api$(session_user='ensemble_runtime' OR EXISTS (
  SELECT 1 FROM ensemble.pool_logins WHERE principal=session_user AND process_role IN ('','api')))$api$;
 target regclass;
BEGIN
 FOREACH target IN ARRAY ARRAY['ensemble.reviews'::regclass,'ensemble.releases'::regclass,
                                'ensemble.receipts'::regclass] LOOP
  EXECUTE format('CREATE POLICY api_process ON %s AS RESTRICTIVE TO ensemble_runtime USING (%s)',target,api);
 END LOOP;
 EXECUTE format('CREATE POLICY public_events ON ensemble.events AS RESTRICTIVE FOR SELECT TO ensemble_runtime
   USING (%s OR NOT (data ? ''private''))',api);
 EXECUTE format('CREATE POLICY case_read ON ensemble.incidents AS RESTRICTIVE FOR SELECT TO ensemble_runtime USING (%s)',api);
 EXECUTE format('CREATE POLICY case_update ON ensemble.incidents AS RESTRICTIVE FOR UPDATE TO ensemble_runtime USING (%s)',api);
 -- Workers can still send an enumerated alert about an eligible public source.
 -- The case_index trigger resolves that source through the post policy.
 EXECUTE format('CREATE POLICY case_insert ON ensemble.incidents AS RESTRICTIVE FOR INSERT TO ensemble_runtime
   WITH CHECK (%s OR (EXISTS (SELECT 1 FROM ensemble.pool_logins
    WHERE principal=session_user AND process_role=''tasks'')
    AND category IN (''suppression'',''identity'',''privacy'',''accuracy'')
    AND state=''open'' AND affects_work IS FALSE))',api);

 -- Always recheck the backing discussion, including for non-API inserts.
 -- A missing parent, absent visibility flag or broken link is never public.
 EXECUTE format('CREATE POLICY visible_thread ON ensemble.threads AS RESTRICTIVE TO ensemble_runtime
   USING (%s OR data->>''private''=''false'')',api);
 EXECUTE format('CREATE POLICY visible_post ON ensemble.posts AS RESTRICTIVE TO ensemble_runtime
   USING (CASE WHEN %s THEN true ELSE EXISTS (SELECT 1 FROM ensemble.threads th
    WHERE th.tenant=posts.tenant AND th.space=posts.space AND th.id=posts.topic_id
      AND th.data->>''private''=''false'') END)',api);
 EXECUTE format('CREATE POLICY visible_link ON ensemble.post_links AS RESTRICTIVE TO ensemble_runtime
   USING (CASE WHEN %s THEN true ELSE kind<>''release'' AND EXISTS (
    SELECT 1 FROM ensemble.threads th WHERE th.tenant=post_links.tenant AND th.space=post_links.space
     AND th.id=post_links.topic AND th.data->>''private''=''false'') END)',api);
 EXECUTE format('CREATE POLICY visible_challenge ON ensemble.objections AS RESTRICTIVE TO ensemble_runtime
   USING (CASE WHEN %s THEN true ELSE EXISTS (SELECT 1 FROM ensemble.posts p
     WHERE p.tenant=objections.tenant AND p.space=objections.space AND p.id=objections.claim) END)',api);
END $$;
