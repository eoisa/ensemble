-- Browser challenges are one-use. No bearer credentials or raw PKCE values
-- are needed here. Policy changes and disaster recovery remove them all.
CREATE TABLE isa.login_challenges (
 tenant text NOT NULL, space text NOT NULL, id text NOT NULL,
 expires timestamptz NOT NULL,
 PRIMARY KEY (tenant,space,id),
 FOREIGN KEY (tenant,space) REFERENCES isa.workspaces,
 CHECK (length(id)=64)
);
ALTER TABLE isa.login_challenges ENABLE ROW LEVEL SECURITY;
ALTER TABLE isa.login_challenges FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON isa.login_challenges
 USING (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true))
 WITH CHECK (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true));
GRANT SELECT, INSERT, DELETE ON isa.login_challenges TO isa_runtime;
