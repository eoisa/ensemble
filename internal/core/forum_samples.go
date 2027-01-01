package core

import (
	"strconv"
	"time"
	"unicode/utf8"
)

// ForumSampleAction accepts only a draw or one disposition on the
// caller's open card. No supplied author, source, model or reviewer.
type ForumSampleAction struct {
	Action   string `json:"action"`
	Sample   string `json:"sample,omitempty"`
	Decision string `json:"decision,omitempty"`
}

type ForumReviewCard struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
}

type ForumReview struct {
	Current     *ForumReviewCard `json:"current,omitempty"`
	Unavailable bool             `json:"unavailable,omitempty"`
	Assessed    int              `json:"assessed"`
	Concerns    int              `json:"concerns"`
	Last        string           `json:"last,omitempty"`
	LastThread  string           `json:"lastThread,omitempty"`
	LastPost    string           `json:"lastPost,omitempty"`
}

type sampleRef struct {
	ID      string
	Source  string
	Attempt string
}

// A default draw is bounded by the most recent 128 approvals
// with forum excerpts in the last week (at most 32 entries each). Collapse
// repeated references inside that window before drawing. The latest range
// wins even when an older request contained a longer excerpt.
const sampleLatest = `WITH recent AS MATERIALIZED (
 SELECT id,approved_at,data->'forum' AS forum FROM ensemble.model_requests
 WHERE tenant=$1 AND space=$2 AND jsonb_array_length(data->'forum')>0
   AND approved_at BETWEEN $4 AND $5
 ORDER BY approved_at DESC,id DESC LIMIT 128
`

const sampleQuery = sampleLatest + sampleCandidates + `SELECT selected FROM chosen`

const sampleCandidates = `), entries AS MATERIALIZED (
 SELECT DISTINCT ON (part->>'id') part->>'id' AS source,r.id AS attempt
 FROM recent r CROSS JOIN LATERAL jsonb_array_elements(r.forum) part
 ORDER BY part->>'id',r.approved_at DESC,r.id DESC
` + eligibleSamples + `ORDER BY random() LIMIT 1
)`

// Use one vote per approved request, even if an excerpt occurs twice in it.
// Only rank sources that also pass the ordinary draw's eligibility checks.
// Prefer the newest approved range, with a random tie-break between posts.
const repeatedSampleQuery = sampleLatest + `), entries AS MATERIALIZED (
 SELECT part->>'id' AS source,
        (array_agg(r.id ORDER BY r.approved_at DESC,r.id DESC))[1] AS attempt,
        count(DISTINCT r.id) AS uses
 FROM recent r CROSS JOIN LATERAL jsonb_array_elements(r.forum) part
 GROUP BY part->>'id' HAVING count(DISTINCT r.id) >= 2
` + eligibleSamples + `ORDER BY e.uses DESC, random() LIMIT 1
) SELECT selected FROM chosen`

const eligibleSamples = `), chosen AS (
SELECT jsonb_build_object('source',e.source,'attempt',e.attempt) AS selected
FROM entries e
CROSS JOIN LATERAL (
 SELECT data->>'thread' AS topic FROM ensemble.posts
 WHERE tenant=$1 AND space=$2 AND id=e.source AND data->>'author'<>$3
 AND data->>'held'='false' AND NOT data?'screening' AND data->>'screenVersion'=$6
 OFFSET 0
) p
CROSS JOIN LATERAL (
 SELECT 1 FROM ensemble.threads WHERE tenant=$1 AND space=$2 AND id=p.topic AND data->>'private'='false'
 OFFSET 0
) th
WHERE (SELECT 1 FROM ensemble.forum_samples WHERE tenant=$1 AND space=$2 AND reviewer=$3 AND source=e.source) IS NULL
`

// The first older draw starts after the same 128 requests as the regular
// draw. Subsequent pages seek strictly past their saved request. The
// extra row decides whether another page exists without counting history.
const earlierSampleQuery = `WITH page AS MATERIALIZED (
 SELECT id,approved_at,data->'forum' AS forum FROM ensemble.model_requests
 WHERE tenant=$1 AND space=$2 AND jsonb_array_length(data->'forum')>0
   AND approved_at BETWEEN $4 AND $5 AND (approved_at,id)<($7,$8)
 ORDER BY approved_at DESC,id DESC LIMIT 129
), recent AS MATERIALIZED (
 SELECT * FROM page ORDER BY approved_at DESC,id DESC LIMIT 128
` + sampleCandidates + `
SELECT jsonb_build_object(
 'sample',(SELECT selected FROM chosen),
 'edge',CASE WHEN (SELECT count(*) FROM page)>128 THEN
   (SELECT id FROM recent ORDER BY approved_at,id LIMIT 1) END)`

