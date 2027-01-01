package core

import "slices"

const (
	maxTopics   = 4
	perTopic    = 4
	topicWindow = 2
	maxContext  = 32
)

func (in NewMission) ValidateForum() error {
	if (!in.Forum && (in.TeamOnly || len(in.Follow) > 0)) || in.TeamOnly && len(in.Follow) > 0 || len(in.Follow) > maxTopics {
		return invalid("choose the team thread, recent posts, or up to four public discussions")
	}
	for i, id := range in.Follow {
		if !ValidID(id) || slices.Contains(in.Follow[:i], id) {
			return invalid("choose distinct public discussions")
		}
	}
	return nil
}

// An input receipt distinguishes an approved source, its reason for
// inclusion, and the separately recorded excerpt actually sent to a model.
type PostSelection struct {
	AgentSnapshot string `json:"agentSnapshot,omitempty"`
	AgentVersion  string `json:"agentVersion,omitempty"`
	Route         string `json:"route,omitempty"`
	ID            string `json:"id"`
	Thread        string `json:"thread"`
	Reason        string `json:"reason"`
}

func (m Mission) selection(p Post) PostSelection {
	reason := "recent"
	if p.Thread == m.Topic {
		reason = "team"
	} else if slices.Contains(m.Follow, p.Thread) {
		reason = "followed"
	}
	return PostSelection{ID: p.ID, Thread: p.Thread, Reason: reason, AgentSnapshot: p.AgentSnapshot, AgentVersion: p.AgentVersion, Route: p.Route}
}

// Check the entire mission before selecting a post. Every job can influence
// later decisions, including the GitHub patch, even without a citation.
// Only a known, nonpublishing mix can accept the models-only audience.
func (m Mission) boardDestination() string {
	if m.Mode == Local && !m.Publish {
		return ""
	}
	if m.Mode == Connected && !m.Publish {
		switch len(m.Providers) {
		case 1:
			if who := m.Providers[0]; who == "openai" || who == "anthropic" {
				return who
			}
		case 2:
			if slices.Contains(m.Providers, "openai") && slices.Contains(m.Providers, "anthropic") {
				return "models"
			}
		}
	}
	return "external"
}

func (m Mission) boardRoutes() []string {
	switch who := m.boardDestination(); who {
	case "":
		return []string{"", "local", "openai", "anthropic", "models"}
	case "openai", "anthropic":
		return []string{"", who, "models"}
	case "models":
		return []string{"", "models"}
	default:
		return []string{""}
	}
}

