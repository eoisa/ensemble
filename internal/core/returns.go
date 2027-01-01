package core

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/eoisa/ensemble/internal/observed"
	"github.com/eoisa/ensemble/internal/workset"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// A dedicated checker pool can have over a thousand interleaved jobs.
// A heartbeat on existing free checks cannot create work or spend money.
// Preflight and result acceptance keep the ordinary MaxBatch ceiling.
// Acknowledgments use a separate path that cannot accept results.
const MaxClockBatch = 128

// MatrixClock identifies eligible input shape only. The transaction
// validates the stored work, actor, expense and complete delegation path.
func (j Job) MatrixClock() bool {
	return j.Mission.Mode == Evaluation && j.Matrix != nil && j.Task.Pack != nil && j.Reservation == 0 && j.Request == nil
}

// RenewBatch is a single preflight or heartbeat pass for independently
// authorized workers. If one lease has changed, none are renewed.
func (s *Store) RenewBatch(ctx context.Context, jobs []Job) error {
	return s.returns(ctx, jobs, nil, nil)
}

// CheckIn returns the database timestamp that authorized this dispatch.
// The caller keeps the original sample even across subsequent heartbeats.
func (s *Store) CheckIn(ctx context.Context, jobs []Job) (observed.Sample, error) {
	var sample observed.Sample
	err := s.returns(ctx, jobs, nil, &sample)
	if err != nil {
		return observed.Sample{}, err
	}
	return sample, nil
}

// CompleteReports accepts only straightforward findings. A stale, denied,
// failed or ambiguous return rolls back the whole group. Call Complete for
// each original pair in that case, including late receipts that must be paid.
func (s *Store) CompleteReports(ctx context.Context, jobs []Job, out []Outcome) error {
	if len(out) != len(jobs) {
		return ErrInvalid
	}
	if len(jobs) == 0 || jobs[0].Mission.Mode == Evaluation {
		return ErrInvalid
	}
	return s.returns(ctx, jobs, out, nil)
}

// CompleteGrades settles only audited single-pack evaluator results. Each
// child and proof is validated under the same lease as a single return.
func (s *Store) CompleteGrades(ctx context.Context, jobs []Job, out []Outcome) error {
	if len(jobs) == 0 || len(out) != len(jobs) || jobs[0].Mission.Mode != Evaluation {
		return ErrInvalid
	}
	return s.returns(ctx, jobs, out, nil)
}

func canReport(x Task, text string) bool {
	return x.Role != "tool" && x.Role != "lead" && x.Role != "verifier" && validText(text, 8000)
}

const leaseRows = `SELECT
   coalesce((SELECT data FROM ensemble.live_tasks WHERE tenant=$3 AND space=$4 AND id=b.task),'{}'::jsonb),
   coalesce((SELECT data FROM ensemble.exposures WHERE tenant=$3 AND space=$4 AND id=b.attempt),'{}'::jsonb),
   coalesce((SELECT data FROM ensemble.expenses WHERE tenant=$3 AND space=$4 AND id=b.attempt),'{}'::jsonb)
   FROM unnest($1::text[],$2::text[]) AS b(task,attempt)`

type leaseRow struct {
	task    Task
	input   Exposure
	expense Expense
}

// Admission and settlement both have complete parent keys. A small
// analyzed directory can prime a cached workspace scan for every exposure,
// just as the first observations can prime scans of task and bill history.
// Set this before the first receipt. It ends with the transaction.
func (t *Tx) settlementKeys() {
	t.exec("SELECT set_config('enable_seqscan','off',true),set_config('enable_bitmapscan','off',true)")
}

