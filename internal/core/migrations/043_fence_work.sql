-- An invalidation must visit only the affected mission's open attempts.
-- Give the inner range its own order, even while the planner still
-- expects only one receipt to exist anywhere in the workspace.
CREATE INDEX held_by_mission ON ensemble.expenses(mission,tenant,space,reserved_at,id)
 WHERE data->>'state'='held';

-- Exclude the expiry index from a primary key lookup. A plan for a
-- nearly empty table can otherwise visit every deadline in the workspace.
DROP INDEX ensemble.live_expiry;
CREATE INDEX live_expiry ON ensemble.live_leases(mission,tenant,space,lease_end)
 WHERE mission IS NOT NULL;

CREATE FUNCTION ensemble.fence_work(text,text,text,integer,boolean) RETURNS void
 LANGUAGE plpgsql VOLATILE SECURITY INVOKER
 SET search_path=pg_catalog SET enable_sort=off SET enable_seqscan=off AS $$
BEGIN
 -- Recheck eligibility on the selected rows. A separate outer mission
 -- condition could choose the entire mission's billing history for this
 -- second step instead of the primary-key probes.
 UPDATE ensemble.expenses e SET data=e.data || CASE WHEN
      (e.data->>'reserved')::bigint=0 AND e.data->>'provider' LIKE 'local/%'
      THEN '{"state":"settled","reference":"unpaid local attempt invalidated"}'::jsonb
      ELSE '{"state":"unknown"}'::jsonb END
    WHERE e.tenant=$1 AND e.space=$2
      AND CASE WHEN e.mission=$3 THEN e.data->>'state'='held' ELSE false END
      AND e.id=ANY(ARRAY(
      SELECT x.id FROM ensemble.expenses x WHERE x.tenant=$1 AND x.space=$2 AND x.mission=$3
        AND x.data->>'state'='held' ORDER BY x.reserved_at,x.id
    ));
 UPDATE ensemble.tasks SET data=(data-'partial') || jsonb_build_object(
      'state',CASE WHEN $5 THEN 'cancelled' ELSE 'ready' END,
      'epoch',(data->>'epoch')::int+1,'until','0001-01-01T00:00:00Z')
    WHERE tenant=$1 AND space=$2
      AND CASE WHEN mission=$3 AND task_revision=$4
        THEN worker_state='running' OR ($5 AND worker_state NOT IN ('accepted','cancelled'))
        ELSE false END
      AND id=ANY(ARRAY(
        SELECT id FROM ensemble.tasks WHERE tenant=$1 AND space=$2 AND mission=$3 AND task_revision=$4
          AND worker_state IS NOT NULL
          AND (worker_state='running' OR ($5 AND worker_state NOT IN ('accepted','cancelled')))
        ORDER BY worker_state,assigned_at,id
      ));
END
$$;
REVOKE ALL ON FUNCTION ensemble.fence_work(text,text,text,integer,boolean) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ensemble.fence_work(text,text,text,integer,boolean) TO ensemble_runtime;

-- A tiny, frequently reused table can cause the trigger's cached
-- plan to scan every new deadline until the next statistics refresh.
ALTER FUNCTION ensemble.task_lease_change() SET enable_seqscan=off;