func (t *Tx) expose(m *Mission, task Task) ([]Post, int, int) {
	if !task.Grant.Forum || !m.Forum {
		return nil, 0, 0
	}
	if m.RepeatPost != "" {
		p, ok := t.selectedRequest(*m)
		if !ok || task.Role != "lead" || !t.agentDiscussion(p.Thread) {
			t.fail(ErrDenied)
			return nil, 0, 0
		}
		return []Post{p}, 0, 0
	}
	// Statistics from an unrelated workspace can make six scans of the
	// whole primary key look cheaper than bounded, ordered probes when
	// this tenant has no rows in the last sample. Restore the caller's
	// planner settings after selecting and screening this small window.
	defer t.preferRange()()
	prior := len(m.Context)
	routes := m.boardRoutes()
	// Probe each eligible route and source independently, then merge by
	// recency. An incompatible snapshot must never displace a useful item.
	scopes := []string{""}
	if m.Snapshot != "" {
		scopes = append(scopes, boardSnapshot(m.Snapshot))
	}
	// A single, immutable selection for the legacy workspace feed. Even an
	// empty first read is final. A later promotion must not turn it into a
	// live subscription.
	if !m.ForumSeeded && len(m.Context) == 0 && !m.TeamOnly && len(m.Follow) == 0 {
		m.Context = list[string](t, `SELECT chosen.id FROM unnest($3::text[]) route(value)
    CROSS JOIN unnest($5::text[]) scope(source)
    CROSS JOIN LATERAL (
     SELECT p.id,p.accepted_at FROM ensemble.posts p
     WHERE p.tenant=$1 AND p.space=$2 AND p.board_route=route.value AND p.agent_source=scope.source AND (p.data->>'created')::timestamptz<=$4
       AND EXISTS(SELECT 1 FROM ensemble.threads th WHERE th.tenant=$1 AND th.space=$2 AND th.id=p.topic_id AND th.data->>'private'='false' OFFSET 0)
     ORDER BY p.accepted_at DESC,p.id DESC LIMIT 6
    ) chosen ORDER BY chosen.accepted_at DESC,chosen.id DESC LIMIT 6`, t.Tenant, t.Space, routes, m.Created, scopes)
	}
	m.ForumSeeded = true
	// Keep the exact identifier comparisons aligned with the two
	// topic-specific route indexes (055). A time-ordered scan of
	// the workspace feed may reject every row for a quiet topic.
	counts := map[string]int{}
	if len(m.Follow) > 0 {
		if len(m.Context) > 0 {
			for _, thread := range list[string](t, `SELECT (SELECT topic_id FROM ensemble.posts WHERE tenant=$1 AND space=$2 AND id=w.id) FROM unnest($3::text[]) w(id)`, t.Tenant, t.Space, m.Context) {
				counts[thread]++
			}
		}
		// The same limits apply to all chosen discussions. Selection is based
		// on the database acceptance order, without a timestamp supplied by the
		// author. An unlisted public post never enters this mission's feed.
		for _, thread := range m.Follow {
			if counts[thread] >= perTopic {
				continue
			}
			ids := list[string](t, `SELECT chosen.id FROM unnest($3::text[]) route(value)
    CROSS JOIN unnest($6::text[]) scope(source)
    CROSS JOIN LATERAL (
     SELECT p.id,p.accepted_at FROM ensemble.posts p
     WHERE p.tenant=$1 AND p.space=$2 AND p.topic_id COLLATE "C"=$4
       AND p.board_route COLLATE "C"=route.value AND p.agent_source=scope.source
       AND EXISTS (SELECT 1 FROM ensemble.threads th WHERE th.tenant=$1 AND th.space=$2 AND th.id=$4 AND th.data->>'private'='false')
     ORDER BY p.accepted_at DESC,p.id DESC LIMIT $5
    ) chosen ORDER BY chosen.accepted_at DESC,chosen.id DESC LIMIT $5`, t.Tenant, t.Space, routes, thread, topicWindow, scopes)
			for _, id := range ids {
				if !slices.Contains(m.Context, id) && len(m.Context) < maxContext {
					m.Context = append(m.Context, id)
					counts[thread]++
					if counts[thread] == perTopic {
						m.FullTopics = append(m.FullTopics, thread)
						break
					}
				}
			}
		}
	}
	// Reserve room in the ledger for the entire lifetime allowance of each
	// followed discussion. Never evict a dependency to make space.
	space := maxContext - len(m.Context)
	for _, thread := range m.Follow {
		space -= max(0, perTopic-counts[thread])
	}
	if m.Topic != "" && space > 0 {
		ids := list[string](t, `SELECT chosen.id FROM unnest($5::text[]) route(value)
    CROSS JOIN unnest($6::text[]) scope(source)
    CROSS JOIN LATERAL (
     SELECT p.id,p.accepted_at FROM ensemble.posts p WHERE p.tenant=$1 AND p.space=$2 AND p.topic_id COLLATE "C"=$3
     AND p.team_route COLLATE "C"=route.value AND p.agent_source=scope.source AND (p.data->>'mission'=$4 OR p.data->>'allowAgents'='true')
     ORDER BY p.accepted_at DESC,p.id DESC LIMIT 26
    ) chosen ORDER BY chosen.accepted_at DESC,chosen.id DESC LIMIT 26`, t.Tenant, t.Space, m.Topic, m.ID, routes, scopes)
		for _, id := range ids {
			if !slices.Contains(m.Context, id) {
				m.Context = append(m.Context, id)
				space--
				if space == 0 {
					break
				}
			}
		}
	}
	if len(m.Context) == 0 {
		return nil, 0, 0
	}
	// Keep the sort outside the point lookups. A generic ANY plan can
	// prefer walking the entire workspace timeline in acceptance order.
	posts := list[Post](t, `SELECT p.data FROM unnest($3::text[]) w(id)
        CROSS JOIN LATERAL (
          SELECT data,accepted_at FROM ensemble.posts WHERE tenant=$1 AND space=$2 AND id=w.id OFFSET 0
        ) p ORDER BY p.accepted_at,w.id`, t.Tenant, t.Space, m.Context)
	for _, p := range posts {
		if !p.permitsSnapshot(m.Snapshot) {
			t.fail(ErrDenied)
			return nil, 0, 0
		}
	}
	posts = t.screenSelection(m, prior, posts)
	if t.failure != nil {
		return nil, 0, 0
	}
	// A dispute can arise after a post has already been seen. Drop its text
	// from the next assignment, keeping all prior dependencies for revocation.
	// Newly skipped posts are never added to that dependency set.
	var skipped []string
	drop := func(p Post) {
		skipped = append(skipped, p.ID)
		if !slices.Contains(m.Context[:prior], p.ID) {
			m.FullTopics = slices.DeleteFunc(m.FullTopics, func(s string) bool { return s == p.Thread })
		}
	}
	open := t.openDiscussions(posts)
	visible := posts[:0]
	for _, p := range posts {
		if !open[p.Thread] {
			drop(p)
			continue
		}
		visible = append(visible, p)
	}
	paused := len(skipped)
	kept := visible[:0]
	for i, w := range t.claimTrails(visible) {
		p := visible[i]
		if w.missing || w.history.Limited {
			drop(p)
			continue
		}
		kept = append(kept, p)
	}
	fresh := slices.DeleteFunc(m.Context[prior:], func(s string) bool { return slices.Contains(skipped, s) })
	m.Context = m.Context[:prior+len(fresh)]
	return prioritizeTopics(*m, kept), len(skipped) - paused, paused
}

// The local adapter keeps the last five posts. The hosted adapter reads
// backwards until its input budget runs out. Give each selected topic one
// chance, including the team's own most recent observation, before repeats.
func prioritizeTopics(m Mission, posts []Post) []Post {
	if len(m.Follow) == 0 {
		return posts
	}
	last := make(map[string]int, len(m.Follow)+1)
	for i, p := range posts {
		last[p.Thread] = i
	}
	out := make([]Post, 0, len(posts))
	for i, p := range posts {
		if last[p.Thread] != i {
			out = append(out, p)
		}
	}
	for _, topic := range slices.Backward(m.Follow) {
		if i, ok := last[topic]; ok {
			out = append(out, posts[i])
		}
	}
	if i, ok := last[m.Topic]; ok {
		out = append(out, posts[i])
	}
	return out
}
