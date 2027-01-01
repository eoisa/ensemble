package core

import (
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/eoisa/ensemble/internal/project"
)

const TopicLimit = 24
const PostLimit = 32

// Markers identify a position in the caller's current view. An identifier
// alone is never evidence of authority to see a thread or its counts.
type ForumQuery struct {
	PublicOnly bool   `json:"publicOnly,omitempty"`
	Search     string `json:"search,omitempty"`
	Purpose    string `json:"purpose,omitempty"`
	After      string `json:"after,omitempty"`
	Thread     string `json:"thread,omitempty"`
	Before     string `json:"before,omitempty"`
}

type Topic struct {
	Thread Thread `json:"thread"`
	Count  int    `json:"count"`
}
type ForumPage struct {
	Releases   []Release   `json:"releases,omitempty"`
	Topics     []Topic     `json:"topics"`
	Next       string      `json:"next,omitempty"`
	Discussion *Discussion `json:"discussion,omitempty"`
	Older      string      `json:"older,omitempty"`
}

func (q ForumQuery) valid() bool {
	if q.PublicOnly && (q.Thread != "" || q.Purpose != "" || q.Before != "") {
		return false
	}
	if !project.SafeText(q.Search, 140) || !project.SafeText(q.Purpose, 180) || q.Purpose != "" && strings.TrimSpace(q.Purpose) == "" || q.Thread == "" && q.Before != "" {
		return false
	}
	for _, v := range []string{q.After, q.Thread, q.Before} {
		if v != "" && !ValidID(v) {
			return false
		}
	}
	return true
}

// Bind a typed upper bound even for a first page. With pooled generic
// plans, an optional OR or COALESCE expression under RLS can leave the
// cursor as a filter over the full history instead of an index condition.
func newestCursor() pgtype.Timestamptz {
	return pgtype.Timestamptz{InfinityModifier: pgtype.Infinity, Valid: true}
}

func (t *Tx) topicPage(q ForumQuery) (ForumPage, error) {
	if !q.valid() {
		return ForumPage{}, ErrInvalid
	}
	// A new workspace can have just one discussion while a peer already
	// has thousands. Keep the tenant and cursor on the ordered index even
	// when the database has statistics only for the older tenant.
	defer t.preferRange()()
	after := newestCursor()
	if q.After != "" {
		var th Thread
		if !t.get("threads", q.After, &th) || q.PublicOnly && th.Private || !t.inspect(th, q.Purpose, "page_marker") {
			return ForumPage{}, ErrMissing
		}
		if !t.read("SELECT accepted_at FROM ensemble.threads WHERE tenant=$1 AND space=$2 AND id=$3", &after, t.Tenant, t.Space, q.After) {
			return ForumPage{}, ErrMissing
		}
	}
	// Audit privileged searches including misses without storing their text.
	// Each private result also gets its own thread-specific read receipt.
	if q.Search != "" && t.Actor.Security() {
		reason := q.Purpose
		if reason == "" {
			reason = "participant search"
		}
		t.record(Event{Kind: "private.searched", Detail: reason, Private: true})
	}
	// Match before either limit. Literal substring matching avoids treating
	// user input as wildcards. The selected Unicode collation also works in locale C.
	const query = `SELECT jsonb_build_object('thread',th.data,'count',th.post_count)
   FROM ensemble.threads th
   WHERE th.tenant=$1 AND th.space=$2 AND th.accepted_at IS NOT NULL AND (NOT $12 OR th.data->>'private'='false') AND (th.accepted_at,th.id)<($8,$9)
     AND CASE WHEN th.data->>'private'='false' OR th.data->'members' ? $3 OR $4
      OR ($5 AND EXISTS(SELECT 1 FROM ensemble.reviews r WHERE r.tenant=$1 AND r.space=$2 AND r.topic_id=th.id
        AND r.reviewer=$3 AND r.valid_until>$6))
     THEN $7::text='' OR strpos(lower((th.data->>'title') COLLATE pg_catalog."unicode"),lower($7 COLLATE pg_catalog."unicode"))>0
       OR EXISTS(SELECT 1 FROM ensemble.posts p
           WHERE p.tenant=$1 AND p.space=$2 AND p.topic_id=th.id
             AND ($10 OR p.data->>'held'='false')
             AND strpos(lower((p.data->>'text') COLLATE pg_catalog."unicode"),lower($7 COLLATE pg_catalog."unicode"))>0)
     ELSE false END
   ORDER BY th.accepted_at DESC,th.id DESC LIMIT $11`
	topics := list[Topic](t, t.forumSQL(query), t.Tenant, t.Space, t.Actor.ID, t.Actor.Admin() && q.Purpose != "", t.Actor.Security() && q.Purpose != "", t.Now, q.Search, after, q.After, t.Actor.Security(), TopicLimit+1, q.PublicOnly || !t.Actor.human())
	page := ForumPage{Topics: topics}
	if len(topics) > TopicLimit {
		page.Topics = topics[:TopicLimit]
		page.Next = page.Topics[TopicLimit-1].Thread.ID
	}
	for _, item := range page.Topics {
		if !t.access(item.Thread, q.Purpose) {
			return ForumPage{}, ErrMissing
		}
	}
	return page, t.failure
}

