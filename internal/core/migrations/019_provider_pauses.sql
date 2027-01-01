-- Limit responses affect the approved account, across roles, missions and
-- worker replicas. Keep individual provider messages out of durable state.
CREATE TABLE ensemble.provider_pauses (
 tenant text NOT NULL, space text NOT NULL, id text NOT NULL,
 data jsonb NOT NULL,
 PRIMARY KEY (tenant,space,id),
 FOREIGN KEY (tenant,space) REFERENCES ensemble.workspaces,
 CHECK (length(id)>0 AND jsonb_typeof(data)='object')
);
ALTER TABLE ensemble.provider_pauses ENABLE ROW LEVEL SECURITY;
ALTER TABLE ensemble.provider_pauses FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON ensemble.provider_pauses
 USING (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true))
 WITH CHECK (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true));
GRANT SELECT, INSERT, UPDATE ON ensemble.provider_pauses TO ensemble_runtime;

-- A successful final dispatch check is single use. A heartbeat renews
-- authority to finish but cannot start or authorize a second provider call.
CREATE TABLE ensemble.model_starts (
 tenant text NOT NULL, space text NOT NULL, attempt text NOT NULL,
 started_at timestamptz NOT NULL,
 PRIMARY KEY (tenant,space,attempt),
 FOREIGN KEY (tenant,space,attempt) REFERENCES ensemble.expenses,
 FOREIGN KEY (tenant,space,attempt) REFERENCES ensemble.exposures
);
ALTER TABLE ensemble.model_starts ENABLE ROW LEVEL SECURITY;
ALTER TABLE ensemble.model_starts FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON ensemble.model_starts
 USING (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true))
 WITH CHECK (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true));
GRANT SELECT, INSERT ON ensemble.model_starts TO ensemble_runtime;
