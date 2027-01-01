-- The link back to a restricted source is never part of a workspace post.
-- Check the mapping at the database boundary even though IDs are opaque.
CREATE TABLE ensemble.releases (
  tenant text NOT NULL,
  space text NOT NULL,
  id text NOT NULL,
  data jsonb NOT NULL,
  source_id text GENERATED ALWAYS AS (data->>'source') STORED NOT NULL,
  topic_id text GENERATED ALWAYS AS (data->>'thread') STORED NOT NULL,
  target_id text GENERATED ALWAYS AS (data->>'target') STORED NOT NULL,
  output_id text GENERATED ALWAYS AS (data->>'output') STORED,
  PRIMARY KEY (tenant,space,id),
  FOREIGN KEY (tenant,space,source_id) REFERENCES ensemble.posts,
  FOREIGN KEY (tenant,space,topic_id) REFERENCES ensemble.threads,
  FOREIGN KEY (tenant,space,target_id) REFERENCES ensemble.threads,
  FOREIGN KEY (tenant,space,output_id) REFERENCES ensemble.posts,
  CHECK (data->>'id'=id AND topic_id<>target_id),
  CHECK ((output_id IS NOT NULL)=(data->>'state'='approved'))
);
ALTER TABLE ensemble.releases ENABLE ROW LEVEL SECURITY;
ALTER TABLE ensemble.releases FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON ensemble.releases
  USING (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true))
  WITH CHECK (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true));
GRANT SELECT, INSERT, UPDATE ON ensemble.releases TO ensemble_runtime;
CREATE UNIQUE INDEX release_output ON ensemble.releases(tenant,space,output_id) WHERE output_id IS NOT NULL;
CREATE UNIQUE INDEX release_once ON ensemble.releases(tenant,space,source_id,target_id)
  WHERE data->>'state' IN ('approved','pending');
CREATE INDEX release_by_topic ON ensemble.releases(tenant,space,topic_id,source_id);