// The caller must authorize the thread before requesting this projection.
// Search returns matching messages even if the title also matches.
func (t *Tx) postPage(th Thread, q ForumQuery) (Discussion, string, error) {
	before := newestCursor()
	if q.Before != "" {
		if !t.read(`SELECT accepted_at FROM ensemble.posts WHERE tenant=$1 AND space=$2 AND id=$3 AND topic_id=$4`, &before, t.Tenant, t.Space, q.Before, th.ID) {
			return Discussion{}, "", ErrMissing
		}
	}
	rows := list[Post](t, t.forumSQL(`SELECT data FROM ensemble.posts WHERE tenant=$1 AND space=$2 AND topic_id=$3
   AND (accepted_at,id)<($4,$5)
   AND ($6::text='' OR (($7 OR data->>'held'='false') AND
      strpos(lower((data->>'text') COLLATE pg_catalog."unicode"),lower($6 COLLATE pg_catalog."unicode"))>0))
   ORDER BY accepted_at DESC,id DESC LIMIT $8`), t.Tenant, t.Space, th.ID, before, q.Before, q.Search, t.Actor.Security(), PostLimit+1)
	var next string
	if len(rows) > PostLimit {
		rows = rows[:PostLimit]
		next = rows[PostLimit-1].ID
	}
	for i := range rows {
		p := &rows[i]
		if p.Held && !t.Actor.Security() {
			*p = Post{ID: p.ID, Thread: p.Thread, Author: p.Author, Created: p.Created, Intent: p.Intent, Held: true, Text: "[Withheld for review]"}
		}
	}
	t.challengeStates(rows)
	slices.Reverse(rows)
	d := Discussion{Thread: th, Posts: rows}
	if th.Private && !t.Actor.Admin() && !slices.Contains(th.Members, t.Actor.ID) {
		// This discussion may be far beyond the first page of grants.
		if !t.read(`SELECT valid_until FROM ensemble.reviews WHERE tenant=$1 AND space=$2 AND topic_id=$3
      AND reviewer=$4 AND valid_until>$5 ORDER BY valid_until DESC LIMIT 1`, &d.AccessUntil, t.Tenant, t.Space, th.ID, t.Actor.ID, t.Now) {
			return Discussion{}, "", ErrMissing
		}
	}
	return d, next, t.failure
}

func (t *Tx) Forum(q ForumQuery) (ForumPage, error) {
	page, err := t.topicPage(q)
	if q.PublicOnly {
		return page, err
	}
	if err != nil {
		return ForumPage{}, err
	}
	var th Thread
	for _, topic := range page.Topics {
		if q.Thread == "" || q.Thread == topic.Thread.ID {
			th = topic.Thread
			break
		}
	}
	if th.ID == "" && q.Thread != "" {
		// A deep link may refer to a topic outside this page. Never substitute
		// a different thread when the original audience becomes inaccessible.
		if !t.get("threads", q.Thread, &th) || !t.access(th, q.Purpose) {
			return page, t.failure
		}
	}
	if th.ID != "" {
		d, next, err := t.postPage(th, q)
		if err != nil {
			return ForumPage{}, err
		}
		page.Discussion = &d
		page.Releases = t.forumReleases(d)
		page.Older = next
	}
	return page, t.failure
}

// Board retains the legacy list shape as a bounded first page. Forum
// returns topic metadata and one discussion with continuation markers.
func (t *Tx) Board(search, purpose string) ([]Discussion, error) {
	q := ForumQuery{Search: search, Purpose: purpose}
	page, err := t.topicPage(q)
	if err != nil {
		return nil, err
	}
	out := make([]Discussion, 0, len(page.Topics))
	for _, topic := range page.Topics {
		d, _, err := t.postPage(topic.Thread, q)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}
