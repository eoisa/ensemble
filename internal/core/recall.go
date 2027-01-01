package core

import (
	"context"
	"time"
)

// A recall is a database admission fence. ReturnedAt is a later observation
// by this service, never an assertion that a provider cancelled remote work.
type Recall struct {
	Mission        string     `json:"mission"`
	Revision       int        `json:"revision"`
	Generation     int        `json:"generation"`
	Previous       int        `json:"previous,omitempty"`
	Actor          string     `json:"actor"`
	State          string     `json:"state"`
	StartedAt      time.Time  `json:"startedAt"`
	LockedAt       time.Time  `json:"lockedAt"`
	FencedAt       time.Time  `json:"fencedAt"`
	Assigned       int        `json:"assigned"`
	Returned       int        `json:"returned"`
	LastReturn     *time.Time `json:"lastReturn,omitempty"`
	LastResolution *time.Time `json:"lastResolution,omitempty"`
	Maximum        int        `json:"maximum"`
	EarlierMissing int        `json:"earlierMissing"`
	// These three counters cover the whole mission at read time. Several
	// pauses can precede reconciliation of the same external effect.
	UnknownBills   int                `json:"unknownBills"`
	AtRisk         int64              `json:"atRisk"`
	UnknownEffects int                `json:"unknownEffects"`
	Work           Page[RecalledWork] `json:"work"`
}

type RecalledWork struct {
	Task       string     `json:"task"`
	Attempt    string     `json:"attempt"`
	ReturnedAt *time.Time `json:"returnedAt,omitempty"`
	ResolvedAt *time.Time `json:"resolvedAt,omitempty"`
	Resolution string     `json:"resolution,omitempty"`
	Bill       string     `json:"bill"`
}

func (t *Tx) captureRecall(m Mission) int {
	var n int
	t.read("SELECT ensemble.capture_recall($1,$2,$3,$4)", &n, t.Tenant, t.Space, m.ID, m.Generation)
	return n
}

// The DB transaction starts before acquiring the writer lock. All three
// samples use the same database clock. Commit and the HTTP reply come later.
func (t *Tx) recordRecall(m Mission, n int) {
	t.exec(`INSERT INTO ensemble.recalls(tenant,space,mission,generation,revision,actor,state,started_at,locked_at,fenced_at,assigned)
 VALUES($1,$2,$3,$4,$5,$6,$7,transaction_timestamp(),$8,clock_timestamp(),$9)`,
		t.Tenant, t.Space, m.ID, m.Generation, m.Revision, t.Actor.ID, m.State, t.Now, n)
}

// An unknown reservation can resolve after a worker returned, or before
// it does if an operator accepts the maximum charge. Keep both timestamps.
func (t *Tx) resolvedRecall(e Expense) {
	kind := "worker"
	if t.Actor.ID != "ensemble-system" {
		kind = "maximum"
	}
	t.exec(`INSERT INTO ensemble.recalled_work AS r(tenant,space,mission,generation,attempt,resolved_at,resolution)
 SELECT tenant,space,mission,generation,$4,clock_timestamp(),$5 FROM ensemble.recalls c
 WHERE tenant=$1 AND space=$2 AND mission=$3 AND assigned>0
   AND (SELECT $4=ANY(attempts) FROM ensemble.recall_pages WHERE tenant=$1 AND space=$2 AND mission=$3
     AND generation=c.generation AND last_attempt>=$4 ORDER BY last_attempt LIMIT 1)
 ORDER BY generation DESC LIMIT 1
 ON CONFLICT (tenant,space,mission,generation,attempt)
 DO UPDATE SET resolved_at=excluded.resolved_at,resolution=excluded.resolution WHERE r.resolved_at IS NULL`,
		t.Tenant, t.Space, e.Mission, e.Attempt, kind)
}

