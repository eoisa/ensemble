-- Deployment settings are separate from volatile workspace balances and
-- interactive suspensions. A monotonic version fences rolled-back processes.
ALTER TABLE ensemble.workspaces ADD COLUMN config_version bigint NOT NULL DEFAULT 0;
ALTER TABLE ensemble.workspaces ADD COLUMN config_digest text NOT NULL DEFAULT '';
ALTER TABLE ensemble.members ADD COLUMN principal_digest text;
CREATE UNIQUE INDEX one_principal_name ON ensemble.members(tenant,space,principal_digest)
 WHERE principal_digest IS NOT NULL;
