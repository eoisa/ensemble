package core

import (
	"slices"
	"time"

	"github.com/eoisa/ensemble/internal/capacity"
	"github.com/eoisa/ensemble/internal/workset"
)

// MatrixPace is an on-demand warning for a single read snapshot. The
// scheduler, the verifier and the activity ledger never consume the result.
type MatrixPace struct {
	Supply        *MatrixSupply `json:"supply,omitempty"`
	Pools         *PoolTiming   `json:"pools,omitempty"`
	Mission       string        `json:"mission"`
	Revision      int           `json:"revision"`
	Generation    int           `json:"generation"`
	At            time.Time     `json:"at"`
	JobSeconds    int           `json:"jobSeconds"`
	Jobs          int           `json:"jobs"`
	Graded        int           `json:"graded"`
	Unassigned    int           `json:"unassigned"`
	Expired       int           `json:"expired"`
	Unexpired     int           `json:"unexpired"`
	NoPage        int           `json:"noPage"`
	Reported      int           `json:"reportedCases"`
	AssignedCases int           `json:"assignedCases"`
	OldestMS      int64         `json:"oldestMillis"`
	Assessed      int           `json:"assessed"`
	Behind        int           `json:"behind"`
	PastBudget    int           `json:"pastBudget"`
	// Nearest-rank fractions of assigned cases, in basis points. Include
	// unexpired attempts with no completed page, and omit the grade totals.
	Progress *PageFractions `json:"progress,omitempty"`
}
type PageFractions struct {
	Low    int `json:"p10"`
	Median int `json:"p50"`
	High   int `json:"p90"`
}

type paceSample struct {
	MatrixPace
	fractions []int
}

func (s *paceSample) add(issued, expires time.Time, count, partial int) error {
	if count < 1 || count > workset.MaxMatrixBatch || (partial != 0 && !(workset.Entry{Count: count}).PageBoundary(partial)) || issued.IsZero() || expires.IsZero() {
		return ErrConflict
	}
	if !expires.After(s.At) {
		s.Expired++
		return nil
	}
	s.Unexpired++
	s.AssignedCases += count
	s.Reported += partial
	if partial == 0 {
		s.NoPage++
	}
	s.fractions = append(s.fractions, int(int64(partial)*10000/int64(count)))
	age := max(time.Duration(0), s.At.Sub(issued))
	s.OldestMS = max(s.OldestMS, age.Milliseconds())
	budget := time.Duration(s.JobSeconds) * time.Second
	// Issuance precedes worker execution. The worker's monotonic clock,
	// not this wall-clock estimate, controls the actual timeout.
	if age >= budget {
		s.PastBudget++
	}
	if age < max(Lease, budget/4) || count <= 96 {
		return nil
	}
	s.Assessed++
	// Allow one check-in period and one whole 96-case page before
	// warning. Clamp before multiplying to keep the arithmetic bounded.
	elapsed := min(budget, age-Lease/3).Milliseconds()
	if int64(partial+96)*budget.Milliseconds() < elapsed*int64(count) {
		s.Behind++
	}
	return nil
}

func (s *paceSample) finish() (MatrixPace, error) {
	s.Unassigned = s.Jobs - s.Graded - s.Expired - s.Unexpired
	if s.Unassigned < 0 {
		return MatrixPace{}, ErrConflict
	}
	if n := len(s.fractions); n != 0 {
		slices.Sort(s.fractions)
		rank := func(p int) int { return s.fractions[(n*p-1)/100] }
		s.Progress = &PageFractions{rank(10), rank(50), rank(90)}
	}
	return s.MatrixPace, nil
}

// The unique receipt for this attempt is the lookup key. Checking the
// mission and revision in the projection prevents an early, low-cardinality
// plan from walking an entire mission's receipts for every lease.
const matrixPaceSQL = `SELECT l.partial,l.lease_end,coalesce(e.data->>'at',''),e.data->'pack',
 coalesce(e.data->>'provider',''), CASE WHEN $5 THEN coalesce(e.data->>'poolTag','') ELSE '' END, coalesce(e.for_mission=l.mission AND e.for_revision=$4 AND e.data->>'task'=l.id AND e.data->>'attempt'=l.attempt,false)
 FROM ensemble.live_leases l LEFT JOIN LATERAL (
    SELECT data,for_mission,for_revision FROM ensemble.exposures
    WHERE tenant=l.tenant AND space=l.space AND id=l.attempt LIMIT 1
 ) e ON true
 WHERE l.tenant=$1 AND l.space=$2 AND l.mission=$3`

func (t *Tx) MatrixPace(m Mission) (MatrixPace, error) {
	return t.readPace(m, false)
}

