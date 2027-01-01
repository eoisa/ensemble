-- The snapshot contains the definition and public manifest. Keep protected
-- job groups out of the JSON fetched by the scheduler for ordinary tasks.
CREATE TABLE ensemble.corpus_jobs (
 tenant text NOT NULL, space text NOT NULL, source text NOT NULL,
 ordinal int NOT NULL CHECK (ordinal BETWEEN 1 AND 35000),
 digest text NOT NULL CHECK (digest ~ '^[0-9a-f]{64}$'),
 examples int NOT NULL CHECK (examples BETWEEN 2 AND 96),
 data jsonb NOT NULL,
 PRIMARY KEY (tenant,space,source,ordinal),
 -- Keep the ordinal primary key as the only scope-first index, even
 -- before planner statistics exist on a new installation.
 UNIQUE (digest,tenant,space,source),
 FOREIGN KEY (tenant,space,source) REFERENCES ensemble.snapshots,
 CHECK (data ?& ARRAY['cases','function','path'] AND jsonb_typeof(data->'cases')='array'
    AND jsonb_array_length(data->'cases')=examples)
);
ALTER TABLE ensemble.corpus_jobs ENABLE ROW LEVEL SECURITY;
ALTER TABLE ensemble.corpus_jobs FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON ensemble.corpus_jobs
 USING (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true))
 WITH CHECK (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true));
GRANT SELECT, INSERT ON ensemble.corpus_jobs TO ensemble_runtime;
