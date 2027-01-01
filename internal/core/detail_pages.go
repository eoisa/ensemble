package core

import (
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// Share the projections and order of each first page with cursor reads.
const taskPageQuery = `SELECT data-'history'-'reads' FROM ensemble.live_tasks WHERE tenant=$1 AND space=$2 AND mission=$3 AND task_revision=$4`

var taskPageOrder = " ORDER BY assigned_at,id LIMIT " + strconv.Itoa(PageSize+1)

const artifactPageQuery = `SELECT data-'edits' FROM ensemble.artifacts WHERE tenant=$1 AND space=$2 AND mission=$3 AND evidence_revision=$4`

var artifactPageOrder = " ORDER BY logged_at DESC,id DESC LIMIT " + strconv.Itoa(EvidencePageSize+1)

const messagePageQuery = `SELECT data FROM ensemble.messages WHERE tenant=$1 AND space=$2 AND mission=$3 AND message_revision>$4`

var messagePageOrder = " ORDER BY logged_at DESC,is_answer DESC,id DESC LIMIT " + strconv.Itoa(PageSize+1)

const expensePageQuery = `SELECT data-'account' FROM ensemble.expenses WHERE tenant=$1 AND space=$2 AND mission=$3`

var expensePageOrder = " ORDER BY unresolved DESC,reserved_at DESC,id DESC LIMIT " + strconv.Itoa(PageSize+1)

const countsQuery = `SELECT jsonb_build_object('total',total,'leased',leased,'ready',ready,'accepted',accepted)
       FROM ensemble.task_counts WHERE mission=$1 AND revision=$2`

// Public sequence numbers prevent gaps from exposing private activity.
// Retain the withheld event but remove its detail and subject.
const activityQuery = `SELECT jsonb_set(
      CASE WHEN seq<=$2 THEN (data-'subject') || '{"detail":"Withheld"}'::jsonb ELSE data END,
      '{seq}',to_jsonb(public_seq)) FROM ensemble.events WHERE tenant=$3 AND space=$4 AND mission=$1 AND public_seq IS NOT NULL
      ORDER BY seq DESC LIMIT 200`
const decisionsQuery = `SELECT data FROM ensemble.decisions WHERE mission=$1 ORDER BY
  (data->>'state'='pending' AND (data->>'expires')::timestamptz>$2) DESC,(data->>'expires')::timestamptz DESC,id LIMIT 100`
const effectsQuery = "SELECT data FROM ensemble.effects WHERE mission=$1 ORDER BY (data->>'target')"

// Queue independent reads in the existing authorized transaction. Rows
// are consumed in order and any query, scan or close error invalidates
// the whole view. Return empty arrays even when PostgreSQL sends no rows.
func queueDetail[T any](b *pgx.Batch, dest *[]T, query string, args ...any) {
	b.Queue(query, args...).Query(func(rows pgx.Rows) error {
		defer rows.Close()
		*dest = []T{}
		for rows.Next() {
			var v T
			if err := rows.Scan(&v); err != nil {
				return err
			}
			*dest = append(*dest, v)
		}
		return rows.Err()
	})
}

// Only called after resolving the mission. Keep the existing per-request
// authority and snapshot. Never cache the returned detail between callers.
func (t *Tx) firstMissionPages(m Mission) (Detail, error) {
	defer t.preferRange()()
	if t.failure != nil {
		return Detail{}, t.failure
	}
	b := new(pgx.Batch)
	d := Detail{Mission: m, WorkingAssumption: t.currentAssumption(m), Tasks: []Task{}, Artifacts: []Artifact{}, Next: map[string]string{}}
	if m.Withheld < m.Revision {
		queueDetail(b, &d.Tasks, taskPageQuery+taskPageOrder, t.Tenant, t.Space, m.ID, m.Revision)
		queueDetail(b, &d.Artifacts, artifactPageQuery+artifactPageOrder, t.Tenant, t.Space, m.ID, m.Revision)
		b.Queue(countsQuery, m.ID, m.Revision).Query(func(rows pgx.Rows) error {
			defer rows.Close()
			if rows.Next() {
				return rows.Scan(&d.Counts)
			}
			return rows.Err()
		})
	}
	queueDetail(b, &d.Messages, messagePageQuery+messagePageOrder, t.Tenant, t.Space, m.ID, m.Withheld)
	queueDetail(b, &d.Expenses, expensePageQuery+expensePageOrder, t.Tenant, t.Space, m.ID)
	queueDetail(b, &d.Events, activityQuery, m.ID, m.WithheldSeq, t.Tenant, t.Space)
	queueDetail(b, &d.Effects, effectsQuery, m.ID)
	queueDetail(b, &d.Decisions, decisionsQuery, m.ID, t.Now)
	if err := t.db.SendBatch(t.ctx, b).Close(); err != nil {
		t.fail(err)
		return Detail{}, err
	}
	finishDetail(&d.Tasks, d.Next, "tasks", PageSize, func(v Task) string { return v.ID })
	finishDetail(&d.Artifacts, d.Next, "artifacts", EvidencePageSize, func(v Artifact) string { return v.ID })
	finishDetail(&d.Messages, d.Next, "messages", PageSize, func(v Message) string { return v.ID })
	finishDetail(&d.Expenses, d.Next, "expenses", PageSize, func(v Expense) string { return v.ID })
	if canCompareChecks(m) {
		d.CheckComparison = t.pageComparison(m, d.Artifacts, d.Next["artifacts"] != "")
		if t.failure != nil {
			return Detail{}, t.failure
		}
	}
	d.PlanOutcome = t.planOutcome(m, d.WorkingAssumption)
	slices.Reverse(d.Messages)
	slices.Reverse(d.Artifacts)
	slices.Reverse(d.Events)
	return d, nil
}

func finishDetail[T any](rows *[]T, next map[string]string, key string, limit int, id func(T) string) {
	p := page(*rows, limit, 0, id)
	*rows = p.Items
	next[key] = p.Next
}
