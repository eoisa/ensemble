-- Resolve a current deadline in a bounded primary-key query, even when
-- reused table files have thousands of pages and last ANALYZE saw a
-- single live job. Keep these preferences local to this one lookup.
CREATE FUNCTION ensemble.task_clock(text,text,text,text,text,integer) RETURNS jsonb
 LANGUAGE plpgsql STABLE SECURITY INVOKER STRICT
 SET search_path=pg_catalog SET enable_seqscan=off SET enable_bitmapscan=off AS $$
DECLARE
 result jsonb;
BEGIN
 SELECT CASE WHEN d.mission=$4 THEN jsonb_build_object('until',d.lease_end,'partial',d.partial) END
 INTO result
 FROM ensemble.live_leases d
 WHERE d.tenant=$1 AND d.space=$2 AND d.id=$3 AND d.attempt=$5 AND d.epoch=$6;
 RETURN result;
END
$$;
REVOKE ALL ON FUNCTION ensemble.task_clock(text,text,text,text,text,integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ensemble.task_clock(text,text,text,text,text,integer) TO ensemble_runtime;

CREATE OR REPLACE VIEW ensemble.live_tasks WITH (security_invoker=true) AS
 SELECT t.tenant,t.space,t.id,t.mission,t.task_revision,t.worker_state,t.assigned_at,t.parent_id,
  CASE WHEN t.worker_state='running' THEN t.data || coalesce(
    ensemble.task_clock(t.tenant,t.space,t.id,t.mission,t.data->>'attempt',(t.data->>'epoch')::int),
    '{"until":"0001-01-01T00:00:00Z","partial":0}'::jsonb)
  ELSE t.data END AS data
 FROM ensemble.tasks t;
