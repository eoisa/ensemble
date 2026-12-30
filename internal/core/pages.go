package core

import (
	"slices"
	"strconv"
)

const PageSize = 64
const EvidencePageSize = 16

type Counts struct {
	Total    int `json:"total"`
	Leased   int `json:"leased"`
	Ready    int `json:"ready"`
	Accepted int `json:"accepted"`
}
type Page[T any] struct {
	Items    []T    `json:"items"`
	Next     string `json:"next,omitempty"`
	Revision int    `json:"revision"`
}

func page[T any](items []T, limit, revision int, id func(T) string) Page[T] {
	p := Page[T]{Items: items, Revision: revision}
	if len(items) > limit {
		p.Next = id(items[limit-1])
		p.Items = items[:limit]
	}
	return p
}
func (t *Tx) counts(m Mission) Counts {
	var totals Counts
	if m.Withheld < m.Revision {
		t.read(`SELECT jsonb_build_object('total',total,'leased',leased,'ready',ready,'accepted',accepted)
       FROM isa.task_counts WHERE mission=$1 AND revision=$2`, &totals, m.ID, m.Revision)
	}
	return totals
}

// A marker is an object ID, never a trusted query or a grant. Resolve it in
// the same authorized snapshot and recheck mission and revision at every read.
func (t *Tx) Tasks(m Mission, after, state string) (Page[Task], error) {
	if !slices.Contains([]string{"", "ready", "running", "waiting", "pending", "accepted", "cancelled"}, state) {
		return Page[Task]{}, ErrInvalid
	}
	if m.Withheld >= m.Revision {
		if after != "" {
			return Page[Task]{}, ErrMissing
		}
		return Page[Task]{Items: []Task{}, Revision: m.Revision}, nil
	}
	defer t.preferRange()()
	q := `SELECT data-'history'-'reads' FROM isa.live_tasks WHERE tenant=$1 AND space=$2 AND mission=$3 AND task_revision=$4`
	args := []any{t.Tenant, t.Space, m.ID, m.Revision}
	if after != "" {
		var marker Task
		if !t.get("tasks", after, &marker) || marker.Mission != m.ID || marker.Revision != m.Revision {
			return Page[Task]{}, ErrMissing
		}
		q += " AND (assigned_at,id)>($5,$6)"
		args = append(args, marker.Created, marker.ID)
	}
	if state != "" {
		args = append(args, state)
		q += " AND worker_state=$" + strconv.Itoa(len(args))
	}
	rows := list[Task](t, q+" ORDER BY assigned_at,id LIMIT "+strconv.Itoa(PageSize+1), args...)
	return page(rows, PageSize, m.Revision, func(v Task) string { return v.ID }), t.failure
}
func (t *Tx) ArtifactFor(m Mission, id string) (Artifact, error) {
	var a Artifact
	if !t.get("artifacts", id, &a) || a.Mission != m.ID || a.Revision <= m.Withheld {
		return Artifact{}, ErrMissing
	}
	a.Edits = nil
	return a, nil
}
func (t *Tx) Evidence(m Mission, after string) (Page[Artifact], error) {
	if m.Withheld >= m.Revision {
		if after != "" {
			return Page[Artifact]{}, ErrMissing
		}
		return Page[Artifact]{Items: []Artifact{}, Revision: m.Revision}, nil
	}
	q := `SELECT data-'edits' FROM isa.artifacts WHERE tenant=$1 AND space=$2 AND mission=$3 AND evidence_revision=$4`
	args := []any{t.Tenant, t.Space, m.ID, m.Revision}
	if after != "" {
		a, err := t.ArtifactFor(m, after)
		if err != nil || a.Revision != m.Revision {
			return Page[Artifact]{}, ErrMissing
		}
		q += " AND (logged_at,id)<($5,$6)"
		args = append(args, a.Created, a.ID)
	}
	rows := list[Artifact](t, q+" ORDER BY logged_at DESC,id DESC LIMIT "+strconv.Itoa(EvidencePageSize+1), args...)
	return page(rows, EvidencePageSize, m.Revision, func(v Artifact) string { return v.ID }), t.failure
}

