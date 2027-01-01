-- Optional second boundary for a process dedicated to one workspace.
-- Only the offline owner may register logins. A retired name cannot be
-- assigned to another customer or silently reactivated by a stale command.
CREATE TABLE ensemble.pool_logins (
 principal name PRIMARY KEY,
 principal_oid oid NOT NULL,
 database_oid oid NOT NULL,
 tenant text NOT NULL, space text NOT NULL,
 version bigint NOT NULL CHECK(version>0),
 digest text NOT NULL CHECK(digest ~ '^[0-9a-f]{64}$'),
 incarnation text NOT NULL,
 approved_by name NOT NULL DEFAULT session_user,
 approval text NOT NULL,
 approved_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 retired_by name, retirement text, retired_at timestamptz,
 FOREIGN KEY (tenant,space) REFERENCES ensemble.workspaces,
 CHECK (principal::text ~ '^ensemble_pool_[a-z][a-z0-9_]{0,48}$'),
 CHECK ((retired_at IS NULL AND retired_by IS NULL AND retirement IS NULL)
     OR (retired_at IS NOT NULL AND retired_by IS NOT NULL AND retirement IS NOT NULL))
);
CREATE INDEX active_pool_logins ON ensemble.pool_logins(tenant,space) WHERE retired_at IS NULL;
ALTER TABLE ensemble.pool_logins ENABLE ROW LEVEL SECURITY;
-- The migration owner manages this registry. Runtime roles may only check
-- their own active binding. A restored database with another OID fails shut.
CREATE POLICY own_login ON ensemble.pool_logins FOR SELECT TO ensemble_runtime USING (
 principal=session_user AND retired_at IS NULL
 AND principal_oid=(SELECT oid FROM pg_catalog.pg_roles WHERE rolname=session_user)
 AND database_oid=(SELECT oid FROM pg_catalog.pg_database WHERE datname=current_database())
);
REVOKE ALL ON ensemble.pool_logins FROM PUBLIC,ensemble_runtime;
GRANT SELECT (principal,principal_oid,database_oid,tenant,space,version,digest,incarnation) ON ensemble.pool_logins TO ensemble_runtime;

-- A pooled caller still has to satisfy the existing per-request checks.
-- Compare the physical row keys, independently of transaction settings.
-- IN permits the planner to read the single grant once per statement.
DO $$
DECLARE target regclass;
BEGIN
 FOR target IN
   SELECT polrelid::regclass FROM pg_catalog.pg_policy p
   JOIN pg_catalog.pg_class c ON c.oid=p.polrelid
   WHERE c.relnamespace='ensemble'::regnamespace AND p.polname='workspace_boundary'
 LOOP
   EXECUTE format('CREATE POLICY pool_boundary ON %s AS RESTRICTIVE TO ensemble_runtime
     USING (session_user=''ensemble_runtime'' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins))
     WITH CHECK (session_user=''ensemble_runtime'' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins))',target);
 END LOOP;
END $$;

-- Removing access is the sole elevated operation. No input selects a
-- database object or a principal. Keep application roles away from the
-- registry even on a workspace reconfiguration or recovery.
CREATE FUNCTION ensemble.retire_workspace_logins() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER
 SET search_path=pg_catalog,pg_temp AS $$
BEGIN
 IF TG_RELID<>'ensemble.workspaces'::regclass THEN RAISE EXCEPTION 'Invalid trigger origin'; END IF;
 UPDATE ensemble.pool_logins SET retirement=CASE WHEN NEW.recovery_pending THEN 'restore' ELSE 'policy-change' END,
    retired_at=clock_timestamp(),retired_by=session_user
 WHERE (tenant,space)=(OLD.tenant,OLD.space) AND retired_at IS NULL;
 RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION ensemble.retire_workspace_logins() FROM PUBLIC,ensemble_runtime;
CREATE TRIGGER retire_workspace_logins AFTER UPDATE ON ensemble.workspaces
 FOR EACH ROW WHEN ((OLD.config_version,OLD.config_digest,OLD.incarnation,OLD.recovery_pending)
  IS DISTINCT FROM (NEW.config_version,NEW.config_digest,NEW.incarnation,NEW.recovery_pending))
 EXECUTE FUNCTION ensemble.retire_workspace_logins();
