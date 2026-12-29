-- Deployment settings are separate from volatile workspace balances and
-- interactive suspensions. A monotonic version fences rolled-back processes.
ALTER TABLE isa.workspaces ADD COLUMN config_version bigint NOT NULL DEFAULT 0;
ALTER TABLE isa.workspaces ADD COLUMN config_digest text NOT NULL DEFAULT '';
ALTER TABLE isa.members ADD COLUMN principal_digest text;
CREATE UNIQUE INDEX one_principal_name ON isa.members(tenant,space,principal_digest)
 WHERE principal_digest IS NOT NULL;