// Each ID must occur on its own sorted page. A late reply to an earlier
// lease on this same task cannot clear the new holder's warning.
func (t *Tx) returnedRecall(m Mission, keys []string) bool {
	var found int
	return t.read(`WITH matched AS MATERIALIZED (
 SELECT i.id FROM unnest($5::text[]) AS i(id)
 WHERE (SELECT i.id=ANY(attempts) FROM ensemble.recall_pages WHERE tenant=$1 AND space=$2 AND mission=$3
   AND generation=$4 AND last_attempt>=i.id ORDER BY last_attempt LIMIT 1)
 ), stamp AS (
 INSERT INTO ensemble.recalled_work AS r(tenant,space,mission,generation,attempt,returned_at)
 SELECT $1,$2,$3,$4,id,statement_timestamp() FROM matched ORDER BY id
 ON CONFLICT (tenant,space,mission,generation,attempt)
 DO UPDATE SET returned_at=excluded.returned_at WHERE r.returned_at IS NULL
 ) SELECT count(*) FROM matched`, &found, t.Tenant, t.Space, m.ID, m.Generation+1, keys) && found == len(keys)
}

// MaxReturnBatch limits the number of receipts per acknowledgment. No
// result, model usage or charge may travel through this path.
const MaxReturnBatch = 128

// ReturnRecalled is used after a rejected dispatch gate or cancellation
// of a free local job. It never accepts a grade or releases a reservation.
// Every item must match a receipt for this executor and the original input.
func (s *Store) ReturnRecalled(ctx context.Context, jobs []Job) error {
	if !s.HandlesTasks() {
		return ErrDenied
	}
	if len(jobs) == 0 || len(jobs) > MaxReturnBatch {
		return ErrInvalid
	}
	first := jobs[0]
	keys := make([]string, len(jobs))
	digests := make([]string, len(jobs))
	seen := make(map[string]bool, len(jobs))
	for i, j := range jobs {
		if j.Scope != first.Scope || j.Mission.ID != first.Mission.ID || j.Mission.Generation != first.Mission.Generation || j.Task.Attempt == "" || seen[j.Task.Attempt] {
			return ErrInvalid
		}
		keys[i] = j.Task.Attempt
		seen[keys[i]] = true
		digests[i] = j.digest()
	}
	// A shared workspace lock orders every confirmation after the stop.
	// Immutable receipt pages permit concurrent writes to independent return
	// rows. The insert takes row locks in ID order even for repeated batches.
	return s.run(ctx, Principal{Scope: first.Scope}, txReturn, func(t *Tx) error {
		t.settlementKeys()
		inputs := list[Exposure](t, `SELECT coalesce((SELECT data FROM ensemble.exposures WHERE tenant=$1 AND space=$2 AND id=i.id),'{}'::jsonb)
  FROM unnest($3::text[]) WITH ORDINALITY AS i(id,n) ORDER BY i.n`, t.Tenant, t.Space, keys)
		if len(inputs) != len(jobs) {
			return ErrStale
		}
		for i, j := range jobs {
			if !t.issued(inputs[i], j, digests[i]) {
				return ErrStale
			}
		}
		if !t.returnedRecall(first.Mission, keys) {
			return ErrStale
		}
		return t.failure
	})
}

// Recall pages one specific fence, even after the mission has resumed.
func (t *Tx) Recall(id string, generation int, after string) (Recall, error) {
	return t.recall(id, generation, after, false)
}

// ReturnPageSize is a multiple of the immutable 64-attempt receipt page.
const ReturnPageSize = 16 * PageSize

// ReturnPage batches 16 stored receipt pages for a completed local
// return. Pin the generation and recheck authority on every request.
// Remote liabilities and earlier missing returns remain explicit.
func (t *Tx) ReturnPage(id string, generation int, after string) (Recall, error) {
	if generation < 1 {
		return Recall{}, ErrInvalid
	}
	return t.recall(id, generation, after, true)
}

