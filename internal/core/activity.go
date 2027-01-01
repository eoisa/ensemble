package core

import (
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/capacity"
	"github.com/eoisa/ensemble/internal/observed"
	"github.com/eoisa/ensemble/internal/workset"
)

type checkObservation struct {
	Attempt string           `json:"attempt"`
	Receipt string           `json:"receipt"`
	Data    capacity.Attempt `json:"data"`
}

// Only the trusted model and checker adapters can produce progress. Neither Action nor
// a chat or board payload includes a timing field. This runs after the
// application has accepted the action and before the transaction commits.
func (t *Tx) observation(m Mission, x Task, r Outcome) (checkObservation, bool) {
	if r.Failure != "" || r.Uncertain || x.Revision != m.Revision || m.Withheld >= m.Revision ||
		r.Clock.At().IsZero() || !r.Clock.At().Before(t.Now) {
		return checkObservation{}, false
	}
	provider, _, _ := strings.Cut(x.Provider, "/")
	role, reference := x.Role, r.Reference
	var spans []capacity.Span
	if m.Mode == Evaluation {
		if role != "analyst" || x.Pack == nil || m.Corpus == nil || x.State != "accepted" || x.Provider != m.CheckProvider() || !x.Grant.Verify ||
			r.Grade == nil || !r.Grade.Matches(*x.Pack, *m.Corpus) || !r.Stream.Empty() || !r.Tests[1].Empty() {
			return checkObservation{}, false
		}
		if m.Corpus.Matrix != "" {
			spans = r.Tests[0].ProjectMatrix(m.Created, r.Clock, t.clock)
		} else {
			spans = r.Tests[0].Project(m.Created, r.Clock, t.clock)
		}
		if len(spans) == 0 {
			return checkObservation{}, false
		}
		for i := range spans {
			spans[i].Evidence = "test_progress"
		}
		role, provider, reference = "worker", "wasi-evaluation", m.ID+"/"+x.Pack.Digest
		if x.Provider == PolicyChecker {
			provider = "cel-evaluation"
		}
	} else if role == "verifier" {
		local := x.Provider != "" && x.Provider == m.DeviceChecker()
		hosted := m.Mode == Connected && x.Provider == "wasi/approved-checker"
		if !local && !hosted || !x.Grant.Verify || !ValidID(x.Artifact) || r.Action.Kind != "verdict" || !r.Stream.Empty() {
			return checkObservation{}, false
		}
		// The host measures two independent complete suites. Never bridge the
		// pause between processes, count compilation, or credit a second check
		// of the same candidate. A genuine failing test can still be useful work.
		for _, suite := range r.Tests {
			part := suite.Project(m.Created, r.Clock, t.clock)
			if len(part) == 0 {
				return checkObservation{}, false
			}
			if len(spans) > 0 && part[0].StartNS < spans[len(spans)-1].EndNS {
				return checkObservation{}, false
			}
			for i := range part {
				part[i].Evidence = "test_progress"
			}
			spans = append(spans, part...)
		}
		role, provider, reference = "worker", "wasi-checks", x.Artifact
	} else {
		connected := m.Mode == Connected && (provider == "openai" || provider == "anthropic")
		device := m.Mode == Local && m.LocalModel == DeviceModel && x.Provider == "local/"+DeviceModel
		if !connected && !device || r.Output <= 0 || !ValidID(reference) || !r.Tests[0].Empty() || !r.Tests[1].Empty() {
			return checkObservation{}, false
		}
		spans = r.Stream.Project(m.Created, r.Clock, t.clock)
		if len(spans) == 0 {
			return checkObservation{}, false
		}
		switch role {
		case "analyst", "builder", "researcher", "reviewer":
			role = "worker"
		case "coordinator", "lead":
		default:
			return checkObservation{}, false
		}
	}
	a := capacity.Attempt{Worker: x.ID, Role: role, Generation: x.Epoch,
		GrantedNS: r.Clock.At().Sub(m.Created).Nanoseconds(), UntilNS: t.Now.Sub(m.Created).Nanoseconds(), Spans: spans}
	// A replay of one provider receipt, even on a different worker, cannot
	// contribute a second interval. Keep the financial record independent.
	receipt := fingerprint([]string{provider, reference})
	return checkObservation{Attempt: x.Attempt, Receipt: receipt, Data: a}, true
}

