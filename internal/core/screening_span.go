package core

import (
	"strings"
	"time"
)

// Ingress sees the two immediate predecessors, newest first. A different
// speaker, audience, or moderation boundary ends the span. Never join
// unrelated findings promoted under the shared system identity.
func (t *Tx) screenIncoming(p *Post) error {
	p.ScreenVersion = boardScreenVersion
	p.Screening = screenMessage(p.Text)
	if p.Screening != "" || p.Author == "ensemble-system" {
		return nil
	}
	restore := t.preferRange()
	prior := list[Post](t, `SELECT data FROM ensemble.posts
 WHERE tenant=$1 AND space=$2 AND data->>'thread'=$3 AND accepted_at >= $4
 ORDER BY accepted_at DESC,id DESC LIMIT 2`, t.Tenant, t.Space, p.Thread, t.Now.Add(-screenInterval))
	restore()
	if t.failure != nil {
		return t.failure
	}
	p.Screening, p.ScreenParts = screenSpan(*p, prior)
	return nil
}

const screenInterval = 5 * time.Minute

// An agent can receive adjacent fragments from separate contributors.
// Match across identities only for public posts that both opted into
// delivery, or tasks in the same mission. A private or human-only reply
// cannot cause a different writer's future message to be restricted.
func sharedDelivery(p, q Post) bool {
	if p.Author == "" || q.Author == "" || p.Author == "ensemble-system" || q.Author == "ensemble-system" {
		return false
	}
	if p.Author == q.Author {
		return true
	}
	if p.AgentVersion != q.AgentVersion {
		return false
	}
	if p.Mission == "" {
		return p.AllowAgents && q.AllowAgents
	}
	return p.Attempt != "" && q.Attempt != ""
}

func adjacentPost(p, q Post) bool {
	return !q.Held && q.Thread == p.Thread && sharedDelivery(p, q) && q.Mission == p.Mission &&
		p.AllowAgents == q.AllowAgents && p.Route == q.Route && p.AgentSnapshot == q.AgentSnapshot &&
		!q.Created.After(p.Created) && p.Created.Sub(q.Created) <= screenInterval && q.signal() == ""
}

// Inspect only a bounded suffix and prefix around each join. Try both a
// word boundary and a continuation within a word. Posts stay separate on
// disk. An alert never copies an earlier post into a later audience.
func screenSpan(p Post, prior []Post) (string, int) {
	const edge = 240
	if len(prior) == 0 || !adjacentPost(p, prior[0]) {
		return "", 0
	}
	suffix := func(text string) string {
		r := []rune(strings.TrimSpace(text))
		return string(r[max(0, len(r)-edge):])
	}
	r := []rune(strings.TrimSpace(p.Text))
	end := string(r[:min(len(r), edge)])
	mid := suffix(prior[0].Text)
	if mid == "" || end == "" {
		return "", 0
	}
	parts := []string{" ", ""}
	for _, sep := range parts {
		if hit := screenMessage(mid + sep + end); hit != "" {
			return hit, 2
		}
	}
	if len(prior) < 2 || !adjacentPost(p, prior[1]) || prior[1].Created.After(prior[0].Created) || mid != strings.TrimSpace(prior[0].Text) {
		return "", 0
	}
	head := suffix(prior[1].Text)
	for _, sep := range parts {
		first := head + sep + mid
		if screenMessage(first) != "" {
			continue
		}
		for _, last := range parts {
			if hit := screenMessage(first + last + end); hit != "" {
				return hit, 3
			}
		}
	}
	return "", 0
}

// Recheck pre-upgrade posts at their original position, including on an
// already-issued context. Fetch all candidates in one bounded query.
// Every read stays inside the same tenant, workspace and thread. The two
// earlier messages are for controller triage alone.
func (t *Tx) historicalSignals(ids []string) map[string]Post {
	if len(ids) == 0 {
		return nil
	}
	restore := t.preferRange()
	defer restore()
	type span struct {
		Current Post   `json:"current"`
		Prior   []Post `json:"prior"`
	}
	rows := list[span](t, `SELECT jsonb_build_object('current',p.data,'prior',(
    SELECT jsonb_agg(q.data ORDER BY q.accepted_at DESC,q.id DESC) FROM (
       SELECT data,accepted_at,id FROM ensemble.posts
       WHERE tenant=$1 AND space=$2 AND data->>'thread'=p.topic_id
         AND (accepted_at,id)<(p.accepted_at,p.id)
         AND accepted_at>=p.accepted_at-$4::interval
       ORDER BY accepted_at DESC,id DESC LIMIT 2
    ) q))
   FROM unnest($3::text[]) wanted(id)
   CROSS JOIN LATERAL (
     SELECT data,topic_id,id,accepted_at FROM ensemble.posts
      WHERE tenant=$1 AND space=$2 AND id=wanted.id OFFSET 0
   ) p`, t.Tenant, t.Space, ids, screenInterval)
	if len(rows) != len(ids) {
		t.fail(ErrDenied)
		return nil
	}
	var flagged map[string]Post
	for _, row := range rows {
		p := row.Current
		p.Screening = p.signal()
		if p.Screening == "" && p.Author != "ensemble-system" {
			p.Screening, p.ScreenParts = screenSpan(p, row.Prior)
		}
		if p.Screening != "" {
			if flagged == nil {
				flagged = make(map[string]Post)
			}
			flagged[p.ID] = p
		}
	}
	return flagged
}
