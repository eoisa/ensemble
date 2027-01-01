-- The dispatch gate commits only a digest of the final serialised body and
-- the source ranges in its structured forum field. Never copy a prompt,
-- credential, header, response or forum payload into the receipt.
CREATE TABLE ensemble.model_requests (
 tenant text NOT NULL, space text NOT NULL, id text NOT NULL,
 approved_at timestamptz NOT NULL, data jsonb NOT NULL,
 PRIMARY KEY (tenant,space,id),
 FOREIGN KEY (tenant,space,id) REFERENCES ensemble.exposures,
 FOREIGN KEY (tenant,space,id) REFERENCES ensemble.expenses,
 CHECK (data ?& ARRAY['digest','bytes','forum'] AND jsonb_typeof(data->'digest')='string'
    AND jsonb_typeof(data->'bytes')='number' AND data->>'digest' ~ '^[0-9a-f]{64}$' AND (data->>'bytes')::int BETWEEN 1 AND 2000000
    AND jsonb_typeof(data->'forum')='array' AND jsonb_array_length(data->'forum')<=32)
);
ALTER TABLE ensemble.model_requests ENABLE ROW LEVEL SECURITY;
ALTER TABLE ensemble.model_requests FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON ensemble.model_requests
 USING (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true))
 WITH CHECK (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true));
GRANT SELECT, INSERT ON ensemble.model_requests TO ensemble_runtime;