func (t *Tx) observe(m Mission, x Task, r Outcome) {
	row, ok := t.observation(m, x, r)
	if !ok {
		return
	}
	t.exec(`INSERT INTO ensemble.observations(tenant,space,mission,revision,task,attempt,epoch,receipt,data)
  VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT DO NOTHING`,
		t.Tenant, t.Space, m.ID, m.Revision, x.ID, x.Attempt, x.Epoch, row.Receipt, row.Data)
}

// Keep all evidence in the settlement transaction without waiting on the
// database once per job under the exclusive workspace lock. Keep input order
// for conflicting provider receipts. A conflict never duplicates activity.
func (t *Tx) storeObservations(m Mission, rows []checkObservation) {
	if len(rows) == 0 {
		return
	}
	t.exec(`INSERT INTO ensemble.observations(tenant,space,mission,revision,task,attempt,epoch,receipt,data)
 SELECT $1,$2,$3,$4,item->'data'->>'worker',item->>'attempt',(item->'data'->>'generation')::integer,
        item->>'receipt',item->'data'
 FROM jsonb_array_elements($5::jsonb) WITH ORDINALITY AS r(item,idx)
 ORDER BY idx ON CONFLICT DO NOTHING`, t.Tenant, t.Space, m.ID, m.Revision, rows)
}

type Activity struct {
	Phase        string           `json:"phase,omitempty"`
	Revision     int              `json:"revision"`
	Status       string           `json:"status"`
	Settled      int              `json:"settledAttempts"`
	Recorded     int              `json:"recordedAttempts"`
	TestAttempts int              `json:"testAttempts"`
	Summary      capacity.Summary `json:"summary"`
}
type Intervals struct {
	Revision int                   `json:"revision"`
	Window   capacity.Window       `json:"window"`
	Items    []capacity.Assignment `json:"items"`
	Next     string                `json:"next,omitempty"`
}

func (t *Tx) activityWindow(m Mission, planned bool) (capacity.Window, error) {
	if m.Withheld >= m.Revision || !t.sourcesClear(m) {
		return capacity.Window{}, ErrMissing
	}
	end := t.Now
	if m.Terminal() {
		end = m.Updated
	}
	duration := min(max(time.Nanosecond, end.Sub(m.Created)), 24*time.Hour)
	w := capacity.Window{
		Owner:  t.measurementOwner(m),
		Target: 25000, DurationNS: duration.Nanoseconds(), MaxGapNS: observed.MaxGap.Nanoseconds(), Assignments: t.counts(m).Total,
	}
	if m.Mode == Evaluation && !(m.EvaluationChoice != nil && m.Corpus == nil) {
		if m.Corpus == nil || m.State == "delivered" && m.Tally == nil {
			return capacity.Window{}, ErrConflict
		}
		w.Corpus = *m.Corpus
		// New policy plans commit to a half-second bound. Older plans
		// must continue to verify against their original one-second bound.
		if w.Corpus.Engine == workset.PolicyEngine && m.Measurement != nil && m.Measurement.MaxGapNS == observed.PolicyGap.Nanoseconds() {
			w.MaxGapNS = observed.PolicyGap.Nanoseconds()
		}
		if m.State == "delivered" && m.Tally != nil {
			w.Final = *m.Tally
		}
	}
	if planned {
		if err := t.usePlan(m, &w); err != nil {
			return capacity.Window{}, err
		}
	}
	return w, t.failure
}

