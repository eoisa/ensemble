package core

import (
	"fmt"
	"time"
)

// Bound the work under the workspace write lock. A later page needs
// a new preview and a separate human decision.
const ExpenseReviewLimit = 1024

type ChargeEntry struct {
	Attempt  string    `json:"attempt"`
	Provider string    `json:"provider"`
	Account  string    `json:"account,omitempty"`
	Revision int       `json:"revision"`
	At       time.Time `json:"at"`
	Reserved int64     `json:"reserved"`
}

type ExpenseReview struct {
	Mission    string        `json:"mission"`
	Revision   int           `json:"revision"`
	Generation int           `json:"generation"`
	Count      int           `json:"count"`
	Maximum    int64         `json:"maximum"`
	More       bool          `json:"more"`
	Digest     string        `json:"digest"`
	Entries    []ChargeEntry `json:"entries"`
}

type ExpenseAcceptance struct {
	Digest        string `json:"digest"`
	Revision      int    `json:"revision"`
	Generation    int    `json:"generation"`
	Count         int    `json:"count"`
	Maximum       int64  `json:"maximum"`
	AcceptMaximum bool   `json:"acceptMaximum"`
	Reason        string `json:"reason"`
}

// ExpenseReview is a read. Its digest identifies the displayed set and
// current ledger, never a grant. A stale browser cannot approve new calls.
func (t *Tx) ExpenseReview(id string) (ExpenseReview, error) {
	r, _, err := t.reviewExpenses(id)
	return r, err
}

func (t *Tx) reviewExpenses(id string) (ExpenseReview, Mission, error) {
	var r ExpenseReview
	if !t.Actor.Admin() {
		return r, Mission{}, ErrDenied
	}
	m, err := t.Mission(id)
	if err != nil {
		return r, m, err
	}
	type row struct {
		Key      string  `json:"key"`
		Revision int     `json:"revision"`
		Value    Expense `json:"value"`
	}
	// Resolve through the unique scoped attempt first. With a fresh table
	// a mission predicate can otherwise turn each lookup into a full
	// mission scan. Check the mission and assignment in the value instead.
	rows := list[row](t, `SELECT jsonb_build_object('key',e.id,'value',e.data,'revision',
  (SELECT CASE WHEN x.for_mission=$3 AND x.data->>'id'=e.id AND x.data->>'attempt'=e.id
     AND x.data->>'task'=e.data->>'task' AND x.data->>'provider'=e.data->>'provider'
     THEN x.for_revision END FROM ensemble.exposures x
    WHERE x.tenant=$1 AND x.space=$2 AND x.id=e.id))
 FROM ensemble.expenses e WHERE tenant=$1 AND space=$2 AND mission=$3 AND unresolved
 ORDER BY reserved_at DESC,id DESC LIMIT $4`, t.Tenant, t.Space, m.ID, ExpenseReviewLimit+1)
	if t.failure != nil {
		return r, m, t.failure
	}
	r.Mission, r.Generation, r.Revision = m.ID, m.Generation, m.Revision
	r.More = len(rows) > ExpenseReviewLimit
	if r.More {
		rows = rows[:ExpenseReviewLimit]
	}
	r.Count = len(rows)
	r.Entries = make([]ChargeEntry, 0, len(rows))
	for _, line := range rows {
		e := line.Value
		if e.ID == "" || e.Attempt != line.Key || e.Attempt != e.ID || e.Mission != m.ID || e.State != "unknown" || e.Charged != 0 ||
			e.Reserved < 0 || e.Reserved > m.Held-r.Maximum || line.Revision <= 0 || line.Revision > m.Revision || e.Provider == "" || e.Task == "" || e.At.IsZero() {
			return ExpenseReview{}, m, ErrConflict
		}
		r.Maximum += e.Reserved
		r.Entries = append(r.Entries, ChargeEntry{Attempt: e.Attempt, Provider: e.Provider, Account: e.Account, At: e.At, Reserved: e.Reserved, Revision: line.Revision})
	}
	r.Digest = fingerprint([]any{"expense-review-v1", t.Tenant, t.Space, t.Actor.ID, m.State, m.Spent, m.Held, r, rows})
	return r, m, nil
}

