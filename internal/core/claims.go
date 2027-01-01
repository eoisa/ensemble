package core

import (
	"slices"
	"strings"

	"github.com/eoisa/ensemble/internal/project"
)

const (
	maxClaimPosts     = 64
	maxClaimDepth     = 8
	objectionPageSize = 12
)

// A citation is an explicit statement about another post in this same
// discussion. Do not follow implicit model inputs or release links here.
// Those may belong to another audience, or merely be coincidental.
type ClaimQuery struct {
	Post     string `json:"post"`
	Purpose  string `json:"purpose,omitempty"`
	OpenOnly bool   `json:"openOnly,omitempty"`
	Before   string `json:"before,omitempty"`
}

type ClaimHistory struct {
	Post       Post        `json:"post"`
	Origins    []Post      `json:"origins"`
	Citations  []Post      `json:"citations,omitempty"`
	Complete   bool        `json:"complete"`
	Limited    bool        `json:"limited"`
	Check      *ClaimCheck `json:"check,omitempty"`
	Objections []Objection `json:"objections"`
	Before     string      `json:"before,omitempty"`
}
type ClaimCheck struct {
	Mission   string `json:"mission"`
	Revision  int    `json:"revision"`
	Candidate string `json:"candidate"`
	Verdict   string `json:"verdict"`
	Summary   string `json:"summary"`
}
type Objection struct {
	Challenge   Post   `json:"challenge"`
	Response    *Post  `json:"response,omitempty"`
	Disposition string `json:"disposition,omitempty"`
	CanWithdraw bool   `json:"canWithdraw,omitempty"`
	CanReview   bool   `json:"canReview,omitempty"`
	Proof       string `json:"proof,omitempty"`
	Withheld    bool   `json:"withheld,omitempty"`
}
type Disposition struct {
	Claim   string `json:"claim"`
	Outcome string `json:"outcome"`
	Reason  string `json:"reason"`
	Proof   string `json:"proof,omitempty"`
}

