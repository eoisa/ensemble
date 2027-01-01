package core

import (
	"slices"
	"time"
)

// Queue entries contain no post text. Limit mission previews even when
// one withdrawal reached thousands of different missions.
const InboxLimit = 12
const PreviewMissions = 3

type CaseSummary struct {
	Incident
	Affected    int        `json:"affected"`
	AccessUntil *time.Time `json:"accessUntil,omitempty"`
}
type IncidentPage struct {
	Items  []CaseSummary `json:"items"`
	Open   int           `json:"open"`
	Closed int           `json:"closed"`
	Next   string        `json:"next,omitempty"`
}
type ReviewPage struct {
	Items  []Review `json:"items"`
	Active int      `json:"active"`
	Next   string   `json:"next,omitempty"`
}

// Common viewer predicate for counts, continuation markers and results.
// A NULL grant expiry never suffices by itself. A member can read directly,
// including after a separate temporary grant to that user has expired.
const caseAccess = ` CROSS JOIN LATERAL (
 SELECT $3::boolean OR th.data->>'private'='false' OR th.data->'members' ? $4 AS direct
 ) actor
 CROSS JOIN LATERAL (
 SELECT CASE WHEN actor.direct THEN NULL ELSE
    (SELECT max(r.valid_until) FROM ensemble.reviews r WHERE r.tenant=$1 AND r.space=$2
     AND r.topic_id=th.id AND r.reviewer=$4 AND r.valid_until>$5) END AS expiry
 ) grant_scope `
const caseList = ` FROM ensemble.incidents i JOIN ensemble.threads th
 ON (th.tenant,th.space,th.id)=(i.tenant,i.space,i.topic) ` + caseAccess + `
 WHERE i.tenant=$1 AND i.space=$2 AND (actor.direct OR grant_scope.expiry IS NOT NULL) AND i.state=$6 `

func (t *Tx) Cases(state, after string) (IncidentPage, error) {
	var out IncidentPage
	if !t.Actor.Security() {
		return out, ErrDenied
	}
	if state == "" {
		state = "open"
	}
	if state != "open" && state != "closed" || after != "" && !ValidID(after) {
		return out, ErrInvalid
	}
	args := []any{t.Tenant, t.Space, t.Actor.Admin(), t.Actor.ID, t.Now}
	if !t.read(`SELECT jsonb_build_object('open',coalesce(sum(th.open_cases),0),
  'closed',coalesce(sum(th.closed_cases),0)) FROM ensemble.threads th `+caseAccess+`
  WHERE th.tenant=$1 AND th.space=$2 AND (th.open_cases>0 OR th.closed_cases>0)
    AND (actor.direct OR grant_scope.expiry IS NOT NULL)`, &out, args...) {
		return out, t.failure
	}
	args = append(args, state)
	var at *time.Time
	if after != "" && !t.read("SELECT i.sorted_at"+caseList+" AND i.id=$7", &at, append(args, after)...) {
		return IncidentPage{}, ErrMissing
	}
	if state == "open" && out.Open == 0 || state == "closed" && out.Closed == 0 {
		// The count query decodes a JSON object with no items field.
		// Preserve the same array shape as a populated page.
		out.Items = []CaseSummary{}
		return out, t.failure
	}
	// Resolve every marker against the same snapshot. A case that closed
	// between pages requires refreshing the open list.
	order := " ORDER BY i.sorted_at,i.id"
	compare := " AND (i.sorted_at,i.id)>($8,$9)"
	if state == "closed" {
		order = " ORDER BY i.sorted_at DESC,i.id DESC"
		compare = " AND (i.sorted_at,i.id)<($8,$9)"
	}
	args = append(args, InboxLimit+1)
	if at != nil {
		args = append(args, at, after)
		order = compare + order
	}
	order += " LIMIT $7"
	from := caseList + order
	if !t.Actor.Admin() {
		// Authorize each discussion once before consulting its sorted
		// index. Hidden reports cannot displace a visible page.
		from = ` FROM ensemble.threads th ` + caseAccess + ` CROSS JOIN LATERAL (
          SELECT i.data,i.sorted_at,i.id FROM ensemble.incidents i
          WHERE i.tenant=$1 AND i.space=$2 AND i.topic=th.id AND i.state=$6
           AND (actor.direct OR grant_scope.expiry IS NOT NULL) ` + order + `
        ) i WHERE th.tenant=$1 AND th.space=$2 AND (th.open_cases>0 OR th.closed_cases>0)
          AND (actor.direct OR grant_scope.expiry IS NOT NULL) ` + order
	}
	out.Items = list[CaseSummary](t, `SELECT (i.data-'missions') || jsonb_build_object(
   'accessUntil',grant_scope.expiry,'affected',jsonb_array_length(i.data->'missions'),
   'missions',jsonb_path_query_array(i.data->'missions','$[0 to 2]')) `+from, args...)
	if len(out.Items) > InboxLimit {
		out.Items = out.Items[:InboxLimit]
		out.Next = out.Items[InboxLimit-1].ID
	}
	return out, t.failure
}

func (t *Tx) Incidents() []CaseSummary {
	out, _ := t.Cases("open", "")
	return out.Items
}

func (t *Tx) ReviewAccess(after string) (ReviewPage, error) {
	out := ReviewPage{Items: []Review{}}
	if !t.Actor.Security() {
		return out, ErrDenied
	}
	if after != "" && !ValidID(after) {
		return out, ErrInvalid
	}
	const filter = ` FROM ensemble.reviews WHERE tenant=$1 AND space=$2 AND ($3 OR reviewer=$4) AND valid_until>$5 `
	args := []any{t.Tenant, t.Space, t.Actor.Admin(), t.Actor.ID, t.Now}
	at := t.Now
	if after != "" && !t.read("SELECT valid_until"+filter+" AND id=$6", &at, append(args, after)...) {
		return ReviewPage{}, ErrMissing
	}
	t.read("SELECT count(*)"+filter, &out.Active, args...)
	if out.Active == 0 {
		return out, t.failure
	}
	out.Items = list[Review](t, "SELECT data"+filter+" AND (valid_until,id)>($6,$7) ORDER BY valid_until,id LIMIT $8", append(args, at, after, InboxLimit+1)...)
	if len(out.Items) > InboxLimit {
		out.Items = out.Items[:InboxLimit]
		out.Next = out.Items[InboxLimit-1].ID
	}
	return out, t.failure
}

func (t *Tx) ActiveReviews() []Review {
	page, _ := t.ReviewAccess("")
	return page.Items
}

// IncidentMissions pages the exact mission list recorded at withdrawal.
// The live impact graph also includes historical and previously held work.
func (t *Tx) IncidentMissions(id, after string) (Page[string], error) {
	if after != "" && !ValidID(after) {
		return Page[string]{}, ErrInvalid
	}
	if _, err := t.caseSource(id, "Inspect affected missions "); err != nil {
		return Page[string]{}, err
	}
	var i Incident
	if !t.get("incidents", id, &i) {
		return Page[string]{}, ErrMissing
	}
	start := 0
	if after != "" {
		start = slices.Index(i.Missions, after) + 1
		if start == 0 {
			return Page[string]{}, ErrMissing
		}
	}
	t.record(Event{Kind: "incident.missions", Subject: id, Detail: "Viewed affected mission identifiers", Private: true})
	return page(i.Missions[start:], InboxLimit, 0, func(id string) string { return id }), t.failure
}