// ReconcileExpenses consumes existing reservations at their maximum.
// Never estimates a provider bill, releases a discount, initiates a
// payment, changes a pause or authorizes another call.
func (t *Tx) ReconcileExpenses(id string, in ExpenseAcceptance) (Receipt, error) {
	if !t.Actor.Admin() {
		return Receipt{}, ErrDenied
	}
	if !in.AcceptMaximum || !validText(in.Reason, 240) || len(in.Digest) != 64 || in.Count < 2 || in.Count > ExpenseReviewLimit || in.Maximum < 0 {
		return Receipt{}, ErrInvalid
	}
	r, m, err := t.reviewExpenses(id)
	if err != nil {
		return Receipt{}, err
	}
	if in.Digest != r.Digest || in.Revision != r.Revision || in.Generation != r.Generation || in.Count != r.Count ||
		in.Maximum != r.Maximum || t.Workspace.Held < r.Maximum {
		return Receipt{}, ErrConflict
	}
	keys := make([]string, 0, r.Count)
	for _, line := range r.Entries {
		keys = append(keys, line.Attempt)
	}
	var changed int
	// Every selected row, the stop ledger, the two budgets and the audit
	// record change together. Never change worker return timestamps.
	if !t.read(`WITH settled AS (
  UPDATE ensemble.expenses e SET data=e.data || jsonb_build_object(
   'state','settled','charged',e.data->'reserved','reference',$5::text)
  WHERE e.tenant=$1 AND e.space=$2 AND e.mission=$3 AND e.id=ANY($4::text[]) AND e.unresolved
  RETURNING e.id
 ) SELECT count(*) FROM settled`, &changed, t.Tenant, t.Space, id, keys, "Maximum "+r.Digest) {
		return Receipt{}, t.failure
	}
	if changed != r.Count {
		return Receipt{}, ErrConflict
	}
	t.resolveMaximums(id, keys)
	if t.failure != nil {
		return Receipt{}, t.failure
	}
	t.Workspace.Held -= r.Maximum
	t.Workspace.Spent += r.Maximum
	m.Held -= r.Maximum
	m.Spent += r.Maximum
	if m.LimitReset {
		m.Budget = max(m.BaseBudget, m.Spent+m.Held)
	}
	t.putMission(&m)
	t.record(Event{Kind: "expense.group_reconciled", Mission: m.ID, Subject: r.Digest,
		Detail: fmt.Sprintf("%d unresolved calls recorded at their reserved maximum of %d microdollars", r.Count, r.Maximum)})
	t.record(Event{Kind: "expense.review_note", Mission: m.ID, Subject: r.Digest, Private: true, Detail: in.Reason})
	return Receipt{ID: r.Digest, State: "settled"}, t.failure
}

// The assignment pages are immutable and may refer to a previous
// generation. A timeout outside a recall needs no new stop record.
func (t *Tx) resolveMaximums(id string, keys []string) {
	t.exec(`INSERT INTO ensemble.recalled_work AS r(tenant,space,mission,generation,attempt,resolved_at,resolution)
 SELECT $1,$2,$3,source.generation,k.id,statement_timestamp(),'maximum'
 FROM unnest($4::text[]) k(id) CROSS JOIN LATERAL (
   SELECT generation FROM ensemble.recalls c
   WHERE tenant=$1 AND space=$2 AND mission=$3 AND assigned>0
   AND (SELECT k.id=ANY(attempts) FROM ensemble.recall_pages WHERE tenant=$1 AND space=$2 AND mission=$3
      AND generation=c.generation AND last_attempt>=k.id ORDER BY last_attempt LIMIT 1)
   ORDER BY generation DESC LIMIT 1
 ) source ORDER BY source.generation,k.id
 ON CONFLICT (tenant,space,mission,generation,attempt)
 DO UPDATE SET resolved_at=excluded.resolved_at,resolution=excluded.resolution WHERE r.resolved_at IS NULL`, t.Tenant, t.Space, id, keys)
}