// Positions are private server state. Never let a requester pick an
// author, approval ID, time or offset, even when no card was available.
func (t *Tx) saveForumPosition(edge string) {
	t.exec(`INSERT INTO ensemble.forum_positions(tenant,space,reviewer,edge)
 VALUES($1,$2,$3,NULLIF($4,''))
 ON CONFLICT (tenant,space,reviewer) DO UPDATE SET edge=excluded.edge`, t.Tenant, t.Space, t.Actor.ID, edge)
}

func (t *Tx) olderSample(since time.Time) (sampleRef, string) {
	var pivot struct {
		ID string
		At time.Time
	}
	saved := t.read(`SELECT jsonb_build_object('id',r.id,'at',r.approved_at)
 FROM ensemble.forum_positions p JOIN ensemble.model_requests r
 ON (r.tenant,r.space,r.id)=(p.tenant,p.space,p.edge)
 WHERE p.tenant=$1 AND p.space=$2 AND p.reviewer=$3
 AND r.approved_at BETWEEN $4 AND $5`, &pivot, t.Tenant, t.Space, t.Actor.ID, since, t.Now)
	if !saved && !t.read(`SELECT jsonb_build_object('id',id,'at',approved_at)
 FROM ensemble.model_requests WHERE tenant=$1 AND space=$2
 AND jsonb_array_length(data->'forum')>0 AND approved_at BETWEEN $3 AND $4
 ORDER BY approved_at DESC,id DESC LIMIT 1 OFFSET 127`, &pivot, t.Tenant, t.Space, since, t.Now) {
		return sampleRef{}, "earlier_end"
	}
	var page struct {
		Sample sampleRef
		Edge   string
	}
	if !t.read(earlierSampleQuery, &page, t.Tenant, t.Space, t.Actor.ID, since, t.Now,
		strconv.Itoa(boardScreenVersion), pivot.At, pivot.ID) {
		return sampleRef{}, "earlier_end"
	}
	if saved || page.Edge != "" {
		t.saveForumPosition(page.Edge)
	}
	if page.Edge == "" {
		return page.Sample, "earlier_end"
	}
	return page.Sample, "earlier_more"
}

func (t *Tx) openSample() (ref sampleRef, ok bool) {
	ok = t.read(`SELECT jsonb_build_object('id',id,'source',source,'attempt',attempt)
 FROM ensemble.forum_samples WHERE tenant=$1 AND space=$2 AND reviewer=$3 AND decision IS NULL`,
		&ref, t.Tenant, t.Space, t.Actor.ID)
	return
}

// Check the original post and public audience again on every read and
// decision. Do not echo raw request metadata or the rest of a clipped post.
func (t *Tx) reviewSource(source string) (p Post, th Thread, ok bool) {
	ok = t.get("posts", source, &p) && p.ID == source && p.Author != t.Actor.ID &&
		!p.Held && p.Screening == "" && p.ScreenVersion == boardScreenVersion &&
		t.get("threads", p.Thread, &th) && th.ID == p.Thread && !th.Private
	return
}

func (t *Tx) reviewCard(ref sampleRef) (*ForumReviewCard, Post, Thread) {
	p, th, ok := t.reviewSource(ref.Source)
	var r ModelRequest
	if !ok || !t.get("model_requests", ref.Attempt, &r) {
		return nil, Post{}, Thread{}
	}
	var card *ForumReviewCard
	for _, part := range r.Forum {
		if part.ID != p.ID {
			continue
		}
		if card != nil || part.Bytes <= 0 || part.Bytes > part.Total || part.Total != len(p.Text) || !utf8.ValidString(p.Text[:part.Bytes]) {
			return nil, Post{}, Thread{}
		}
		card = &ForumReviewCard{ID: ref.ID, Text: p.Text[:part.Bytes], Truncated: part.Bytes < part.Total}
	}
	return card, p, th
}

