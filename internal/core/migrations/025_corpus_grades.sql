-- One assignment per registered job, independent of lease retries. Also
-- reject a second acceptance under a different task or settlement ID.
CREATE UNIQUE INDEX one_corpus_assignment ON isa.tasks
 (tenant,space,mission,((data->'pack'->>'number')::int)) WHERE data?'pack';

CREATE TABLE isa.corpus_grades (
 tenant text NOT NULL, space text NOT NULL, mission text NOT NULL,
 source text NOT NULL, ordinal int NOT NULL,
 task text NOT NULL, attempt text NOT NULL, data jsonb NOT NULL,
 PRIMARY KEY (tenant,space,mission,ordinal),
 UNIQUE (task,tenant,space),
 UNIQUE (attempt,tenant,space),
 FOREIGN KEY (tenant,space,mission) REFERENCES isa.missions,
 FOREIGN KEY (tenant,space,source,ordinal) REFERENCES isa.corpus_jobs,
 FOREIGN KEY (tenant,space,task) REFERENCES isa.tasks,
 FOREIGN KEY (tenant,space,attempt) REFERENCES isa.exposures,
 CHECK (data ?& ARRAY['number','count','passed','digest','checker']
    AND (data->>'number')::int=ordinal
    AND (data->>'count')::int BETWEEN 2 AND 96
    AND (data->>'passed')::int BETWEEN 0 AND (data->>'count')::int
    AND data->>'digest' ~ '^[0-9a-f]{64}$' AND data->>'checker' ~ '^[0-9a-f]{64}$')
);
ALTER TABLE isa.corpus_grades ENABLE ROW LEVEL SECURITY;
ALTER TABLE isa.corpus_grades FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON isa.corpus_grades
 USING (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true))
 WITH CHECK (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true));
GRANT SELECT, INSERT ON isa.corpus_grades TO isa_runtime;
