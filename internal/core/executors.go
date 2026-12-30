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
		t.read(`SELECT EXISTS(SELECT 1 FROM isa.exposures
      WHERE tenant=$1 AND space=$2 AND for_mission=$3 AND for_revision=$4
      AND coalesce(data->>'executor','legacy')=$5)`, &ok, t.Tenant, t.Space, m.ID, m.Revision, after)
		if !ok {
			return Page[ExecutorUsage]{}, ErrMissing
		}
	}
	rows := list[ExecutorUsage](t, `WITH grouped AS (
   SELECT coalesce(x.data->>'executor','legacy') AS executor,
     coalesce(x.data->>'poolTag','legacy') AS pool,
     min(e.reserved_at) AS first_at, max(e.reserved_at) AS last_at, count(*) AS issued,
     count(*) FILTER(WHERE e.data->>'state'='settled') AS settled,
     count(*) FILTER(WHERE e.data->>'state'='held') AS outstanding,
     count(*) FILTER(WHERE e.data->>'state'='unknown') AS unknown_calls,
     count(*) FILTER(WHERE e.data->>'expired'='true') AS expired,
     count(g.attempt) AS graded, count(o.attempt) AS recorded,
     sum((e.data->>'charged')::bigint) AS charged,
     sum(CASE WHEN e.data->>'state'='settled' THEN 0 ELSE (e.data->>'reserved')::bigint END) AS reserved
   FROM isa.exposures x
    JOIN isa.expenses e ON e.tenant=$1 AND e.space=$2 AND e.mission=$3 AND e.id=x.id
    LEFT JOIN isa.corpus_grades g ON g.tenant=$1 AND g.space=$2 AND g.mission=$3 AND g.attempt=x.id
    LEFT JOIN isa.observations o ON o.tenant=$1 AND o.space=$2 AND o.mission=$3 AND o.revision=$4 AND o.attempt=x.id
   WHERE x.tenant=$1 AND x.space=$2 AND x.for_mission=$3 AND x.for_revision=$4
     AND coalesce(x.data->>'executor','legacy')>$5
   GROUP BY 1,2
 )
 SELECT jsonb_build_object('executor',executor,'poolTag',pool,'first',first_at,'last',last_at,
     'issued',issued,'settled',settled,'outstanding',outstanding,'unknown',unknown_calls,
     'expired',expired,'graded',graded,'recorded',recorded,'charged',charged,'reserved',reserved)
 FROM grouped ORDER BY executor LIMIT $6`, t.Tenant, t.Space, m.ID, m.Revision, after, ExecutorPageSize+1)
	return page(rows, ExecutorPageSize, m.Revision, func(r ExecutorUsage) string { return r.Executor }), t.failure
}
