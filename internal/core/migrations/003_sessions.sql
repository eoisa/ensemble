-- Tokens are random. Only a digest and the minimum authorization metadata
-- survive a server restart. Revoke a session and invalidate work atomically.
CREATE TABLE ensemble.sessions (
 tenant text NOT NULL, space text NOT NULL, id text NOT NULL,
 member text NOT NULL, role text NOT NULL, binding text NOT NULL,
 created timestamptz NOT NULL, expires timestamptz NOT NULL,
 fresh_until timestamptz NOT NULL, revoked timestamptz,
 PRIMARY KEY (tenant,space,id),
 FOREIGN KEY (tenant,space,member) REFERENCES ensemble.members,
 CHECK (created < fresh_until AND fresh_until <= expires)
);
ALTER TABLE ensemble.sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE ensemble.sessions FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON ensemble.sessions
 USING (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true))
 WITH CHECK (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true));
GRANT SELECT, INSERT, UPDATE(revoked) ON ensemble.sessions TO ensemble_runtime;
CREATE INDEX active_sessions ON ensemble.sessions(tenant,space,member,expires) WHERE revoked IS NULL;
