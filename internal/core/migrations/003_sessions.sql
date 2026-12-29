-- Tokens are random. Only a digest and the minimum authorization metadata
-- survive a server restart. Revoke a session and invalidate work atomically.
CREATE TABLE isa.sessions (
 tenant text NOT NULL, space text NOT NULL, id text NOT NULL,
 member text NOT NULL, role text NOT NULL, binding text NOT NULL,
 created timestamptz NOT NULL, expires timestamptz NOT NULL,
 fresh_until timestamptz NOT NULL, revoked timestamptz,
 PRIMARY KEY (tenant,space,id),
 FOREIGN KEY (tenant,space,member) REFERENCES isa.members,
 CHECK (created < fresh_until AND fresh_until <= expires)
);
ALTER TABLE isa.sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE isa.sessions FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON isa.sessions
 USING (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true))
 WITH CHECK (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true));
GRANT SELECT, INSERT, UPDATE(revoked) ON isa.sessions TO isa_runtime;
CREATE INDEX active_sessions ON isa.sessions(tenant,space,member,expires) WHERE revoked IS NULL;