func (s *Store) returns(ctx context.Context, jobs []Job, out []Outcome, sample *observed.Sample) error {
	if !s.HandlesTasks() {
		return ErrDenied
	}
	if len(jobs) < 1 || len(jobs) > MaxClockBatch {
		return ErrInvalid
	}
	mode := txWorker
	if out == nil && !slices.ContainsFunc(jobs, func(j Job) bool { return !j.MatrixClock() }) {
		mode = txMatrixRenew
		if sample != nil {
			mode = txMatrixStart
		}
	}
	if len(jobs) > MaxBatch && (mode != txMatrixRenew || sample != nil) {
		return ErrInvalid
	}
	first := jobs[0]
	ids := make([]string, len(jobs))
	attempts := make([]string, len(jobs))
	index := make(map[string]int, len(jobs))
	for i, j := range jobs {
		if _, duplicate := index[j.Task.ID]; duplicate || j.Scope != first.Scope || j.Mission.ID != first.Mission.ID {
			return ErrInvalid
		}
		if j.PageCases != 0 && (out != nil || sample != nil) {
			return ErrInvalid
		}
		index[j.Task.ID] = i
		ids[i] = j.Task.ID
		attempts[i] = j.Task.Attempt
		if out != nil {
			r := out[i]
			if j.Mission.Mode == Evaluation {
				if j.Task.Pack == nil || !j.Mission.acceptsEvaluation(j.Task, r) {
					return ErrInvalid
				}
			} else if r.Tool != nil || r.Action.Tool != "" || r.Scores != nil || r.Grade != nil || r.Action.Kind != "report" || len(r.Action.Targets) > 0 || len(r.Action.Parts) > 0 || len(r.Action.After) > 0 || r.Failure != "" || r.Uncertain || r.Throttle != nil || !canReport(j.Task, r.Action.Text) {
				return ErrInvalid
			}
		}
	}
	// Hash the untrusted return maps independently before entering the write
	// queue. The batch bound also limits temporary memory and parallelism.
	digests := make([]string, len(jobs))
	var wg sync.WaitGroup
	for i, j := range jobs {
		if len(jobs) == 1 {
			digests[i] = j.digest()
		} else {
			wg.Go(func() { digests[i] = j.digest() })
		}
	}
	wg.Wait()
	var deferred bool
	err := s.run(ctx, Principal{Scope: first.Scope}, mode, func(t *Tx) error {
		t.settlementKeys()
		m, err := t.Mission(first.Mission.ID)
		active := err == nil && t.activeMission(m)
		if out == nil && len(jobs) > 1 && (!active || !slices.ContainsFunc(jobs, func(j Job) bool {
			return j.Mission.Generation == m.Generation && j.Mission.Revision == m.Revision
		})) {
			return ErrGroupStale
		}
		if !active {
			return ErrStale
		}
		// Use primary-key probes for each pair. A three-way join over JSONB or
		// a generic mission-wide ANY plan can scan tens of thousands of unrelated
		// rows on a freshly loaded tenant. No lookup confers authority on a job.
		rows, err := t.db.Query(t.ctx, leaseRows, ids, attempts, t.Tenant, t.Space)
		if err != nil {
			return err
		}
		defer rows.Close()
		selected := make([]leaseRow, len(jobs))
		for rows.Next() {
			var row leaseRow
			if err := rows.Scan(&row.task, &row.input, &row.expense); err != nil {
				return err
			}
			i, ok := index[row.task.ID]
			if !ok || selected[i].task.ID != "" {
				return ErrStale
			}
			selected[i] = row
		}
		if err = rows.Err(); err != nil {
			return err
		}
		chain := map[string]Task{}
		// The same ancestry check applies to returning matrix grades.
		// Load one bounded set of parents instead of one query per parent.
		matrixGrades := out != nil && m.Mode == Evaluation && m.Corpus != nil && m.Corpus.Matrix != ""
		if (mode.sharedClock() || matrixGrades) && len(selected) > 1 {
			if err := t.matrixParents(selected, chain); err != nil {
				return err
			}
		}
		for i, j := range jobs {
			row := selected[i]
			x, h := row.task, row.expense
			if !j.matches(m, x) || !t.current(m, x) || !t.issued(row.input, j, digests[i]) ||
				!t.inChain(m, x, chain) || !t.allows(row.input, j) ||
				h.ID != x.Attempt || h.Attempt != x.Attempt || h.Task != x.ID || h.Mission != m.ID || h.State != "held" ||
				h.Provider != x.Provider || h.Reserved != j.Reservation {
				return ErrStale
			}
		}
		if out == nil {
			if mode.sharedClock() && (m.Mode != Evaluation || m.Corpus == nil || m.Corpus.Matrix == "") {
				return ErrStale
			}
			if sample != nil {
				deferred, err = t.startModels(m, selected)
				if err != nil || deferred {
					return err
				}
				if err := t.sealRequests(jobs, selected); err != nil {
					return err
				}
				*sample = t.clock
			}
			tasks := make([]Task, len(jobs))
			for i, row := range selected {
				tasks[i] = row.task
			}
			if sample == nil {
				return t.renewProgress(m, tasks, jobs)
			}
			return t.extendLeases(tasks)
		}
		return t.reports(m, selected, out)
	})
	if err == nil && deferred {
		return ErrLimit
	}
	return err
}

