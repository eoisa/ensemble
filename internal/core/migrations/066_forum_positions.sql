-- One server-owned seek position for each reviewer. It never contains
-- message text and is never returned to a browser or model.
CREATE TABLE isa.forum_positions (
 tenant text NOT NULL,
 space text NOT NULL,
 reviewer text NOT NULL,
 edge text,
 PRIMARY KEY (tenant,space,reviewer),
 FOREIGN KEY (tenant,space,edge) REFERENCES isa.model_requests
);
ALTER TABLE isa.forum_positions ENABLE ROW LEVEL SECURITY;
ALTER TABLE isa.forum_positions FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON isa.forum_positions
 USING (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true))
 WITH CHECK (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true));
CREATE POLICY pool_boundary ON isa.forum_positions AS RESTRICTIVE TO isa_runtime
 USING (session_user='isa_runtime' OR (tenant,space) IN (SELECT tenant,space FROM isa.pool_logins))
 WITH CHECK (session_user='isa_runtime' OR (tenant,space) IN (SELECT tenant,space FROM isa.pool_logins));
CREATE POLICY api_process ON isa.forum_positions AS RESTRICTIVE TO isa_runtime
 USING (session_user='isa_runtime' OR EXISTS (
   SELECT 1 FROM isa.pool_logins WHERE principal=session_user AND process_role IN ('','api')));
REVOKE ALL ON isa.forum_positions FROM PUBLIC,isa_runtime;
GRANT SELECT, INSERT, UPDATE(edge) ON isa.forum_positions TO isa_runtime;
