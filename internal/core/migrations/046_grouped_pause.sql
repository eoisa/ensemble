-- Keep one statement per ledger so transition-table triggers process
-- the whole change together. Use ordered, locked ranges under the
-- workspace writer lock. The physical locator is local to this one
-- UPDATE and is never retained or used as an assignment identity.
CREATE OR REPLACE FUNCTION ensemble.fence_work(text,text,text,integer,boolean) RETURNS void
 LANGUAGE plpgsql VOLATILE SECURITY INVOKER
 SET search_path=pg_catalog SET enable_sort=off SET enable_seqscan=off SET enable_bitmapscan=off
 SET enable_tidscan=on SET jit=off AS $$
BEGIN
 UPDATE ensemble.expenses e SET data=e.data || CASE WHEN
      (e.data->>'reserved')::bigint=0 AND e.data->>'provider' LIKE 'local/%'
      THEN '{"state":"settled","reference":"unpaid local attempt invalidated"}'::jsonb
      ELSE '{"state":"unknown"}'::jsonb END
 FROM (
   SELECT tableoid AS rel,ctid AS loc FROM ensemble.expenses
   WHERE tenant=$1 AND space=$2 AND mission=$3 AND data->>'state'='held'
   ORDER BY reserved_at,id FOR NO KEY UPDATE
 ) chosen
 WHERE e.tenant=$1 AND e.space=$2 AND e.mission=$3 AND e.data->>'state'='held'
   AND e.tableoid=chosen.rel AND e.ctid=chosen.loc;

 -- Keep these separate. Combining the ranges with UNION ALL can cause
 -- a generic plan to scan the entire workspace on the outer side.
 IF $5 THEN
   UPDATE ensemble.tasks t SET data=(t.data-'partial') || jsonb_build_object(
      'state','cancelled','epoch',(t.data->>'epoch')::int+1,'until','0001-01-01T00:00:00Z')
   FROM (
     SELECT tableoid AS rel,ctid AS loc FROM ensemble.tasks
     WHERE tenant=$1 AND space=$2 AND mission=$3 AND task_revision=$4
       AND worker_state NOT IN ('accepted','cancelled')
     ORDER BY worker_state,id COLLATE "C" FOR NO KEY UPDATE
   ) chosen
   WHERE t.tenant=$1 AND t.space=$2 AND t.mission=$3 AND t.task_revision=$4
     AND t.worker_state NOT IN ('accepted','cancelled')
     AND t.tableoid=chosen.rel AND t.ctid=chosen.loc;
 ELSE
   UPDATE ensemble.tasks t SET data=(t.data-'partial') || jsonb_build_object(
      'state','ready','epoch',(t.data->>'epoch')::int+1,'until','0001-01-01T00:00:00Z')
   FROM (
     SELECT tableoid AS rel,ctid AS loc FROM ensemble.tasks
     WHERE tenant=$1 AND space=$2 AND mission=$3 AND task_revision=$4
       AND worker_state='running' AND worker_state NOT IN ('accepted','cancelled')
     ORDER BY id COLLATE "C" FOR NO KEY UPDATE
   ) chosen
   WHERE t.tenant=$1 AND t.space=$2 AND t.mission=$3 AND t.task_revision=$4
     AND t.worker_state='running' AND t.tableoid=chosen.rel AND t.ctid=chosen.loc;
 END IF;
END
$$;
