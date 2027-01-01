-- Volatile operator samples. Never used to grant capacity, settle an
-- attempt, or measure overlap. Restored deployments use a new incarnation.
CREATE TABLE ensemble.worker_checkins (
 tenant text NOT NULL,
 space text NOT NULL,
 executor text NOT NULL CHECK(executor ~ '^executor_[a-f0-9]{32}$'),
 pool_tag text NOT NULL,
 config_version bigint NOT NULL CHECK(config_version>0),
 incarnation text NOT NULL,
 slots integer NOT NULL CHECK(slots BETWEEN 1 AND 512),
 shared boolean NOT NULL,
 assigned integer NOT NULL CHECK(assigned BETWEEN 0 AND slots),
 seen_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(tenant,space,executor),
 FOREIGN KEY (tenant,space) REFERENCES ensemble.workspaces(tenant,space)
);
CREATE INDEX recent_worker_checkins ON ensemble.worker_checkins(tenant,space,seen_at);
ALTER TABLE ensemble.worker_checkins ENABLE ROW LEVEL SECURITY;
ALTER TABLE ensemble.worker_checkins FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON ensemble.worker_checkins
 USING (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true))
 WITH CHECK (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true));
CREATE POLICY pool_boundary ON ensemble.worker_checkins AS RESTRICTIVE TO ensemble_runtime
 USING (session_user='ensemble_runtime' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins))
 WITH CHECK (session_user='ensemble_runtime' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins));
CREATE POLICY checkin_create ON ensemble.worker_checkins AS RESTRICTIVE FOR INSERT TO ensemble_runtime
 WITH CHECK (pool_tag=CASE WHEN session_user='ensemble_runtime' THEN 'shared'
    ELSE (SELECT pool_tag::text FROM ensemble.pool_logins WHERE principal=session_user) END);
CREATE POLICY checkin_update ON ensemble.worker_checkins AS RESTRICTIVE FOR UPDATE TO ensemble_runtime
 USING (pool_tag=CASE WHEN session_user='ensemble_runtime' THEN 'shared'
    ELSE (SELECT pool_tag::text FROM ensemble.pool_logins WHERE principal=session_user) END);
CREATE POLICY checkin_cleanup ON ensemble.worker_checkins AS RESTRICTIVE FOR DELETE TO ensemble_runtime
 USING (seen_at < statement_timestamp() - interval '10 minutes');

REVOKE ALL ON ensemble.worker_checkins FROM PUBLIC,ensemble_runtime;
GRANT SELECT, DELETE,
 INSERT(tenant,space,executor,pool_tag,config_version,incarnation,slots,shared,assigned),
 UPDATE(config_version,incarnation,slots,shared,assigned)
 ON ensemble.worker_checkins TO ensemble_runtime;
-- Keep the timestamp outside all application grants. Updating an old
-- sample cannot backdate or predate another process's observations.
CREATE FUNCTION ensemble.stamp_worker_checkin() RETURNS trigger LANGUAGE plpgsql
 SET search_path=pg_catalog AS $$
BEGIN
 NEW.seen_at := clock_timestamp();
 RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION ensemble.stamp_worker_checkin() FROM PUBLIC,ensemble_runtime;
CREATE TRIGGER stamp_worker_checkin BEFORE UPDATE ON ensemble.worker_checkins
 FOR EACH ROW EXECUTE FUNCTION ensemble.stamp_worker_checkin();
