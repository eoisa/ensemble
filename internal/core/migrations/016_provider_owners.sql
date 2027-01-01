-- Persist approved billing boundaries across config files, restarts and
-- rotations. Both identifiers are domain-separated digests. A different
-- workspace may neither read a prior binding nor overwrite it.
CREATE TABLE ensemble.provider_accounts(
 tenant text NOT NULL, space text NOT NULL, account text PRIMARY KEY,
 UNIQUE(tenant,space,account),
 FOREIGN KEY (tenant,space) REFERENCES ensemble.workspaces,
 CHECK (account ~ '^[0-9a-f]{64}$')
);
CREATE TABLE ensemble.provider_keys(
 tenant text NOT NULL, space text NOT NULL, account text NOT NULL,
 credential text PRIMARY KEY,
 FOREIGN KEY (tenant,space,account) REFERENCES ensemble.provider_accounts(tenant,space,account),
 CHECK (credential ~ '^[0-9a-f]{64}$')
);
DO $$
DECLARE tab text;
BEGIN
 FOREACH tab IN ARRAY ARRAY['provider_accounts','provider_keys']
 LOOP
   EXECUTE format('ALTER TABLE ensemble.%I ENABLE ROW LEVEL SECURITY',tab);
   EXECUTE format('ALTER TABLE ensemble.%I FORCE ROW LEVEL SECURITY',tab);
   EXECUTE format('CREATE POLICY workspace_boundary ON ensemble.%I
       USING (tenant=current_setting(''ensemble.tenant'', true) AND space=current_setting(''ensemble.space'', true))
       WITH CHECK (tenant=current_setting(''ensemble.tenant'', true) AND space=current_setting(''ensemble.space'', true))',tab);
   EXECUTE format('GRANT SELECT, INSERT ON ensemble.%I TO ensemble_runtime',tab);
 END LOOP;
END $$;
