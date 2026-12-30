-- Make each index eligible for the matching lookup. A plan for a
-- two-row table can otherwise prefer a single short index even when
-- its first unbound field would require scanning an entire mission.
DROP INDEX isa.task_page;
DROP INDEX isa.task_state_page;
DROP INDEX isa.task_children;
DROP INDEX isa.assignment_history;
DROP INDEX isa.exposure_mission;
CREATE INDEX task_page ON isa.tasks(tenant,space,mission,task_revision,assigned_at,id)
 WHERE task_revision IS NOT NULL;
CREATE INDEX task_state_page ON isa.tasks(tenant,space,mission,task_revision,worker_state,assigned_at,id)
 WHERE task_revision IS NOT NULL AND worker_state IS NOT NULL;
CREATE INDEX task_children ON isa.tasks(tenant,space,mission,parent_id,assigned_at DESC,id)
 WHERE parent_id IS NOT NULL;
CREATE INDEX assignment_history ON isa.tasks(mission,task_revision,tenant,space,id)
 WHERE task_revision IS NOT NULL;
CREATE INDEX exposure_mission ON isa.exposures(for_mission,tenant,space,for_revision,id)
 WHERE for_mission IS NOT NULL;

-- An estimate of one result can make a scan of the whole customer look
-- cheaper than the index in delivery order. Scope the preference to one
-- lookup. Execute with exactly the calling role and its current row policy.
CREATE FUNCTION isa.next_tasks(text,integer,timestamptz,integer,text,text)
 RETURNS SETOF jsonb LANGUAGE sql STABLE SECURITY INVOKER ROWS 32
 SET search_path=pg_catalog SET enable_sort=off
 AS $$
 SELECT data FROM isa.tasks WHERE tenant=$5 AND space=$6 AND mission=$1 AND worker_state='ready'
   AND task_revision=$2 AND ready_at<=$3
   ORDER BY verifier DESC,ready_at,id LIMIT least(32,$4)
 $$;
CREATE FUNCTION isa.expired_tasks(text,text,text,timestamptz)
 RETURNS SETOF jsonb LANGUAGE sql STABLE SECURITY INVOKER ROWS 8
 SET search_path=pg_catalog SET enable_sort=off
 AS $$
 SELECT data FROM isa.tasks WHERE tenant=$1 AND space=$2 AND mission=$3 AND worker_state='running'
   AND lease_end<=$4 ORDER BY lease_end LIMIT 8
 $$;
REVOKE ALL ON FUNCTION isa.next_tasks(text,integer,timestamptz,integer,text,text),
  isa.expired_tasks(text,text,text,timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION isa.next_tasks(text,integer,timestamptz,integer,text,text),
  isa.expired_tasks(text,text,text,timestamptz) TO isa_runtime;

-- Read at most one parent group. A supervisor can have several forks,
-- and completes only after all of its children have completed.
CREATE FUNCTION isa.child_tasks(text,text,text,text,integer,integer)
 RETURNS SETOF jsonb LANGUAGE sql STABLE SECURITY INVOKER ROWS 40
 SET search_path=pg_catalog SET enable_sort=off
 AS $$
 SELECT data FROM isa.tasks WHERE tenant=$1 AND space=$2 AND mission=$3
   AND parent_id=$4 AND task_revision=$5 ORDER BY assigned_at DESC,id LIMIT least(80,$6)
 $$;
CREATE FUNCTION isa.pending_child(text,text,text,text)
 RETURNS boolean LANGUAGE sql STABLE SECURITY INVOKER
 SET search_path=pg_catalog SET enable_sort=off
 AS $$
 SELECT coalesce((SELECT true FROM isa.tasks
    WHERE tenant=$1 AND space=$2 AND mission=$3 AND parent_id=$4 AND worker_state<>'accepted'
    ORDER BY assigned_at DESC,id LIMIT 1),false)
 $$;
REVOKE ALL ON FUNCTION isa.child_tasks(text,text,text,text,integer,integer),
  isa.pending_child(text,text,text,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION isa.child_tasks(text,text,text,text,integer,integer),
  isa.pending_child(text,text,text,text) TO isa_runtime;
