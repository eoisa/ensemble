-- On a nearly empty table with many dead index entries the planner can
-- prefer a narrow quota index for one receipt, or a state index for an
-- ordered page. Each secondary path below requires the selector used by
-- that family of queries. A lookup by primary key supplies none of them.
-- A NULL attempt was already exempt from the original unique index.
DROP INDEX ensemble.single_worker;
DROP INDEX ensemble.account_window;
DROP INDEX ensemble.expenses_by_mission;
DROP INDEX ensemble.expense_priority;
CREATE UNIQUE INDEX single_worker ON ensemble.expenses((data->>'attempt'),tenant,space)
 WHERE (data->>'attempt') IS NOT NULL;
CREATE INDEX account_window ON ensemble.expenses(quota_account,tenant,space,reserved_at)
 WHERE quota_account IS NOT NULL;
CREATE INDEX expenses_by_mission ON ensemble.expenses(mission,tenant,space,(data->>'state'))
 WHERE (data->>'state') IS NOT NULL;
CREATE INDEX expense_priority ON ensemble.expenses(mission,tenant,space,unresolved DESC,reserved_at DESC,id DESC)
 WHERE mission IS NOT NULL;

-- The boundary second can be partially included in the rolling minute.
-- Sum the actual reservations in that fraction only. A narrow primary
-- index scan can otherwise re-read the owner's entire billing history.
CREATE FUNCTION ensemble.window_edge(text,text,text,timestamptz)
 RETURNS TABLE(r bigint,t numeric) LANGUAGE sql STABLE SECURITY INVOKER ROWS 1
 SET search_path=pg_catalog SET enable_sort=off
 AS $$
 SELECT count(*),coalesce(sum(n),0) FROM (
   SELECT (data->>'tokens')::bigint AS n FROM ensemble.expenses
   WHERE tenant=$1 AND space=$2 AND quota_account=$3 AND reserved_at>$4
     AND reserved_at<date_trunc('second',$4)+interval '1 second'
   ORDER BY reserved_at OFFSET 0
 ) selected
 $$;
REVOKE ALL ON FUNCTION ensemble.window_edge(text,text,text,timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ensemble.window_edge(text,text,text,timestamptz) TO ensemble_runtime;
