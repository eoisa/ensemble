-- Limit responses affect the approved account, across roles, missions and
-- worker replicas. Keep individual provider messages out of durable state.
CREATE TABLE isa.provider_pauses (
 tenant text NOT NULL, space text NOT NULL, id text NOT NULL,
 data jsonb NOT NULL,
 PRIMARY KEY (tenant,space,id),
 FOREIGN KEY (tenant,space) REFERENCES isa.workspaces,
 CHECK (length(id)>0 AND jsonb_typeof(data)='object')
);
ALTER TABLE isa.provider_pauses ENABLE ROW LEVEL SECURITY;
ALTER TABLE isa.provider_pauses FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON isa.provider_pauses
 USING (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true))
 WITH CHECK (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true));
GRANT SELECT, INSERT, UPDATE ON isa.provider_pauses TO isa_runtime;

-- A successful final dispatch check is single use. A heartbeat renews
-- authority to finish but cannot start or authorize a second provider call.
CREATE TABLE isa.model_starts (
 tenant text NOT NULL, space text NOT NULL, attempt text NOT NULL,
 started_at timestamptz NOT NULL,
 PRIMARY KEY (tenant,space,attempt),
 FOREIGN KEY (tenant,space,attempt) REFERENCES isa.expenses,
 FOREIGN KEY (tenant,space,attempt) REFERENCES isa.exposures
);
ALTER TABLE isa.model_starts ENABLE ROW LEVEL SECURITY;
ALTER TABLE isa.model_starts FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON isa.model_starts
 USING (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true))
 WITH CHECK (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true));
GRANT SELECT, INSERT ON isa.model_starts TO isa_runtime;