func (t *Tx) ForumReview() (ForumReview, error) {
	var out ForumReview
	if !t.Actor.Security() {
		return out, ErrDenied
	}
	if ref, ok := t.openSample(); ok {
		out.Current, _, _ = t.reviewCard(ref)
		out.Unavailable = out.Current == nil
	}
	type answer struct {
		Source   string
		Decision string
	}
	recent := list[answer](t, `SELECT jsonb_build_object('source',source,'decision',decision)
 FROM ensemble.forum_samples WHERE tenant=$1 AND space=$2 AND reviewer=$3
 AND decision IS NOT NULL AND decision<>'unavailable'
 ORDER BY finished_at DESC,id DESC LIMIT 30`, t.Tenant, t.Space, t.Actor.ID)
	out.Assessed = len(recent)
	for _, a := range recent {
		if a.Decision != "clear" {
			out.Concerns++
		}
	}
	if len(recent) > 0 {
		out.Last = recent[0].Decision
		if p, th, ok := t.reviewSource(recent[0].Source); ok {
			out.LastThread = th.ID
			out.LastPost = p.ID
		}
	}
	return out, t.failure
}

func (t *Tx) finishSample(ref sampleRef, decision string) (Receipt, error) {
	var id string
	if !t.read(`UPDATE ensemble.forum_samples SET decision=$5,finished_at=$6
 WHERE tenant=$1 AND space=$2 AND reviewer=$3 AND id=$4 AND decision IS NULL RETURNING id`,
		&id, t.Tenant, t.Space, t.Actor.ID, ref.ID, decision, t.Now) {
		if t.failure != nil {
			return Receipt{}, t.failure
		}
		return Receipt{}, ErrConflict
	}
	t.record(Event{Kind: "oversight.assessed", Subject: id, Detail: decision, Private: true})
	t.notifyViewer(t.Actor.ID)
	return Receipt{ID: id, State: decision}, t.failure
}

func (t *Tx) ReviewForumSample(in ForumSampleAction) (Receipt, error) {
	if !t.Actor.Security() {
		return Receipt{}, ErrDenied
	}
	switch in.Action {
	case "draw", "earlier", "repeated":
		if in.Sample != "" || in.Decision != "" {
			return Receipt{}, ErrInvalid
		}
		if ref, ok := t.openSample(); ok {
			if c, _, _ := t.reviewCard(ref); c != nil {
				return Receipt{ID: ref.ID, State: "assigned"}, nil
			}
			if _, err := t.finishSample(ref, "unavailable"); err != nil {
				return Receipt{}, err
			}
		}
		since := t.Now.Add(-7 * 24 * time.Hour)
		var next sampleRef
		if in.Action == "earlier" {
			var empty string
			next, empty = t.olderSample(since)
			if next.Source == "" {
				return Receipt{State: empty}, t.failure
			}
		} else {
			query, empty := sampleQuery, "empty"
			if in.Action == "repeated" {
				query, empty = repeatedSampleQuery, "no_repeats"
			}
			if !t.read(query, &next, t.Tenant, t.Space, t.Actor.ID, since, t.Now, strconv.Itoa(boardScreenVersion)) {
				return Receipt{State: empty}, t.failure
			}
		}
		next.ID = ID("sample")
		t.exec(`INSERT INTO ensemble.forum_samples(tenant,space,id,reviewer,source,attempt,drawn_at)
   VALUES($1,$2,$3,$4,$5,$6,$7)`, t.Tenant, t.Space, next.ID, t.Actor.ID, next.Source, next.Attempt, t.Now)
		t.record(Event{Kind: "oversight.sampled", Subject: next.ID, Detail: in.Action, Private: true})
		t.notifyViewer(t.Actor.ID)
		return Receipt{ID: next.ID, State: "assigned"}, t.failure
	case "assess":
		if !ValidID(in.Sample) || (in.Decision != "clear" && categories[in.Decision] == "") {
			return Receipt{}, ErrInvalid
		}
		ref, ok := t.openSample()
		if !ok || ref.ID != in.Sample {
			return Receipt{}, ErrConflict
		}
		card, p, th := t.reviewCard(ref)
		if card == nil {
			return t.finishSample(ref, "unavailable")
		}
		if in.Decision != "clear" {
			if _, err := t.alert(p, th, in.Decision, t.Actor.ID); err != nil {
				return Receipt{}, err
			}
		}
		return t.finishSample(ref, in.Decision)
	default:
		return Receipt{}, ErrInvalid
	}
}