func (t *Tx) recall(id string, generation int, after string, export bool) (Recall, error) {
	var r Recall
	m, err := t.Mission(id)
	if err != nil {
		return r, err
	}
	if !t.Actor.Security() && !t.canControl(m) {
		return r, ErrDenied
	}
	if generation < 0 || after != "" && (!ValidID(after) || generation == 0) {
		return r, ErrInvalid
	}
	if generation == 0 {
		generation = m.LastRecall
	}
	if generation == 0 {
		return r, ErrMissing
	}
	defer t.preferRange()()
	var count int
	if !t.read(`SELECT jsonb_build_object('mission',mission,'revision',revision,'generation',generation,
 'state',state,'actor',actor,'startedAt',started_at,'lockedAt',locked_at,'fencedAt',fenced_at,'assigned',assigned,
 'previous',coalesce((SELECT generation FROM ensemble.recalls WHERE tenant=$1 AND space=$2 AND mission=$3
   AND generation<$4 ORDER BY generation DESC LIMIT 1),0))
 FROM ensemble.recalls WHERE tenant=$1 AND space=$2 AND mission=$3 AND generation=$4`,
		&r, t.Tenant, t.Space, id, generation) {
		return Recall{}, ErrMissing
	}
	args := []any{t.Tenant, t.Space, id, generation}
	err = t.db.QueryRow(t.ctx, `SELECT count(*),count(returned_at),max(returned_at),max(resolved_at),count(*) FILTER(WHERE resolution='maximum'),
 (SELECT coalesce(sum(assigned),0) FROM ensemble.recalls WHERE tenant=$1 AND space=$2 AND mission=$3 AND generation<$4) -
 (SELECT count(returned_at) FROM ensemble.recalled_work WHERE tenant=$1 AND space=$2 AND mission=$3 AND generation<$4),
 (SELECT count(*) FROM ensemble.expenses WHERE tenant=$1 AND space=$2 AND mission=$3 AND data->>'state'='unknown'),
 (SELECT coalesce(sum((data->>'reserved')::bigint),0)::bigint FROM ensemble.expenses WHERE tenant=$1 AND space=$2 AND mission=$3 AND data->>'state'='unknown'),
 (SELECT count(*) FROM ensemble.effects WHERE tenant=$1 AND space=$2 AND mission=$3 AND data->>'state'='unknown')
 FROM ensemble.recalled_work WHERE tenant=$1 AND space=$2 AND mission=$3 AND generation=$4`, args...).Scan(
		&count, &r.Returned, &r.LastReturn, &r.LastResolution, &r.Maximum, &r.EarlierMissing, &r.UnknownBills, &r.AtRisk, &r.UnknownEffects)
	if err != nil {
		return Recall{}, err
	}
	if count > r.Assigned || r.EarlierMissing < 0 {
		return Recall{}, ErrConflict
	}
	if after != "" {
		var exists bool
		if !t.read(`SELECT EXISTS(SELECT 1 FROM ensemble.recall_pages WHERE tenant=$1 AND space=$2 AND mission=$3 AND generation=$4 AND last_attempt=$5)`, &exists, append(args, after)...) || !exists {
			return Recall{}, ErrMissing
		}
	}
	limit := PageSize
	if export {
		if r.Assigned != r.Returned {
			return Recall{}, ErrConflict
		}
		limit = ReturnPageSize
	}
	items := list[RecalledWork](t, `WITH page AS MATERIALIZED (
   SELECT attempts FROM ensemble.recall_pages WHERE tenant=$1 AND space=$2 AND mission=$3 AND generation=$4
    AND last_attempt>$5 ORDER BY last_attempt LIMIT $7
 ), selected AS MATERIALIZED (
   SELECT u.id,(SELECT data FROM ensemble.expenses WHERE tenant=$1 AND space=$2 AND mission=$3 AND id=u.id) AS bill,
    (SELECT jsonb_build_object('returnedAt',returned_at,'resolvedAt',resolved_at,'resolution',resolution)
      FROM ensemble.recalled_work WHERE tenant=$1 AND space=$2 AND mission=$3 AND generation=$4 AND attempt=u.id) AS stamp
   FROM page CROSS JOIN LATERAL unnest(page.attempts) AS u(id) ORDER BY u.id LIMIT $6
 )
 SELECT jsonb_build_object('task',bill->>'task','attempt',id,'bill',coalesce(bill->>'state','missing'))
  ||coalesce(stamp,'{}'::jsonb) FROM selected ORDER BY id`, append(args, after, limit+1, limit/PageSize+1)...)
	r.Work = page(items, limit, r.Revision, func(x RecalledWork) string { return x.Attempt })
	return r, t.failure
}
