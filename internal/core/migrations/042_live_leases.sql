-- Quiesce workers for this upgrade. Keep a task's original grant in its
-- document. Only the current deadline and provisional count are mutable
-- during a heartbeat. Release these narrow rows on every state transition.
CREATE TABLE ensemble.live_leases (
 tenant text NOT NULL,
 space text NOT NULL,
 id text NOT NULL,
 mission text NOT NULL,
 attempt text NOT NULL CHECK(attempt<>''),
 epoch integer NOT NULL,
 lease_end timestamptz NOT NULL CHECK(isfinite(lease_end)),
 partial integer NOT NULL DEFAULT 0 CHECK(partial BETWEEN 0 AND 4000000),
 PRIMARY KEY(tenant,space,id),
 FOREIGN KEY(tenant,space,id) REFERENCES ensemble.tasks(tenant,space,id) ON DELETE CASCADE
);
-- Leave only the primary key eligible for scope + task lookups, even
-- when planner statistics describe a just-created, empty workspace.
CREATE INDEX live_expiry ON ensemble.live_leases(mission,tenant,space,lease_end);

-- Run while the migration owner holds the exclusive service lock. No
-- earlier extensions exist outside the task document at this point.
ALTER TABLE ensemble.tasks NO FORCE ROW LEVEL SECURITY;
INSERT INTO ensemble.live_leases
 SELECT tenant,space,id,mission,data->>'attempt',(data->>'epoch')::int,lease_end,
        coalesce((data->>'partial')::int,0)
 FROM ensemble.tasks WHERE worker_state='running';
ALTER TABLE ensemble.tasks FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.live_leases ENABLE ROW LEVEL SECURITY;
ALTER TABLE ensemble.live_leases FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON ensemble.live_leases
 USING (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true))
 WITH CHECK (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true));
CREATE POLICY pool_boundary ON ensemble.live_leases AS RESTRICTIVE TO ensemble_runtime
 USING (session_user='ensemble_runtime' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins))
 WITH CHECK (session_user='ensemble_runtime' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins));
REVOKE ALL ON ensemble.live_leases FROM PUBLIC,ensemble_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON ensemble.live_leases TO ensemble_runtime;

CREATE FUNCTION ensemble.task_lease_change() RETURNS trigger LANGUAGE plpgsql
 SECURITY INVOKER SET search_path=pg_catalog AS $$
BEGIN
 IF NEW.worker_state='running' THEN
  INSERT INTO ensemble.live_leases(tenant,space,id,mission,attempt,epoch,lease_end,partial)
    VALUES(NEW.tenant,NEW.space,NEW.id,NEW.mission,NEW.data->>'attempt',
           (NEW.data->>'epoch')::int,NEW.lease_end,coalesce((NEW.data->>'partial')::int,0))
    ON CONFLICT(tenant,space,id) DO UPDATE SET
      attempt=excluded.attempt,epoch=excluded.epoch,lease_end=excluded.lease_end,partial=excluded.partial;
 ELSE
  DELETE FROM ensemble.live_leases WHERE tenant=OLD.tenant AND space=OLD.space AND id=OLD.id;
 END IF;
 RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION ensemble.task_lease_change() FROM PUBLIC,ensemble_runtime;
CREATE TRIGGER task_lease_insert AFTER INSERT ON ensemble.tasks
 FOR EACH ROW WHEN(NEW.worker_state='running')
 EXECUTE FUNCTION ensemble.task_lease_change();
CREATE TRIGGER task_lease_update AFTER UPDATE ON ensemble.tasks
 FOR EACH ROW WHEN(OLD.worker_state='running' OR NEW.worker_state='running')
 EXECUTE FUNCTION ensemble.task_lease_change();

-- Only point reads of running tasks need a clock. A missing or mismatched
-- clock grants no time even if the original task document has time left.
CREATE VIEW ensemble.live_tasks WITH (security_invoker=true) AS
 SELECT t.tenant,t.space,t.id,t.mission,t.task_revision,t.worker_state,t.assigned_at,t.parent_id,
  CASE WHEN t.worker_state='running' THEN t.data || coalesce((
    SELECT CASE WHEN d.mission=t.mission THEN jsonb_build_object('until',d.lease_end,'partial',d.partial) END
    FROM ensemble.live_leases d
    WHERE d.tenant=t.tenant AND d.space=t.space AND d.id=t.id
      AND d.attempt=t.data->>'attempt' AND d.epoch=(t.data->>'epoch')::int
  ),'{"until":"0001-01-01T00:00:00Z","partial":0}'::jsonb)
  ELSE t.data END AS data
 FROM ensemble.tasks t;
REVOKE ALL ON ensemble.live_tasks FROM PUBLIC,ensemble_runtime;
GRANT SELECT ON ensemble.live_tasks TO ensemble_runtime;

CREATE OR REPLACE FUNCTION ensemble.expired_tasks(text,text,text,timestamptz)
 RETURNS SETOF jsonb LANGUAGE sql STABLE SECURITY INVOKER ROWS 8
 SET search_path=pg_catalog SET enable_sort=off
 AS $$
 SELECT (SELECT t.data FROM ensemble.live_tasks t
          WHERE t.tenant=$1 AND t.space=$2 AND t.id=d.id AND t.mission=$3 AND t.worker_state='running')
 FROM ensemble.live_leases d WHERE d.tenant=$1 AND d.space=$2 AND d.mission=$3
   AND d.lease_end<=$4 ORDER BY d.lease_end LIMIT 8
 $$;
DROP INDEX ensemble.expiring_leases;