// Include every assignment, even one with no observed output. Each row is
// bounded to one task's attempts. A revision or an owner cannot be supplied
// independently of the authorized mission.
func (t *Tx) eachAssignment(m Mission, w capacity.Window, after string, limit int, add func(capacity.Assignment) error) error {
	if m.Corpus != nil {
		return t.evaluations(m, w, after, limit, add)
	}
	defer t.preferRange()()
	// Bound both scans by the requested page. A row with NULL epoch is the
	// assignment itself, so no orphan observation can add a new worker.
	rows, err := t.db.Query(t.ctx, `WITH selected AS MATERIALIZED (
   SELECT id FROM ensemble.tasks WHERE tenant=$5 AND space=$6 AND mission=$1 AND task_revision=$2 AND id>$3 ORDER BY id LIMIT $4
  ), evidence AS (
    SELECT id,NULL::int AS epoch,NULL::jsonb AS data FROM selected
    UNION ALL
    SELECT task,epoch,data FROM ensemble.observations
    WHERE tenant=$5 AND space=$6 AND mission=$1 AND revision=$2
      AND task>$3 AND task<=(SELECT max(id) FROM selected)
  )
  SELECT id,coalesce(jsonb_agg(data ORDER BY epoch) FILTER (WHERE epoch IS NOT NULL),'[]'::jsonb)
  FROM evidence GROUP BY id HAVING bool_or(epoch IS NULL) ORDER BY id`, m.ID, m.Revision, after, limit, t.Tenant, t.Space)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		a := capacity.Assignment{Owner: w.Owner}
		if err := rows.Scan(&a.ID, &a.Attempts); err != nil {
			return err
		}
		if w.Plan.ID != "" {
			a.Shift(w.Plan)
		}
		if err := add(a); err != nil {
			return err
		}
	}
	return rows.Err()
}

// Each ledger uses (tenant,space,id) as its primary key. Intersect the
// two scoped sets once. With cold estimates a nested-loop plan for the
// join can reread every exposure for each individual receipt.
func (t *Tx) settledAttempts(m Mission) int {
	var n int
	t.read(`SELECT count(*) FROM (
   SELECT id FROM ensemble.expenses WHERE tenant=$1 AND space=$2 AND mission=$3 AND data->>'state'='settled'
   INTERSECT
   SELECT id FROM ensemble.exposures WHERE tenant=$1 AND space=$2 AND for_mission=$3 AND for_revision=$4
 ) AS verified`, &n, t.Tenant, t.Space, m.ID, m.Revision)
	return n
}

func (t *Tx) Activity(m Mission) (Activity, error) {
	return t.measureActivity(m, false, false)
}
func (t *Tx) PlannedActivity(m Mission) (Activity, error) {
	return t.measureActivity(m, true, false)
}

// ActivityTimeline reports aggregate timing only. The series can contain up to
// 86,400 entries, so ordinary summaries and answers never request it.
func (t *Tx) ActivityTimeline(m Mission, planned bool) (Activity, error) {
	return t.measureActivity(m, planned, true)
}
func (t *Tx) measureActivity(m Mission, planned, timeline bool) (Activity, error) {
	var result Activity
	w, err := t.activityWindow(m, planned)
	if err != nil {
		return result, err
	}
	ledger, err := capacity.New(w)
	if err != nil {
		return result, ErrInvalid
	}
	if planned {
		result.Phase = measurementPhase(m, t.Now)
	}
	result.Status = "observed_streams_only"
	result.Revision = m.Revision
	result.Settled = t.settledAttempts(m)
	if t.failure != nil {
		return result, t.failure
	}
	err = t.eachAssignment(m, w, "", w.Assignments+1, func(a capacity.Assignment) error {
		result.Recorded += len(a.Attempts)
		for _, attempt := range a.Attempts {
			if len(attempt.Spans) > 0 && attempt.Spans[0].Evidence == "test_progress" {
				result.TestAttempts++
				result.Status = "observed_streams_and_tests"
			}
		}
		return ledger.Add(a)
	})
	if err != nil {
		return result, err
	}
	if timeline {
		result.Summary, err = ledger.Timeline()
	} else {
		result.Summary, err = ledger.Summarize(false)
	}
	return result, err
}

