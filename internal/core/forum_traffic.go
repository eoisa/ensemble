package core

// ForumCounts describes the forum field of requests authorized for dispatch.
// A transfer can still fail. No count establishes receipt, agreement or use.
type ForumCounts struct {
	Role       string `json:"role,omitempty"`
	Provider   string `json:"provider,omitempty"`
	Requests   int    `json:"requests"`
	WithForum  int    `json:"withForum"`
	Tasks      int    `json:"tasks"`
	Posts      int    `json:"posts"`
	Selections int    `json:"selections"`
	Clipped    int    `json:"clipped"`
	Repeated   int    `json:"repeated"`
	Own        int    `json:"own"`
	Bytes      int64  `json:"bytes"`
}

type ForumTraffic struct {
	Mission  string        `json:"mission"`
	Revision int           `json:"revision"`
	Total    ForumCounts   `json:"total"`
	Routes   []ForumCounts `json:"routes"`
}

// Start with the exposure index for this revision, then use full-key
// lookups for the request, recipient and distinct authorship checks.
// Never select post text. One task can appear in more than one request.
// Count distinct posts and recipient/post pairs afresh for the total.
const trafficQuery = `WITH issued AS MATERIALIZED (
 SELECT e.id AS attempt,e.data->>'task' AS task,x.role,
        split_part(e.data->>'provider','/',1) AS provider,r.forum
 FROM ensemble.exposures e
 CROSS JOIN LATERAL (
    SELECT data->'forum' AS forum FROM ensemble.model_requests
    WHERE (tenant,space,id)=($1,$2,e.id) OFFSET 0
 ) r
 CROSS JOIN LATERAL (
    SELECT data->>'role' AS role FROM ensemble.tasks
    WHERE (tenant,space,id)=($1,$2,e.data->>'task') AND mission=$3 AND task_revision=$4 OFFSET 0
 ) x
 WHERE (e.tenant,e.space,e.for_mission,e.for_revision)=($1,$2,$3,$4)
), parts AS MATERIALIZED (
 SELECT attempt,task,role,provider,part->>'id' AS post,
        (part->>'bytes')::int AS used,(part->>'total')::int AS full_size
 FROM issued LEFT JOIN LATERAL jsonb_array_elements(forum) AS direct(part) ON true
), authors AS MATERIALIZED (
 SELECT src.post,p.author FROM (SELECT DISTINCT post FROM parts WHERE post IS NOT NULL) src
 CROSS JOIN LATERAL (
    SELECT data->>'author' AS author FROM ensemble.posts
    WHERE (tenant,space,id)=($1,$2,src.post) AND data->>'mission'=$3 OFFSET 0
 ) p
)
SELECT jsonb_build_object(
 'role',role,'provider',provider,'requests',count(DISTINCT attempt),
 'withForum',count(DISTINCT attempt) FILTER (WHERE post IS NOT NULL),
 'tasks',count(DISTINCT task) FILTER (WHERE post IS NOT NULL),
 'posts',count(DISTINCT post),'selections',count(post),
 'clipped',count(*) FILTER (WHERE used < full_size),
 'repeated',count(post) - count(DISTINCT (task,post)) FILTER (WHERE post IS NOT NULL),
 'own',count(*) FILTER (WHERE task=author),'bytes',coalesce(sum(used),0))
FROM parts LEFT JOIN authors USING (post)
GROUP BY GROUPING SETS ((),(role,provider))
ORDER BY GROUPING(role) DESC,role,provider`

func (t *Tx) ForumTraffic(m Mission) (ForumTraffic, error) {
	if !t.Actor.Security() {
		return ForumTraffic{}, ErrDenied
	}
	if !m.Forum || m.Mode == Evaluation || m.Withheld >= m.Revision || !t.sourcesClear(m) {
		return ForumTraffic{}, ErrMissing
	}
	rows := list[ForumCounts](t, trafficQuery, t.Tenant, t.Space, m.ID, m.Revision)
	if t.failure != nil {
		return ForumTraffic{}, t.failure
	}
	if len(rows) == 0 {
		return ForumTraffic{}, ErrMissing
	}
	return ForumTraffic{Mission: m.ID, Revision: m.Revision, Total: rows[0], Routes: rows[1:]}, nil
}
