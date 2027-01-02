-- Application data stays behind the API process boundary. Compute workers
-- see only an slot owner, opaque identifier and deadline for shared admission.
CREATE TABLE ensemble.workflows (
 tenant text NOT NULL, space text NOT NULL, id text NOT NULL, data jsonb NOT NULL,
 PRIMARY KEY (tenant,space,id),
 FOREIGN KEY (tenant,space) REFERENCES ensemble.workspaces,
 CHECK (data->>'id'=id AND data ? 'application' AND data ? 'owner')
);
CREATE INDEX workflow_owner ON ensemble.workflows(tenant,space,(data->>'owner'),(data->>'application'),id);
CREATE INDEX workflow_active ON ensemble.workflows(tenant,space) WHERE data->>'state'='running';

CREATE TABLE ensemble.workflow_slots (
 tenant text NOT NULL, space text NOT NULL, id text NOT NULL, owner_id text NOT NULL, deadline timestamptz NOT NULL,
 PRIMARY KEY (tenant,space,id),
 FOREIGN KEY (tenant,space) REFERENCES ensemble.workspaces
);
CREATE INDEX active_workflow_slots ON ensemble.workflow_slots(tenant,space,deadline);
DO $$
DECLARE target regclass;
BEGIN
 FOREACH target IN ARRAY ARRAY['ensemble.workflows'::regclass,'ensemble.workflow_slots'::regclass] LOOP
  EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY',target);
  EXECUTE format('ALTER TABLE %s FORCE ROW LEVEL SECURITY',target);
  EXECUTE format('CREATE POLICY workspace_boundary ON %s
    USING (tenant=current_setting(''ensemble.tenant'', true) AND space=current_setting(''ensemble.space'', true))
    WITH CHECK (tenant=current_setting(''ensemble.tenant'', true) AND space=current_setting(''ensemble.space'', true))',target);
  EXECUTE format('CREATE POLICY pool_boundary ON %s AS RESTRICTIVE TO ensemble_runtime
    USING (session_user=''ensemble_runtime'' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins))
    WITH CHECK (session_user=''ensemble_runtime'' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins))',target);
  EXECUTE format('REVOKE ALL ON %s FROM PUBLIC,ensemble_runtime',target);
 END LOOP;
END $$;
CREATE POLICY api_process ON ensemble.workflows AS RESTRICTIVE TO ensemble_runtime
 USING (session_user='ensemble_runtime' OR EXISTS (
   SELECT 1 FROM ensemble.pool_logins WHERE principal=session_user AND process_role IN ('','api')));
CREATE POLICY api_insert ON ensemble.workflow_slots AS RESTRICTIVE FOR INSERT TO ensemble_runtime
 WITH CHECK (session_user='ensemble_runtime' OR EXISTS (
   SELECT 1 FROM ensemble.pool_logins WHERE principal=session_user AND process_role IN ('','api')));
CREATE POLICY api_update ON ensemble.workflow_slots AS RESTRICTIVE FOR UPDATE TO ensemble_runtime
 USING (session_user='ensemble_runtime' OR EXISTS (
   SELECT 1 FROM ensemble.pool_logins WHERE principal=session_user AND process_role IN ('','api')));
GRANT SELECT, INSERT, UPDATE(data) ON ensemble.workflows TO ensemble_runtime;
GRANT SELECT, INSERT, UPDATE(deadline) ON ensemble.workflow_slots TO ensemble_runtime;
