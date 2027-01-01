-- Browser challenges are one-use. No bearer credentials or raw PKCE values
-- are needed here. Policy changes and disaster recovery remove them all.
CREATE TABLE ensemble.login_challenges (
 tenant text NOT NULL, space text NOT NULL, id text NOT NULL,
 expires timestamptz NOT NULL,
 PRIMARY KEY (tenant,space,id),
 FOREIGN KEY (tenant,space) REFERENCES ensemble.workspaces,
 CHECK (length(id)=64)
);
ALTER TABLE ensemble.login_challenges ENABLE ROW LEVEL SECURITY;
ALTER TABLE ensemble.login_challenges FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON ensemble.login_challenges
 USING (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true))
 WITH CHECK (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true));
GRANT SELECT, INSERT, DELETE ON ensemble.login_challenges TO ensemble_runtime;