func (t *Tx) reports(m Mission, selected []leaseRow, out []Outcome) error {
	tasks := make([]Task, len(out))
	charges := make([]Expense, len(out))
	artifacts := make([]Artifact, 0, len(out))
	type record struct {
		Task    string         `json:"task"`
		Attempt string         `json:"attempt"`
		Grade   *workset.Grade `json:"grade"`
	}
	var grades []record
	var timings []checkObservation
	events := make([]Event, 0, 2*len(out))
	parents := make([]string, 0, len(out))
	for i, row := range selected {
		x, e, r := row.task, row.expense, out[i]
		if x.Turn >= MaxTurn || x.Parent == "" {
			return ErrInvalid
		}
		if m.Mode == Evaluation {
			if x.Pack == nil || !m.acceptsEvaluation(x, r) {
				return ErrInvalid
			}
		} else if !canReport(x, r.Action.Text) {
			return ErrInvalid
		}
		e.Input, e.Output = r.Input, r.Output
		if err := t.charge(&m, &e, r.Reference, r.Charge); err != nil {
			return err
		}
		x.Until = time.Time{}
		x.ReadyAt = t.Now
		x.Turn++
		if m.Mode == Evaluation {
			t.clearProgress(&m, &x)
			sum := r.Grade.Tally()
			x.Tally = &sum
			m.addGrade(sum)
			grades = append(grades, record{x.ID, x.Attempt, r.Grade})
			events = append(events, x.accept(gradeSummary(sum)))
		} else {
			a, event := t.stamp(m, x, Artifact{Kind: "finding", Title: x.Name, Body: r.Action.Text})
			if len(x.Enables) > 0 {
				x.Record = a.ID
			}
			events = append(events, event, x.accept(r.Action.Text))
			artifacts = append(artifacts, a)
		}
		charges[i], tasks[i] = e, x
		parents = append(parents, x.Parent)
		if row, ok := t.observation(m, x, r); ok {
			timings = append(timings, row)
		}
	}
	t.storeObservations(m, timings)
	t.exec(`INSERT INTO ensemble.expenses(tenant,space,id,mission,data)
   SELECT $1,$2,value->>'id',$3,value FROM jsonb_array_elements($4::jsonb)
   ON CONFLICT(tenant,space,id) DO UPDATE SET data=excluded.data`, t.Tenant, t.Space, m.ID, charges)
	if m.Mode == Evaluation {
		t.exec(`INSERT INTO ensemble.corpus_grades(tenant,space,mission,source,ordinal,task,attempt,data)
    SELECT $1,$2,$3,$4,(grade->>'number')::int,task,attempt,grade
    FROM jsonb_to_recordset($5::jsonb) AS j(task text,attempt text,grade jsonb)`, t.Tenant, t.Space, m.ID, m.Snapshot, grades)
	} else {
		t.exec(`INSERT INTO ensemble.artifacts(tenant,space,id,mission,data)
   SELECT $1,$2,value->>'id',$3,value FROM jsonb_array_elements($4::jsonb)`, t.Tenant, t.Space, m.ID, artifacts)
	}
	t.putTasks(m.ID, tasks)
	// Test all siblings after the batch is visible. A parent with even one
	// outstanding assignment or a different revision cannot be made ready.
	t.exec(`UPDATE ensemble.tasks p SET data=p.data || jsonb_build_object('state','ready','readyAt',$3::text)
   WHERE p.tenant=$5 AND p.space=$6 AND p.mission=$1 AND p.id=ANY($2) AND p.worker_state='waiting' AND p.task_revision=$4
    AND NOT ensemble.pending_child($5,$6,p.mission,p.id)`, m.ID, parents, t.Now.Format(time.RFC3339Nano), m.Revision, t.Tenant, t.Space)
	t.batchEvents(m.ID, events)
	t.unlock(m, tasks)
	t.putMission(&m)
	return t.failure
}

