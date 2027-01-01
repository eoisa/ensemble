-- Completed workers do not belong on the path used to recall live
-- work. Keep this range ordered independently from the history pages.
CREATE INDEX revocable_tasks ON ensemble.tasks(mission,task_revision,tenant,space,worker_state,id COLLATE "C")
 WHERE worker_state NOT IN ('accepted','cancelled');

-- With a cached plan PostgreSQL 16 can use the workspace prefix of the
-- primary key and then filter every row for id = ANY(array). Select
-- each scope in order and recheck each current target by its full key.
-- The caller holds the workspace writer lock for this whole operation.
CREATE OR REPLACE FUNCTION ensemble.fence_work(text,text,text,integer,boolean) RETURNS void
 LANGUAGE plpgsql VOLATILE SECURITY INVOKER
 SET search_path=pg_catalog SET enable_sort=off SET enable_seqscan=off SET enable_bitmapscan=off AS $$
DECLARE
 target text;
BEGIN
 FOR target IN
      SELECT x.id FROM ensemble.expenses x WHERE x.tenant=$1 AND x.space=$2 AND x.mission=$3
        AND x.data->>'state'='held' ORDER BY x.reserved_at,x.id
 LOOP
   UPDATE ensemble.expenses e SET data=e.data || CASE WHEN
      (e.data->>'reserved')::bigint=0 AND e.data->>'provider' LIKE 'local/%'
      THEN '{"state":"settled","reference":"unpaid local attempt invalidated"}'::jsonb
      ELSE '{"state":"unknown"}'::jsonb END
    WHERE e.tenant=$1 AND e.space=$2
      AND CASE WHEN e.mission=$3 THEN e.data->>'state'='held' ELSE false END
      AND e.id=target;
 END LOOP;
 FOR target IN
   (SELECT id FROM ensemble.tasks WHERE NOT $5 AND tenant=$1 AND space=$2
      AND mission=$3 AND task_revision=$4 AND worker_state='running'
      AND worker_state NOT IN ('accepted','cancelled')
      ORDER BY id COLLATE "C")
   UNION ALL
   (SELECT id FROM ensemble.tasks WHERE $5 AND tenant=$1 AND space=$2
      AND mission=$3 AND task_revision=$4 AND worker_state NOT IN ('accepted','cancelled')
      ORDER BY worker_state,id COLLATE "C")
 LOOP
   UPDATE ensemble.tasks SET data=(data-'partial') || jsonb_build_object(
      'state',CASE WHEN $5 THEN 'cancelled' ELSE 'ready' END,
      'epoch',(data->>'epoch')::int+1,'until','0001-01-01T00:00:00Z')
    WHERE tenant=$1 AND space=$2
      AND CASE WHEN mission=$3 AND task_revision=$4
        THEN worker_state='running' OR ($5 AND worker_state NOT IN ('accepted','cancelled'))
        ELSE false END
      AND id=target;
 END LOOP;
END
$$;

-- The two immediate foreign-key checks are primary-key probes. Apply
-- this preference inside the statement as well as in the worker's
-- broader transaction, including on a freshly prepared connection.
CREATE FUNCTION ensemble.record_model_starts(text,text,text[],timestamptz)
 RETURNS integer LANGUAGE sql VOLATILE SECURITY INVOKER STRICT
 SET search_path=pg_catalog SET enable_seqscan=off SET enable_bitmapscan=off AS $$
 WITH started AS (
   INSERT INTO ensemble.model_starts(tenant,space,attempt,started_at)
   SELECT $1,$2,a.id,$4 FROM unnest($3) AS a(id)
   WHERE cardinality($3) BETWEEN 1 AND 32
   ON CONFLICT DO NOTHING RETURNING 1
 )
 SELECT count(*)::integer FROM started
$$;
REVOKE ALL ON FUNCTION ensemble.record_model_starts(text,text,text[],timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ensemble.record_model_starts(text,text,text[],timestamptz) TO ensemble_runtime;
