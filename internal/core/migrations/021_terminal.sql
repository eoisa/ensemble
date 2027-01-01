-- One use code and one short-lived access credential. The browser
-- session must still be valid for every read and every command.
CREATE TABLE ensemble.terminals (
 tenant text NOT NULL, space text NOT NULL, id text NOT NULL,
 member text NOT NULL, browser text NOT NULL, control boolean NOT NULL,
 request_hash text NOT NULL, code_hash text NOT NULL, token_hash text,
 approved timestamptz NOT NULL, exchanged timestamptz, expires timestamptz NOT NULL, revoked timestamptz,
 PRIMARY KEY (tenant,space,id),
 UNIQUE (tenant,space,request_hash), UNIQUE (tenant,space,code_hash), UNIQUE (tenant,space,token_hash),
 FOREIGN KEY (tenant,space,member) REFERENCES ensemble.members,
 FOREIGN KEY (tenant,space,browser) REFERENCES ensemble.sessions,
 CHECK (length(code_hash)=64 AND length(request_hash)=64 AND (token_hash IS NULL OR length(token_hash)=64)),
 CHECK ((exchanged IS NULL)=(token_hash IS NULL)),
 CHECK (approved < expires AND expires <= approved+interval '1 hour'),
 CHECK (exchanged IS NULL OR (exchanged >= approved AND exchanged < approved+interval '1 minute'))
);
CREATE INDEX member_terminals ON ensemble.terminals(tenant,space,member,expires) WHERE revoked IS NULL;
ALTER TABLE ensemble.terminals ENABLE ROW LEVEL SECURITY;
ALTER TABLE ensemble.terminals FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON ensemble.terminals
 USING (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true))
 WITH CHECK (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true));
GRANT SELECT, INSERT, UPDATE(token_hash,exchanged,revoked) ON ensemble.terminals TO ensemble_runtime;
