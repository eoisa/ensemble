-- Closed observations are written with a valid turn and its final cost.
-- Body text, provider response IDs and host names are deliberately absent.
CREATE TABLE ensemble.observations (
 tenant text NOT NULL, space text NOT NULL, mission text NOT NULL,
 revision integer NOT NULL, task text NOT NULL, attempt text NOT NULL,
 epoch integer NOT NULL, receipt text NOT NULL, data jsonb NOT NULL,
 PRIMARY KEY (tenant,space,attempt),
 UNIQUE(tenant,space,receipt),
 FOREIGN KEY (tenant,space,mission) REFERENCES ensemble.missions,
 FOREIGN KEY (tenant,space,task) REFERENCES ensemble.tasks,
 FOREIGN KEY (tenant,space,attempt) REFERENCES ensemble.exposures,
 FOREIGN KEY (tenant,space,attempt) REFERENCES ensemble.expenses,
 CHECK (data->>'worker'=task AND (data->>'generation')::integer=epoch)
);
CREATE UNIQUE INDEX observation_worker ON ensemble.observations(tenant,space,mission,revision,task,epoch);
ALTER TABLE ensemble.observations ENABLE ROW LEVEL SECURITY;
ALTER TABLE ensemble.observations FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON ensemble.observations
 USING (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true))
 WITH CHECK (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true));
GRANT SELECT, INSERT ON ensemble.observations TO ensemble_runtime;
