-- Closed observations are written with a valid turn and its final cost.
-- Body text, provider response IDs and host names are deliberately absent.
CREATE TABLE isa.observations (
 tenant text NOT NULL, space text NOT NULL, mission text NOT NULL,
 revision integer NOT NULL, task text NOT NULL, attempt text NOT NULL,
 epoch integer NOT NULL, receipt text NOT NULL, data jsonb NOT NULL,
 PRIMARY KEY (tenant,space,attempt),
 UNIQUE(tenant,space,receipt),
 FOREIGN KEY (tenant,space,mission) REFERENCES isa.missions,
 FOREIGN KEY (tenant,space,task) REFERENCES isa.tasks,
 FOREIGN KEY (tenant,space,attempt) REFERENCES isa.exposures,
 FOREIGN KEY (tenant,space,attempt) REFERENCES isa.expenses,
 CHECK (data->>'worker'=task AND (data->>'generation')::integer=epoch)
);
CREATE UNIQUE INDEX observation_worker ON isa.observations(tenant,space,mission,revision,task,epoch);
ALTER TABLE isa.observations ENABLE ROW LEVEL SECURITY;
ALTER TABLE isa.observations FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON isa.observations
 USING (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true))
 WITH CHECK (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true));
GRANT SELECT, INSERT ON isa.observations TO isa_runtime;