// Update just the clock and measured progress. All inputs were validated
// in the same locked transaction. Require one live row per job before a
// dispatch can begin or a heartbeat can report success.
func (t *Tx) extendLeases(tasks []Task) error {
	return t.advanceLeases(tasks, nil)
}

func (t *Tx) advanceLeases(tasks []Task, progress map[string]int) error {
	if t.failure != nil {
		return t.failure
	}
	// A multi-row UPDATE with unnest can scan every clock for each
	// group on a new workspace. Pipeline bounded primary-key updates
	// in one database round trip under the existing transaction.
	// Concurrent refreshes must lock the same jobs in the same order.
	// Compare the previous checkpoint and never shorten a lease. A
	// concurrent update of even one member invalidates the whole batch.
	slices.SortFunc(tasks, func(a, b Task) int { return strings.Compare(a.ID, b.ID) })
	batch := &pgx.Batch{}
	for _, x := range tasks {
		next := max(x.Partial, progress[x.ID])
		batch.Queue(`UPDATE ensemble.live_leases SET lease_end=$1,partial=$2
   WHERE tenant=$3 AND space=$4 AND id=$5 AND attempt=$6 AND epoch=$7
    AND lease_end>$8 AND lease_end<=$1 AND partial=$9`, t.Now.Add(Lease), next, t.Tenant, t.Space, x.ID, x.Attempt, x.Epoch, t.Now, x.Partial).Exec(func(tag pgconn.CommandTag) error {
			if tag.RowsAffected() != 1 {
				return ErrStale
			}
			return nil
		})
	}
	return t.db.SendBatch(t.ctx, batch).Close()
}

// A wide batch can contain a child from every one of many coordinators.
// Fetch each distinct parent and level by its full tenant key in one
// round trip. A cycle cannot walk past the delegation limit. This cache
// belongs only to the current transaction. inChain still checks every
// delegation, dependency, role and permission for each individual child.
func (t *Tx) matrixParents(selected []leaseRow, chain map[string]Task) error {
	ids := make([]string, 0, len(selected))
	for _, row := range selected {
		if row.task.Parent != "" {
			ids = append(ids, row.task.Parent)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := t.db.Query(t.ctx, `WITH RECURSIVE wanted(id,level) AS (
  SELECT DISTINCT unnest($3::text[]),1
  UNION
  SELECT p.parent_id,w.level+1 FROM wanted w CROSS JOIN LATERAL (
     SELECT parent_id FROM ensemble.tasks WHERE tenant=$1 AND space=$2 AND id=w.id OFFSET 0
  ) p WHERE w.level<$4 AND p.parent_id IS NOT NULL AND p.parent_id<>''
 )
 SELECT w.id, coalesce((SELECT data FROM ensemble.live_tasks
   WHERE tenant=$1 AND space=$2 AND id=w.id),'{}'::jsonb) FROM wanted w`, t.Tenant, t.Space, ids, MaxDepth)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var parent Task
		var id string
		if err := rows.Scan(&id, &parent); err != nil {
			return err
		}
		if id != parent.ID || parent.State != "waiting" {
			return ErrStale
		}
		chain[id] = parent
	}
	return rows.Err()
}
