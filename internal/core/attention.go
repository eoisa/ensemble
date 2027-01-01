package core

import (
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// An owner can have actionable work outside the most recent missions.
// Return at most one row per mission. Never return the text of a private
// incident, a proposed change, a provider response or an unknown write.
type AttentionRow struct {
	Mission  string     `json:"mission"`
	Revision int        `json:"revision"`
	Goal     string     `json:"goal"`
	State    string     `json:"state"`
	Kind     string     `json:"kind"`
	Opened   time.Time  `json:"opened"`
	Due      *time.Time `json:"due,omitempty"`
	Charges  int        `json:"charges"`
	Reserved int64      `json:"reserved"`
	Writes   int        `json:"writes"`
	Withheld bool       `json:"withheld"`
}
type AttentionPage struct {
	Items []AttentionRow `json:"items"`
	Next  string         `json:"next,omitempty"`
	Now   time.Time      `json:"now"`
}

const ownAttention = ` FROM ensemble.owner_attention
 WHERE tenant=$1 AND space=$2 AND owner_id=$3 `

func (t *Tx) NeedsAttention() bool {
	if t.Actor.Role == "service" || t.Actor.Role == "system" {
		return false
	}
	var found bool
	t.read(`SELECT EXISTS (SELECT 1`+ownAttention+`AND priority IN (1,2))
 OR EXISTS (SELECT 1`+ownAttention+`AND priority IN (0,3) AND due_at>$4)`,
		&found, t.Tenant, t.Space, t.Actor.ID, t.Now)
	return found
}

// Seek each index separately before merging the short lists. In particular,
// a deep marker must never mean scanning every newer completed mission.
const requiredRows = `
 (SELECT *,1 AS lane,opened_at AS point,'receipt' AS kind ` + ownAttention + `
  AND priority=1 AND $5::int<=1 AND (opened_at,mission)>($6,$7)
  ORDER BY opened_at,mission LIMIT $8)
 UNION ALL
 (SELECT *,2 AS lane,due_at AS point,'approval' AS kind ` + ownAttention + `
  AND priority IN (0,3) AND due_at>$4 AND $5::int<=2
  AND (due_at,mission)>(CASE WHEN $5=2 THEN $6::timestamptz ELSE '-infinity' END,$7)
  ORDER BY due_at,mission LIMIT $8)
 UNION ALL
 (SELECT *,3 AS lane,opened_at AS point,'blocked' AS kind ` + ownAttention + `
  AND priority=2 AND $5::int<=3
  AND (opened_at,mission)>(CASE WHEN $5=3 THEN $6::timestamptz ELSE '-infinity' END,$7)
  ORDER BY opened_at,mission LIMIT $8)
`
const pausedRows = `
 SELECT *,4 AS lane,coalesce(due_at,opened_at) AS point,'paused' AS kind ` + ownAttention + `
 AND priority=3 AND $5::int<=4 AND coalesce(due_at,opened_at)<=$4
 AND (coalesce(due_at,opened_at),mission)>($6,$7)
 ORDER BY coalesce(due_at,opened_at),mission LIMIT $8
`

func (t *Tx) Attention(kind, after string) (AttentionPage, error) {
	out := AttentionPage{Items: []AttentionRow{}, Now: t.Now}
	if t.Actor.Role == "service" || t.Actor.Role == "system" {
		return out, ErrDenied
	}
	if kind != "" && kind != "required" && kind != "paused" || after != "" && !ValidID(after) {
		return out, ErrInvalid
	}
	args := []any{t.Tenant, t.Space, t.Actor.ID, t.Now}
	lane := 0
	cursor := pgtype.Timestamptz{InfinityModifier: pgtype.NegativeInfinity, Valid: true}
	if after != "" {
		// Resolve the marker in the reader's current snapshot, including
		// expiry. An inaccessible or resolved item forces a fresh first page.
		var marker struct {
			Lane  int       `json:"lane"`
			Point time.Time `json:"point"`
		}
		if !t.read(`SELECT jsonb_build_object(
   'lane',CASE WHEN priority=1 THEN 1 WHEN priority=2 THEN 3
               WHEN due_at>$4 THEN 2 WHEN priority=3 THEN 4 ELSE 0 END,
   'point',CASE WHEN priority IN (1,2) THEN opened_at ELSE coalesce(due_at,opened_at) END)
  `+ownAttention+`AND mission=$5`, &marker, append(args, after)...) ||
			marker.Lane == 0 || (marker.Lane == 4) != (kind == "paused") {
			return out, ErrMissing
		}
		lane = marker.Lane
		cursor = pgtype.Timestamptz{Time: marker.Point, Valid: true}
	}
	rows := requiredRows
	if kind == "paused" {
		rows = pausedRows
	}
	args = append(args, lane, cursor, after, InboxLimit+1)
	out.Items = list[AttentionRow](t, `WITH candidates AS (`+rows+`),
 page AS MATERIALIZED (SELECT * FROM candidates ORDER BY lane,point,mission LIMIT $8)
 SELECT jsonb_build_object(
  'mission',p.mission,'revision',m.data->'revision','state',p.state,'kind',p.kind,
  'goal',CASE WHEN redacted THEN '' ELSE left(m.data->>'goal',160) END,'withheld',redacted,
  'opened',p.opened_at,'due',CASE WHEN p.due_at>$4 THEN p.due_at END,
  'charges',p.bills,'reserved',p.bill_limit,'writes',p.writes)
 FROM page p CROSS JOIN LATERAL (
  SELECT data,coalesce((data->>'withheldThrough')::int >= (data->>'revision')::int,false) AS redacted
  FROM ensemble.missions WHERE tenant=$1 AND space=$2 AND id=p.mission AND data->>'owner'=$3 OFFSET 0
 ) m ORDER BY p.lane,p.point,p.mission`, args...)
	if len(out.Items) > InboxLimit {
		out.Items = out.Items[:InboxLimit]
		out.Next = out.Items[InboxLimit-1].Mission
	}
	return out, t.failure
}