// A point lookup inside a task page can itself scan every live clock.
// Set planner preferences for the marker and all nested reads, then
// restore exactly what the caller had, including when a page is empty.
// The final merge of a few short ordered lists still needs a sort. Its
// artificial plan cost must not trigger JIT compilation on small pages.
func (t *Tx) preferRange() func() {
	var prior []string
	if !t.read(`WITH saved AS MATERIALIZED (
  SELECT ARRAY[current_setting('enable_seqscan'),current_setting('enable_bitmapscan'),current_setting('enable_sort'),current_setting('jit')] AS old
 )
 SELECT old FROM saved
 WHERE set_config('enable_seqscan','off',true)='off'
   AND set_config('enable_bitmapscan','off',true)='off'
   AND set_config('enable_sort','off',true)='off'
   AND set_config('jit','off',true)='off'`, &prior) || len(prior) != 4 {
		t.fail(ErrConflict)
		return func() {}
	}
	return func() {
		t.exec(`SELECT set_config('enable_seqscan',$1,true),set_config('enable_bitmapscan',$2,true),set_config('enable_sort',$3,true),set_config('jit',$4,true)`, prior[0], prior[1], prior[2], prior[3])
	}
}

func orderedPage[T any](t *Tx, query string, args ...any) []T {
	defer t.preferRange()()
	return list[T](t, query, args...)
}

func (t *Tx) Expenses(m Mission, after string) (Page[Expense], error) {
	defer t.preferRange()()
	q := `SELECT data-'account' FROM isa.expenses WHERE tenant=$1 AND space=$2 AND mission=$3`
	args := []any{t.Tenant, t.Space, m.ID}
	if after != "" {
		var e Expense
		if !t.get("expenses", after, &e) || e.Mission != m.ID {
			return Page[Expense]{}, ErrMissing
		}
		q += " AND (unresolved,reserved_at,id)<($4,$5,$6)"
		args = append(args, e.State == "unknown", e.At, e.ID)
	}
	rows := list[Expense](t, q+" ORDER BY unresolved DESC,reserved_at DESC,id DESC LIMIT "+strconv.Itoa(PageSize+1), args...)
	return page(rows, PageSize, m.Revision, func(v Expense) string { return v.ID }), t.failure
}
func (t *Tx) Conversation(m Mission, after string) (Page[Message], error) {
	// Apply the page policy to its marker as well as the ordered read.
	defer t.preferRange()()
	q := `SELECT data FROM isa.messages WHERE tenant=$1 AND space=$2 AND mission=$3 AND message_revision>$4`
	args := []any{t.Tenant, t.Space, m.ID, m.Withheld}
	if after != "" {
		var msg Message
		if !t.get("messages", after, &msg) || msg.Mission != m.ID || msg.Revision <= m.Withheld {
			return Page[Message]{}, ErrMissing
		}
		q += " AND (logged_at,is_answer,id)<($5,$6,$7)"
		args = append(args, msg.At, msg.Kind == "answer", msg.ID)
	}
	rows := list[Message](t, q+" ORDER BY logged_at DESC,is_answer DESC,id DESC LIMIT "+strconv.Itoa(PageSize+1), args...)
	return page(rows, PageSize, m.Revision, func(v Message) string { return v.ID }), t.failure
}

// The activity tab is a bounded view of public mission events. Its public
// sequence is assigned on insert, so hidden threads cannot create visible
// holes. A separate privileged audit endpoint retains private entries.
func (t *Tx) activity(m Mission) []Event {
	out := list[Event](t, `SELECT jsonb_set(
      CASE WHEN seq<=$2 THEN (data-'subject') || '{"detail":"Withheld"}'::jsonb ELSE data END,
      '{seq}',to_jsonb(public_seq)) FROM isa.events WHERE tenant=$3 AND space=$4 AND mission=$1 AND public_seq IS NOT NULL
      ORDER BY seq DESC LIMIT 200`, m.ID, m.WithheldSeq, t.Tenant, t.Space)
	slices.Reverse(out)
	return out
}

