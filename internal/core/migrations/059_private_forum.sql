-- Separate a mission's stop signal from the confidential case report.
-- During the migration the database owner holds the offline service lock.
-- Only active holds need a row during backfill. Resolving a case erases
-- its affected list here. The original, full record stays in incidents.
CREATE TABLE isa.incident_blocks (
 tenant text NOT NULL, space text NOT NULL, ticket text NOT NULL,
 affected jsonb NOT NULL CHECK(jsonb_typeof(affected)='array'),
 PRIMARY KEY (tenant,space,ticket),
 FOREIGN KEY (tenant,space,ticket) REFERENCES isa.incidents
);
CREATE INDEX active_incident_blocks ON isa.incident_blocks(tenant,space)
 WHERE affected <> '[]'::jsonb;
ALTER TABLE isa.incidents NO FORCE ROW LEVEL SECURITY;
INSERT INTO isa.incident_blocks
 SELECT tenant,space,id,data->'missions' FROM isa.incidents
 WHERE state='open' AND affects_work;
ALTER TABLE isa.incidents FORCE ROW LEVEL SECURITY;

ALTER TABLE isa.incident_blocks ENABLE ROW LEVEL SECURITY;
ALTER TABLE isa.incident_blocks FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON isa.incident_blocks
 USING (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true))
 WITH CHECK (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true));
CREATE POLICY pool_boundary ON isa.incident_blocks AS RESTRICTIVE TO isa_runtime
 USING (session_user='isa_runtime' OR (tenant,space) IN (SELECT tenant,space FROM isa.pool_logins))
 WITH CHECK (session_user='isa_runtime' OR (tenant,space) IN (SELECT tenant,space FROM isa.pool_logins));
REVOKE ALL ON isa.incident_blocks FROM PUBLIC,isa_runtime;
GRANT SELECT, INSERT, UPDATE(affected) ON isa.incident_blocks TO isa_runtime;

-- This runs as the invoking process. A workspace stop or resolution
-- cannot commit if the corresponding list is missing or out of date.
CREATE FUNCTION isa.sync_incident_blocks() RETURNS trigger LANGUAGE plpgsql
 SET search_path=pg_catalog AS $$
BEGIN
 IF NEW.state='open' AND NEW.affects_work THEN
   INSERT INTO isa.incident_blocks(tenant,space,ticket,affected)
      VALUES (NEW.tenant,NEW.space,NEW.id,NEW.data->'missions')
   ON CONFLICT (tenant,space,ticket) DO UPDATE SET affected=excluded.affected;
 ELSIF TG_OP='UPDATE' AND OLD.state='open' AND OLD.affects_work THEN
   UPDATE isa.incident_blocks SET affected='[]'
    WHERE tenant=OLD.tenant AND space=OLD.space AND ticket=OLD.id
      AND affected=OLD.data->'missions';
   IF NOT FOUND THEN RAISE EXCEPTION 'Missing active mission hold'; END IF;
 END IF;
 RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION isa.sync_incident_blocks() FROM PUBLIC,isa_runtime;
CREATE TRIGGER sync_incident_blocks AFTER INSERT OR UPDATE ON isa.incidents
 FOR EACH ROW EXECUTE FUNCTION isa.sync_incident_blocks();

-- A writer may only mirror what its own visible case report says.
-- Read-only task and publisher identities never see case reports.
DO $$
DECLARE op text;
BEGIN
 FOREACH op IN ARRAY ARRAY['INSERT','UPDATE'] LOOP
  EXECUTE format('CREATE POLICY %I ON isa.incident_blocks AS RESTRICTIVE FOR %s TO isa_runtime
    WITH CHECK (EXISTS (SELECT 1 FROM isa.incidents i
     WHERE (i.tenant,i.space,i.id)=(incident_blocks.tenant,incident_blocks.space,incident_blocks.ticket)
      AND incident_blocks.affected=CASE WHEN i.state=''open'' AND i.affects_work
       THEN i.data->''missions'' ELSE ''[]''::jsonb END))','mirror_'||lower(op),op);
 END LOOP;
END $$;

-- Read session_user from the login registry. Neither SET ROLE nor
-- caller-controlled isa.* settings can select a different audience.
DO $$
DECLARE
 api text := $api$(session_user='isa_runtime' OR EXISTS (
  SELECT 1 FROM isa.pool_logins WHERE principal=session_user AND process_role IN ('','api')))$api$;
 target regclass;
BEGIN
 FOREACH target IN ARRAY ARRAY['isa.reviews'::regclass,'isa.releases'::regclass,
                                'isa.receipts'::regclass] LOOP
  EXECUTE format('CREATE POLICY api_process ON %s AS RESTRICTIVE TO isa_runtime USING (%s)',target,api);
 END LOOP;
 EXECUTE format('CREATE POLICY public_events ON isa.events AS RESTRICTIVE FOR SELECT TO isa_runtime
   USING (%s OR NOT (data ? ''private''))',api);
 EXECUTE format('CREATE POLICY case_read ON isa.incidents AS RESTRICTIVE FOR SELECT TO isa_runtime USING (%s)',api);
 EXECUTE format('CREATE POLICY case_update ON isa.incidents AS RESTRICTIVE FOR UPDATE TO isa_runtime USING (%s)',api);
 -- Workers can still send an enumerated alert about an eligible public source.
 -- The case_index trigger resolves that source through the post policy.
 EXECUTE format('CREATE POLICY case_insert ON isa.incidents AS RESTRICTIVE FOR INSERT TO isa_runtime
   WITH CHECK (%s OR (EXISTS (SELECT 1 FROM isa.pool_logins
    WHERE principal=session_user AND process_role=''tasks'')
    AND category IN (''suppression'',''identity'',''privacy'',''accuracy'')
    AND state=''open'' AND affects_work IS FALSE))',api);

 -- Always recheck the backing discussion, including for non-API inserts.
 -- A missing parent, absent visibility flag or broken link is never public.
 EXECUTE format('CREATE POLICY visible_thread ON isa.threads AS RESTRICTIVE TO isa_runtime
   USING (%s OR data->>''private''=''false'')',api);
 EXECUTE format('CREATE POLICY visible_post ON isa.posts AS RESTRICTIVE TO isa_runtime
   USING (CASE WHEN %s THEN true ELSE EXISTS (SELECT 1 FROM isa.threads th
    WHERE th.tenant=posts.tenant AND th.space=posts.space AND th.id=posts.topic_id
      AND th.data->>''private''=''false'') END)',api);
 EXECUTE format('CREATE POLICY visible_link ON isa.post_links AS RESTRICTIVE TO isa_runtime
   USING (CASE WHEN %s THEN true ELSE kind<>''release'' AND EXISTS (
    SELECT 1 FROM isa.threads th WHERE th.tenant=post_links.tenant AND th.space=post_links.space
     AND th.id=post_links.topic AND th.data->>''private''=''false'') END)',api);
 EXECUTE format('CREATE POLICY visible_challenge ON isa.objections AS RESTRICTIVE TO isa_runtime
   USING (CASE WHEN %s THEN true ELSE EXISTS (SELECT 1 FROM isa.posts p
     WHERE p.tenant=objections.tenant AND p.space=objections.space AND p.id=objections.claim) END)',api);
END $$;
