-- Volatile operator samples. Never used to grant capacity, settle an
-- attempt, or measure overlap. Restored deployments use a new incarnation.
CREATE TABLE isa.worker_checkins (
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
 FOREIGN KEY (tenant,space) REFERENCES isa.workspaces(tenant,space)
);
CREATE INDEX recent_worker_checkins ON isa.worker_checkins(tenant,space,seen_at);
ALTER TABLE isa.worker_checkins ENABLE ROW LEVEL SECURITY;
ALTER TABLE isa.worker_checkins FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON isa.worker_checkins
 USING (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true))
 WITH CHECK (tenant=current_setting('isa.tenant', true) AND space=current_setting('isa.space', true));
CREATE POLICY pool_boundary ON isa.worker_checkins AS RESTRICTIVE TO isa_runtime
 USING (session_user='isa_runtime' OR (tenant,space) IN (SELECT tenant,space FROM isa.pool_logins))
 WITH CHECK (session_user='isa_runtime' OR (tenant,space) IN (SELECT tenant,space FROM isa.pool_logins));
CREATE POLICY checkin_create ON isa.worker_checkins AS RESTRICTIVE FOR INSERT TO isa_runtime
 WITH CHECK (pool_tag=CASE WHEN session_user='isa_runtime' THEN 'shared'
    ELSE (SELECT pool_tag::text FROM isa.pool_logins WHERE principal=session_user) END);
CREATE POLICY checkin_update ON isa.worker_checkins AS RESTRICTIVE FOR UPDATE TO isa_runtime
 USING (pool_tag=CASE WHEN session_user='isa_runtime' THEN 'shared'
    ELSE (SELECT pool_tag::text FROM isa.pool_logins WHERE principal=session_user) END);
CREATE POLICY checkin_cleanup ON isa.worker_checkins AS RESTRICTIVE FOR DELETE TO isa_runtime
 USING (seen_at < statement_timestamp() - interval '10 minutes');

REVOKE ALL ON isa.worker_checkins FROM PUBLIC,isa_runtime;
GRANT SELECT, DELETE,
 INSERT(tenant,space,executor,pool_tag,config_version,incarnation,slots,shared,assigned),
 UPDATE(config_version,incarnation,slots,shared,assigned)
 ON isa.worker_checkins TO isa_runtime;
-- Keep the timestamp outside all application grants. Updating an old
-- sample cannot backdate or predate another process's observations.
CREATE FUNCTION isa.stamp_worker_checkin() RETURNS trigger LANGUAGE plpgsql
 SET search_path=pg_catalog AS $$
BEGIN
 NEW.seen_at := clock_timestamp();
 RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION isa.stamp_worker_checkin() FROM PUBLIC,isa_runtime;
CREATE TRIGGER stamp_worker_checkin BEFORE UPDATE ON isa.worker_checkins
 FOR EACH ROW EXECUTE FUNCTION isa.stamp_worker_checkin();