func (t *Tx) Intervals(m Mission, after string) (Intervals, error) {
	return t.intervals(m, after, false)
}
func (t *Tx) PlannedIntervals(m Mission, after string) (Intervals, error) {
	return t.intervals(m, after, true)
}
func (t *Tx) intervals(m Mission, after string, planned bool) (Intervals, error) {
	var res Intervals
	if !t.Actor.Security() && m.Owner != t.Actor.ID {
		return res, ErrDenied
	}
	if !m.Terminal() {
		return res, ErrConflict
	}
	window, err := t.activityWindow(m, planned)
	if err != nil {
		return res, err
	}
	if after != "" {
		var mark Task
		if !t.get("tasks", after, &mark) || mark.Mission != m.ID || mark.Revision != m.Revision {
			return res, ErrMissing
		}
	}
	res.Window = window
	res.Revision = m.Revision
	const limit = 64
	err = t.eachAssignment(m, window, after, limit+1, func(a capacity.Assignment) error {
		if len(res.Items) == limit {
			res.Next = res.Items[limit-1].ID
			return nil
		}
		res.Items = append(res.Items, a)
		return nil
	})
	return res, err
}

// The grade is immutable. A validated completion may have no observation
// if checks finish faster than the clock uncertainty. Emit it either way.
func (t *Tx) evaluations(m Mission, w capacity.Window, after string, limit int, add func(capacity.Assignment) error) error {
	defer t.preferRange()()
	rows, err := t.db.Query(t.ctx, `WITH selected AS (
  SELECT id,data->'pack' AS pack,data->>'attempt' AS attempt,(data->>'epoch')::int AS epoch,worker_state
  FROM ensemble.tasks WHERE tenant=$5 AND space=$6 AND mission=$1 AND task_revision=$2 AND id>$3 ORDER BY id LIMIT $4
 )
 SELECT s.id,s.pack,coalesce(s.attempt,''),s.epoch,s.worker_state='accepted',
  (SELECT g.data FROM ensemble.corpus_grades g WHERE g.task=s.id AND g.tenant=$5 AND g.space=$6 AND g.mission=$1 AND g.attempt=s.attempt),
  (SELECT o.data FROM ensemble.observations o WHERE o.tenant=$5 AND o.space=$6 AND o.mission=$1 AND o.revision=$2 AND o.attempt=s.attempt AND o.task=s.id)
  FROM selected s ORDER BY s.id`, m.ID, m.Revision, after, limit, t.Tenant, t.Space)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		a := capacity.Assignment{Owner: w.Owner, Attempts: []capacity.Attempt{}}
		var entry *workset.Entry
		var attempt string
		var epoch int
		var accepted bool
		var grade *workset.Grade
		var span *capacity.Attempt
		if err := rows.Scan(&a.ID, &entry, &attempt, &epoch, &accepted, &grade, &span); err != nil {
			return err
		}
		if entry != nil {
			a.Job = &capacity.Evaluation{Entry: *entry}
		}
		if grade != nil {
			if !accepted || entry == nil || !grade.Matches(*entry, *m.Corpus) {
				return ErrConflict
			}
			a.Job.Attempt = attempt
			a.Job.Generation = epoch
			a.Job.Passed = &grade.Passed
		} else if entry != nil && accepted {
			return ErrConflict
		}
		if span != nil {
			a.Attempts = append(a.Attempts, *span)
		}
		if w.Plan.ID != "" {
			a.Shift(w.Plan)
		}
		if err := add(a); err != nil {
			return err
		}
	}
	return rows.Err()
}
