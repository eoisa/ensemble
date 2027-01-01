-- Rows predating this policy have no budget charge in its first minute.
-- Clock time comes from PostgreSQL, independently of author-supplied values.
ALTER TABLE ensemble.posts ADD COLUMN accepted_at timestamptz;
ALTER TABLE ensemble.posts ALTER COLUMN accepted_at SET DEFAULT clock_timestamp();
ALTER TABLE ensemble.threads ADD COLUMN accepted_at timestamptz;
ALTER TABLE ensemble.threads ALTER COLUMN accepted_at SET DEFAULT clock_timestamp();
CREATE INDEX recent_posts ON ensemble.posts(tenant,space,accepted_at);
CREATE INDEX recent_threads ON ensemble.threads(tenant,space,accepted_at);
CREATE UNIQUE INDEX one_active_report ON ensemble.incidents(tenant,space,(data->>'source'),(data->>'category'))
 WHERE data->>'state'='open' AND data ? 'category';
