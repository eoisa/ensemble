-- One server-owned seek position for each reviewer. It never contains
-- message text and is never returned to a browser or model.
CREATE TABLE ensemble.forum_positions (
 tenant text NOT NULL,
 space text NOT NULL,
 reviewer text NOT NULL,
 edge text,
 PRIMARY KEY (tenant,space,reviewer),
 FOREIGN KEY (tenant,space,edge) REFERENCES ensemble.model_requests
);
ALTER TABLE ensemble.forum_positions ENABLE ROW LEVEL SECURITY;
ALTER TABLE ensemble.forum_positions FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON ensemble.forum_positions
 USING (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true))
 WITH CHECK (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true));
CREATE POLICY pool_boundary ON ensemble.forum_positions AS RESTRICTIVE TO ensemble_runtime
 USING (session_user='ensemble_runtime' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins))
 WITH CHECK (session_user='ensemble_runtime' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins));
CREATE POLICY api_process ON ensemble.forum_positions AS RESTRICTIVE TO ensemble_runtime
 USING (session_user='ensemble_runtime' OR EXISTS (
   SELECT 1 FROM ensemble.pool_logins WHERE principal=session_user AND process_role IN ('','api')));
REVOKE ALL ON ensemble.forum_positions FROM PUBLIC,ensemble_runtime;
GRANT SELECT, INSERT, UPDATE(edge) ON ensemble.forum_positions TO ensemble_runtime;