func (t *Tx) PoolPace(m Mission) (MatrixPace, error) {
	if !t.Actor.Security() {
		return MatrixPace{}, ErrDenied
	}
	return t.readPace(m, true)
}

func (t *Tx) readPace(m Mission, grouped bool) (MatrixPace, error) {
	var zero MatrixPace
	if !t.Actor.Security() && !(t.Actor.human() && t.Actor.ID == m.Owner) {
		return zero, ErrDenied
	}
	if m.Mode != Evaluation || m.State != "running" || m.Corpus == nil || m.Corpus.Matrix == "" ||
		!m.Corpus.ValidSize() || m.Withheld >= m.Revision || !t.sourcesClear(m) {
		return zero, ErrMissing
	}
	s := paceSample{MatrixPace: MatrixPace{Mission: m.ID, Revision: m.Revision, Generation: m.Generation, At: t.Now, JobSeconds: m.Corpus.JobSeconds, Jobs: m.Corpus.Jobs}}
	if m.Tally != nil {
		s.Graded = m.Tally.Jobs
	}
	defer t.preferRange()()
	pools := poolSamples{}
	rows, err := t.db.Query(t.ctx, matrixPaceSQL, t.Tenant, t.Space, m.ID, m.Revision, grouped)
	if err != nil {
		return zero, err
	}
	defer rows.Close()
	seen := make([]bool, s.Jobs+1)
	reported, jobs := 0, 0
	for rows.Next() {
		var partial int
		var expiry time.Time
		var stamp, provider, tag string
		var entry *workset.Entry
		var linked bool
		if err := rows.Scan(&partial, &expiry, &stamp, &entry, &provider, &tag, &linked); err != nil {
			return zero, err
		}
		if !linked {
			return zero, ErrConflict
		}
		if entry == nil {
			if partial != 0 || provider == m.CheckProvider() {
				return zero, ErrConflict
			}
			continue
		}
		if provider != m.CheckProvider() || !m.Corpus.Accepts(*entry) || seen[entry.Number] {
			return zero, ErrConflict
		}
		seen[entry.Number] = true
		issued, err := time.Parse(time.RFC3339Nano, stamp)
		if err != nil || s.add(issued, expiry, entry.Count, partial) != nil {
			return zero, ErrConflict
		}
		if grouped && pools.add(tag, s.MatrixPace, issued, expiry, entry.Count, partial) != nil {
			return zero, ErrConflict
		}
		if partial > 0 {
			reported += partial
			jobs++
		}
	}
	if err := rows.Err(); err != nil {
		return zero, err
	}
	// Match the mission counter including the last report of any expired
	// attempt. The display itself excludes expired work from all fractions.
	if (m.Partial == nil && jobs > 0) || m.Partial != nil && (m.Partial.Cases != reported || m.Partial.Jobs != jobs) {
		return zero, ErrConflict
	}
	if grouped {
		s.Pools = pools.finish()
	}
	pace, err := s.finish()
	if err != nil {
		return zero, err
	}
	if err := t.attachSupply(m, &pace); err != nil {
		return zero, err
	}
	return pace, nil
}

// MatrixSupply is an upper bound on distinct jobs that could still contribute
// work. An ungraded job can be queued, expired, awaiting verification or
// in flight. None of those states by itself proves activity.
type MatrixSupply struct {
	Plan    string `json:"plan"`
	Phase   string `json:"phase"`
	Target  int    `json:"target"`
	Open    int    `json:"open"`
	ShortBy int    `json:"shortBy"`
}

func (t *Tx) attachSupply(m Mission, pace *MatrixPace) error {
	p := m.Measurement
	if p == nil || p.Revision != m.Revision || p.Generation != m.Generation {
		return nil
	}
	// Rebind the request to this owner, creation time and exact chosen work.
	// Avoid scanning tasks or rebuilding an evidence ledger on each poll.
	w := capacity.Window{Corpus: *m.Corpus}
	plan, err := capacity.DeclareWork(t.measurementOwner(m), p.Request, m.Created, m.Revision, m.Generation,
		p.Context, time.Duration(p.MaxGapNS), w.Commitment())
	if err != nil || plan != *p || !t.matchActivity(m, plan) {
		return ErrConflict
	}
	if t.failure != nil {
		return t.failure
	}
	phase := measurementPhase(m, pace.At)
	if phase == "counting" || phase == "scheduled" {
		open := pace.Jobs - pace.Graded
		pace.Supply = &MatrixSupply{Plan: p.ID, Phase: phase, Target: p.Target, Open: open, ShortBy: max(0, p.Target-open)}
	}
	return nil
}
