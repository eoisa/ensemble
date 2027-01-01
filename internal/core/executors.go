package core

import "time"

// ExecutorUsage accounts for task attempts on one service instance.
// These are ledger counts, never estimates of simultaneous useful work.
type ExecutorUsage struct {
	Executor    string    `json:"executor"`
	PoolTag     string    `json:"poolTag"`
	First       time.Time `json:"first"`
	Last        time.Time `json:"last"`
	Issued      int       `json:"issued"`
	Settled     int       `json:"settled"`
	Outstanding int       `json:"outstanding"`
	Unknown     int       `json:"unknown"`
	Expired     int       `json:"expired"`
	Graded      int       `json:"graded"`
	Recorded    int       `json:"recorded"`
	Charged     int64     `json:"charged"`
	Reserved    int64     `json:"reserved"`
}

const ExecutorPageSize = 16

// Only current, visible revisions may disclose operator attribution. A
// legacy entry has no recorded process. Do not assign one by inference.
func (t *Tx) Executors(m Mission, after string) (Page[ExecutorUsage], error) {
	if !t.Actor.Security() {
		return Page[ExecutorUsage]{}, ErrDenied
	}
	if m.Withheld >= m.Revision || !t.sourcesClear(m) {
		return Page[ExecutorUsage]{}, ErrMissing
	}
	if after != "" {
		var ok bool
		t.read(`SELECT EXISTS(SELECT 1 FROM ensemble.exposures
      WHERE tenant=$1 AND space=$2 AND for_mission=$3 AND for_revision=$4
      AND coalesce(data->>'executor','legacy')=$5)`, &ok, t.Tenant, t.Space, m.ID, m.Revision, after)
		if !ok {
			return Page[ExecutorUsage]{}, ErrMissing
		}
	}
	// Each scoped stream has at most one row per attempt. Fold those
	// immutable identities before grouping by process. This avoids
	// repeated full scans of cold, unanalysed tables under row security.
	rows := list[ExecutorUsage](t, `WITH parts AS (
   SELECT id,coalesce(data->>'executor','legacy') AS executor,
     coalesce(data->>'poolTag','legacy') AS pool,
     NULL::timestamptz AS at, NULL::text AS state, NULL::boolean AS expired,
     NULL::bigint AS charged, NULL::bigint AS reserved, false AS graded, false AS observed
   FROM ensemble.exposures
   WHERE tenant=$1 AND space=$2 AND for_mission=$3 AND for_revision=$4
     AND coalesce(data->>'executor','legacy')>$5
   UNION ALL
   SELECT id,NULL,NULL,reserved_at,data->>'state',data->>'expired'='true',
     (data->>'charged')::bigint,(data->>'reserved')::bigint,false,false
   FROM ensemble.expenses WHERE tenant=$1 AND space=$2 AND mission=$3
   UNION ALL
   SELECT attempt,NULL,NULL,NULL,NULL,NULL,NULL,NULL,true,false
   FROM ensemble.corpus_grades WHERE tenant=$1 AND space=$2 AND mission=$3
   UNION ALL
   SELECT attempt,NULL,NULL,NULL,NULL,NULL,NULL,NULL,false,true
   FROM ensemble.observations WHERE tenant=$1 AND space=$2 AND mission=$3 AND revision=$4
 ), matched AS (
   SELECT id,max(executor) AS executor,max(pool) AS pool,max(at) AS at,
     max(state) AS state,bool_or(expired) AS expired,max(charged) AS charged,
     max(reserved) AS reserved,bool_or(graded) AS graded,bool_or(observed) AS observed
   FROM parts GROUP BY id HAVING count(executor)=1 AND count(at)=1
 ), grouped AS (
   SELECT executor,pool,min(at) AS first_at,max(at) AS last_at,count(*) AS issued,
     count(*) FILTER(WHERE state='settled') AS settled,
     count(*) FILTER(WHERE state='held') AS outstanding,
     count(*) FILTER(WHERE state='unknown') AS unknown_calls,
     count(*) FILTER(WHERE expired) AS expired,
     count(*) FILTER(WHERE graded) AS graded, count(*) FILTER(WHERE observed) AS recorded,
     sum(charged) AS charged,
     sum(CASE WHEN state='settled' THEN 0 ELSE reserved END) AS reserved
   FROM matched GROUP BY 1,2
 )
 SELECT jsonb_build_object('executor',executor,'poolTag',pool,'first',first_at,'last',last_at,
     'issued',issued,'settled',settled,'outstanding',outstanding,'unknown',unknown_calls,
     'expired',expired,'graded',graded,'recorded',recorded,'charged',charged,'reserved',reserved)
 FROM grouped ORDER BY executor LIMIT $6`, t.Tenant, t.Space, m.ID, m.Revision, after, ExecutorPageSize+1)
	return page(rows, ExecutorPageSize, m.Revision, func(r ExecutorUsage) string { return r.Executor }), t.failure
}