func (t *Tx) Detail(id string) (Detail, error) {
	m, err := t.Mission(id)
	if err != nil {
		return Detail{}, err
	}
	tasks, err := t.Tasks(m, "", "")
	if err != nil {
		return Detail{}, err
	}
	evidence, err := t.Evidence(m, "")
	if err != nil {
		return Detail{}, err
	}
	messages, err := t.Conversation(m, "")
	if err != nil {
		return Detail{}, err
	}
	expenses, err := t.Expenses(m, "")
	if err != nil {
		return Detail{}, err
	}
	d := Detail{Mission: m, Counts: t.counts(m), Tasks: tasks.Items, Messages: messages.Items, Artifacts: evidence.Items, Events: t.activity(m), Effects: t.effects(id), Expenses: expenses.Items,
		Next: map[string]string{"tasks": tasks.Next, "artifacts": evidence.Next, "messages": messages.Next, "expenses": expenses.Next}}
	slices.Reverse(d.Messages)
	slices.Reverse(d.Artifacts)
	d.Decisions = list[Decision](t, `SELECT data FROM isa.decisions WHERE mission=$1 ORDER BY
  (data->>'state'='pending' AND (data->>'expires')::timestamptz>$2) DESC,(data->>'expires')::timestamptz DESC,id LIMIT 100`, id, t.Now)
	d.Mission.WithheldSeq = 0
	if m.Withheld >= m.Revision {
		d.Mission.CrossCheck = nil
		d.Mission.RepeatPost = ""
	} else if c := m.CrossCheck; c != nil && c.State == "proposed" {
		d.Mission.CrossCheck = t.checkStatus(c)
	}
	// Resolve only selected public thread labels for human navigation.
	// The title is never part of a worker's source selection or prompt.
	if len(m.Follow) > 0 {
		t.read(`SELECT coalesce(jsonb_object_agg(id,data->>'title'),'{}'::jsonb) FROM isa.threads
            WHERE tenant=$1 AND space=$2 AND id=ANY($3) AND data->>'private'='false'`, &d.TopicNames, t.Tenant, t.Space, m.Follow)
	}
	for i := range d.Effects {
		d.Effects[i].DispatchDigest = ""
	}
	inspectForecast := t.Actor.Security() || t.canControl(m)
	for i := range d.Decisions {
		if !inspectForecast {
			d.Decisions[i].Forecast = nil
		}
		if d.Decisions[i].Revision <= m.Withheld {
			d.Decisions[i].Rationale = "Withheld"
			d.Decisions[i].Forecast = nil
		}
	}
	return d, t.failure
}

// LatestEvents projects only the tail, even when years of public events
// precede it. Number a reviewer's tail backwards from the same authorized
// ordinal used by Events. The underlying private sequence never leaves SQL.
func (t *Tx) LatestEvents(limit int) []Event {
	if !t.Actor.Security() {
		return []Event{}
	}
	return list[Event](t, `WITH tail AS MATERIALIZED (
  SELECT seq,mission,data FROM isa.events
  WHERE $1 OR public_seq IS NOT NULL OR data->>'actor'=$2 ORDER BY seq DESC LIMIT $3
 ), head AS (
  SELECT CASE WHEN $1 THEN cursor ELSE public_cursor+(
    SELECT count(*) FROM isa.events WHERE public_seq IS NULL AND data->>'actor'=$2
  ) END AS total FROM isa.workspaces
 )
 SELECT jsonb_set(
   CASE WHEN e.seq<=coalesce((m.data->>'withheldSeq')::bigint,0)
         THEN (e.data-'subject') || '{"detail":"Withheld"}'::jsonb ELSE e.data END,
   '{seq}',to_jsonb(h.total+1-row_number() OVER (ORDER BY e.seq DESC)))
 FROM tail e CROSS JOIN head h LEFT JOIN isa.missions m ON m.id=e.mission ORDER BY e.seq`, t.Actor.Admin(), t.Actor.ID, limit)
}