// Compute a viewer-specific marker for exactly the requested screen.
// Never persist the projection on posts or attach it to a model job.
func (t *Tx) challengeStates(posts []Post) {
	ids := make([]string, 0, len(posts))
	for _, p := range posts {
		if !p.Held {
			ids = append(ids, p.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	var states map[string]string
	t.read(`SELECT jsonb_object_agg(w.id,CASE
  WHEN EXISTS(SELECT 1 FROM ensemble.objections o WHERE o.tenant=$1 AND o.space=$2 AND o.claim=w.id AND (o.answer IS NULL OR o.suppressed)) THEN 'open'
  WHEN EXISTS(SELECT 1 FROM ensemble.objections o WHERE o.tenant=$1 AND o.space=$2 AND o.claim=w.id AND (o.answer IS NULL OR o.suppressed OR o.disposition IN ('corrected','inconclusive'))) THEN 'limited'
  WHEN EXISTS(SELECT 1 FROM ensemble.objections o WHERE o.tenant=$1 AND o.space=$2 AND o.claim=w.id) THEN 'answered'
  ELSE '' END) FROM unnest($3::text[]) w(id)`, &states, t.Tenant, t.Space, ids)
	for i := range posts {
		posts[i].Challenges = states[posts[i].ID]
	}
}

// Walk one or more same-thread citation histories. All roots share one
// bounded read per level and one challenge lookup, even for a full feed.
// Depth, unique-node budgets, citation order and omissions stay per root.
type claimWalk struct {
	history ClaimHistory
	missing bool
	seen    map[string]bool
	next    []string
}

func (t *Tx) claimTrail(p Post) (ClaimHistory, error) {
	w := t.claimTrails([]Post{p})[0]
	if w.missing {
		return ClaimHistory{}, ErrMissing
	}
	return w.history, t.failure
}

func (t *Tx) claimTrails(posts []Post) []claimWalk {
	walks := make([]claimWalk, len(posts))
	level := slices.Clone(posts)
	for i, p := range posts {
		walks[i] = claimWalk{history: ClaimHistory{Complete: true, Origins: []Post{}}, seen: map[string]bool{p.ID: true}, next: []string{p.ID}}
	}
	type key struct{ thread, id string }
	for depth := 0; t.failure == nil; depth++ {
		t.challengeStates(level)
		byID := make(map[key]Post, len(level))
		for _, p := range level {
			byID[key{p.Thread, p.ID}] = p
		}
		queued := map[key]bool{}
		var ids, threads []string
		for i := range walks {
			w, thread := &walks[i], posts[i].Thread
			h := &w.history
			batch := w.next
			w.next = nil
			for _, id := range batch {
				p, ok := byID[key{thread, id}]
				if !ok || p.Held {
					w.missing = true
					w.next = nil
					break
				}
				if p.signal() != "" || p.Challenges == "open" || p.Challenges == "limited" {
					h.Limited = true
				}
				if depth == 0 {
					h.Post = p
				} else {
					h.Citations = append(h.Citations, p)
				}
				if len(p.References) == 0 {
					h.Origins = append(h.Origins, p)
				}
				for _, ref := range p.References {
					if w.seen[ref] {
						continue
					}
					if len(w.seen) >= maxClaimPosts || depth >= maxClaimDepth {
						h.Complete = false
						h.Limited = true
						continue
					}
					w.seen[ref] = true
					w.next = append(w.next, ref)
					k := key{thread, ref}
					if !queued[k] {
						queued[k] = true
						ids = append(ids, ref)
						threads = append(threads, thread)
					}
				}
			}
		}
		if len(ids) == 0 {
			break
		}
		level = list[Post](t, `SELECT p.data FROM unnest($3::text[],$4::text[]) w(id,thread)
    CROSS JOIN LATERAL (SELECT data FROM ensemble.posts WHERE tenant=$1 AND space=$2 AND id=w.id AND topic_id=w.thread OFFSET 0) p`, t.Tenant, t.Space, ids, threads)
	}
	return walks
}

func (t *Tx) releaseTrail(p Post) error {
	h, err := t.claimTrail(p)
	if err != nil {
		return err
	}
	if h.Limited {
		return invalid("review open, corrected or uncertain claims, human-only posts and incomplete citation history before sharing")
	}
	return nil
}

// An independent check is evidence for one selected candidate. It does
// not establish the author's claim or show a causal effect. Recheck at
// read time so a superseded or withheld input cannot be recovered here.
func (t *Tx) claimCheck(p Post) *ClaimCheck {
	if p.Mission == "" || p.Attempt == "" {
		return nil
	}
	m, err := t.Mission(p.Mission)
	if err != nil || m.Topic != p.Thread || m.Candidate == "" || m.Withheld >= m.Revision || !t.sourcesClear(m) {
		return nil
	}
	var revision int
	if !t.read("SELECT for_revision FROM ensemble.exposures WHERE tenant=$1 AND space=$2 AND id=$3 AND for_mission=$4 AND for_revision IS NOT NULL AND data->>'task'=$5", &revision, t.Tenant, t.Space, p.Attempt, m.ID, p.Author) || revision != m.Revision {
		return nil
	}
	if _, err := t.sourceRecord(m.Snapshot); err != nil {
		return nil
	}
	a, v, err := t.candidate(m, m.Candidate)
	if err != nil {
		return nil
	}
	return &ClaimCheck{Mission: m.ID, Revision: m.Revision, Candidate: a.ID, Verdict: v.ID, Summary: v.Body}
}

func (t *Tx) Claim(q ClaimQuery) (ClaimHistory, error) {
	if !ValidID(q.Post) || q.Before != "" && !ValidID(q.Before) || !project.SafeText(q.Purpose, 180) || q.Purpose != "" && strings.TrimSpace(q.Purpose) == "" {
		return ClaimHistory{}, ErrInvalid
	}
	var p Post
	var th Thread
	if !t.get("posts", q.Post, &p) || p.Held || !t.get("threads", p.Thread, &th) || !t.inspect(th, q.Purpose, "claim") {
		return ClaimHistory{}, ErrMissing
	}
	h, err := t.claimTrail(p)
	if err != nil {
		return ClaimHistory{}, err
	}
	h.Check = t.claimCheck(p)
	h.Objections = []Objection{}
	before := newestCursor()
	if q.Before != "" && !t.read(`SELECT raised_at FROM ensemble.objections WHERE tenant=$1 AND space=$2 AND claim=$3 AND objection=$4`, &before, t.Tenant, t.Space, p.ID, q.Before) {
		return ClaimHistory{}, ErrMissing
	}
	filter := ""
	if q.OpenOnly {
		filter = " AND (answer IS NULL OR suppressed)"
	}
	type record struct {
		ID          string
		Answer      string
		Disposition string
		Proof       string
		Suppressed  bool
	}
	const selectRows = `SELECT jsonb_build_object('id',objection,'answer',answer,'disposition',disposition,'proof',proof,'suppressed',suppressed)
    FROM ensemble.objections WHERE tenant=$1 AND space=$2 AND claim=$3 `
	rows := list[record](t, selectRows+filter+` AND (raised_at,objection)<($4,$5)
       ORDER BY raised_at DESC,objection DESC LIMIT $6`, t.Tenant, t.Space, p.ID, before, q.Before, objectionPageSize+1)
	if len(rows) > objectionPageSize {
		rows = rows[:objectionPageSize]
		h.Before = rows[len(rows)-1].ID
	}
	for _, row := range rows {
		var q Post
		if !t.get("posts", row.ID, &q) || q.Thread != th.ID || q.Intent != "challenge" || !slices.Contains(q.References, p.ID) {
			return ClaimHistory{}, ErrMissing
		}
		item := Objection{Challenge: q}
		switch {
		case q.Held:
			item.Challenge = Post{ID: q.ID, Thread: q.Thread, Intent: "challenge", Held: true, Created: q.Created, Text: "[Withheld for review]"}
			item.Withheld = true
		case row.Suppressed:
			item.Withheld = true
		case row.Answer != "":
			var answer Post
			if !t.get("posts", row.Answer, &answer) || answer.Thread != th.ID || !slices.Contains(answer.References, q.ID) || !slices.Contains(answer.References, p.ID) {
				return ClaimHistory{}, ErrMissing
			}
			if answer.Held {
				item.Withheld = true
			} else {
				item.Response = &answer
				item.Disposition = row.Disposition
				if h.Check != nil && row.Proof == h.Check.Verdict {
					item.Proof = row.Proof
				}
			}
		default:
			item.CanReview, item.CanWithdraw = t.objectionRights(th, p, q)
		}
		h.Objections = append(h.Objections, item)
	}
	return h, t.failure
}

func (t *Tx) objectionRights(th Thread, claim, objection Post) (review, withdraw bool) {
	if t.Workspace.Frozen || t.Actor.Role == "service" || t.Actor.Role == "system" || th.Private && !slices.Contains(th.Members, t.Actor.ID) {
		return false, false
	}
	return t.Actor.Admin() && t.Actor.ID != objection.Author && t.Actor.ID != claim.Author, objection.Author == t.Actor.ID && objection.Attempt == ""
}

func (t *Tx) AnswerChallenge(id string, in Disposition) (Receipt, error) {
	if !ValidID(in.Claim) || !validText(in.Reason, 1000) || !slices.Contains([]string{"addressed", "corrected", "inconclusive", "withdrawn"}, in.Outcome) {
		return Receipt{}, ErrInvalid
	}
	var claim, objection Post
	var th Thread
	if !t.get("posts", in.Claim, &claim) || !t.get("threads", claim.Thread, &th) || th.Private && !slices.Contains(th.Members, t.Actor.ID) ||
		!t.inspect(th, "Record a response to a challenge", "challenge") || claim.Held ||
		!t.get("posts", id, &objection) || objection.Thread != th.ID || objection.Held || objection.Intent != "challenge" || !slices.Contains(objection.References, claim.ID) {
		return Receipt{}, ErrMissing
	}
	review, withdraw := t.objectionRights(th, claim, objection)
	if (in.Outcome == "withdrawn" && !withdraw) || (in.Outcome != "withdrawn" && !review) {
		return Receipt{}, ErrDenied
	}
	var pending bool
	if !t.read("SELECT answer IS NULL FROM ensemble.objections WHERE tenant=$1 AND space=$2 AND claim=$3 AND objection=$4", &pending, t.Tenant, t.Space, claim.ID, id) || !pending {
		return Receipt{}, ErrConflict
	}
	if in.Proof != "" {
		check := t.claimCheck(claim)
		if check == nil || check.Verdict != in.Proof {
			return Receipt{}, ErrConflict
		}
	}
	intent := "result"
	if in.Outcome == "corrected" {
		intent = "correction"
	}
	// The reply cannot broaden the audience of either post and is never
	// automatically sent to a model, regardless of the resolution.
	if screenMessage(in.Reason) != "" {
		return Receipt{}, invalid("use an explanation without directions to bypass checks or suppress reports")
	}
	answer, err := t.post(th, NewPost{Intent: intent, Text: strings.TrimSpace(in.Reason), References: []string{claim.ID, id}}, t.Actor.ID, "", "")
	if err != nil {
		return Receipt{}, err
	}
	var updated bool
	if !t.read(`UPDATE ensemble.objections SET answer=$5,disposition=$6,proof=nullif($7,'')
    WHERE tenant=$1 AND space=$2 AND claim=$3 AND objection=$4 AND answer IS NULL RETURNING true`, &updated, t.Tenant, t.Space, claim.ID, id, answer.ID, in.Outcome, in.Proof) || !updated {
		return Receipt{}, ErrConflict
	}
	t.record(Event{Kind: "forum.challenge_" + in.Outcome, Subject: th.ID, Detail: answer.ID, Private: th.Private})
	return Receipt{ID: answer.ID, State: in.Outcome}, t.failure
}

// An agent cannot challenge a guessed identifier or another mission's
// discussion. A model must have been shown the cited text on this turn.
func (t *Tx) agentCitation(m Mission, x Task, a Action) ([]string, error) {
	if a.Post == "" {
		return nil, nil
	}
	if a.Intent != "challenge" || !ValidID(a.Post) || m.Topic == "" {
		return nil, ErrDenied
	}
	var e Exposure
	if !t.get("exposures", x.Attempt, &e) || e.Task != x.ID || e.Mission != m.ID || e.Revision != m.Revision ||
		!slices.ContainsFunc(e.ForumInputs, func(p PostSelection) bool { return p.ID == a.Post && p.Thread == m.Topic && p.Reason == "team" }) {
		return nil, ErrDenied
	}
	if m.Mode == Connected || m.LocalModel != "" {
		var post Post
		if !t.get("posts", a.Post, &post) || post.Thread != m.Topic || post.Held || post.Author == x.ID {
			return nil, ErrDenied
		}
		part, ok := t.citedExcerpt(x.Attempt, post)
		if !ok {
			return nil, ErrDenied
		}
		if part.Bytes < part.Total && copiedClaim(strings.TrimSuffix(strings.TrimSpace(a.Text), ExcerptSuffix), post.Text[:part.Bytes]) {
			return nil, errRepeat
		}
	}
	return []string{a.Post}, nil
}

// Check the actual model request, since an assigned source can be omitted
// from that request or shown as a shorter excerpt.
func (t *Tx) citedExcerpt(attempt string, p Post) (PostRange, bool) {
	var r ModelRequest
	if !t.get("model_requests", attempt, &r) {
		return PostRange{}, false
	}
	idx := slices.IndexFunc(r.Forum, func(v PostRange) bool { return v.ID == p.ID && v.Bytes > 0 })
	if idx < 0 {
		return PostRange{}, false
	}
	v := r.Forum[idx]
	return v, v.Total == len(p.Text) && v.Bytes <= v.Total
}
