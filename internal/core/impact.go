package core

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// A post can cite another post in the same discussion, inherit a workspace
// agent's context, or be an approved release. Never traverse an inbound
// edge. Never enter an unrelated restricted discussion, even if an old link
// was misclassified. Deduplicate (post, arrival type) during traversal for
// the three cause counts. Collapse the result before joining to consumers.
// This avoids doing a second lookup for every node, including leaves.
const impactGraph = `WITH RECURSIVE reach(id,kind) AS (
  SELECT $3::text,NULL::text
  UNION SELECT l.child,l.kind FROM reach a CROSS JOIN LATERAL (
    SELECT child,kind FROM ensemble.post_links e WHERE e.tenant=$1 AND e.space=$2 AND e.source=a.id
    AND (e.topic=$4 OR EXISTS(SELECT 1 FROM ensemble.threads th WHERE th.tenant=$1 AND th.space=$2
      AND th.id=e.topic AND th.data->>'private'='false')) OFFSET 0
   ) l
 ), affected AS (SELECT DISTINCT id FROM reach), touched AS (
   SELECT a.id AS source,c.mission,c.revision FROM affected a CROSS JOIN LATERAL (
     SELECT mission,revision FROM ensemble.post_consumers WHERE tenant=$1 AND space=$2 AND source=a.id OFFSET 0
    ) c
 )`

// A recently analyzed hot source can make the planner estimate hundreds of
// children for every source, including every leaf. Keep this preference
// local to a single traversal. A failed SQL statement rolls back the setting.
func (t *Tx) traceGraph(tail string, dest any, args ...any) bool {
	var mode string
	changed := t.read(`SELECT set_config('enable_seqscan','off',true)
  WHERE current_setting('enable_seqscan')='on'`, &mode)
	ok := t.read(impactGraph+tail, dest, args...)
	if changed {
		t.exec("SET LOCAL enable_seqscan=on")
	}
	return ok
}

const ImpactPageSize = 12
const DeliveryPageSize = 24

// Only IDs of workspace missions and enumerated states are returned. The
// text of a post, release, provider request or artifact is never in this view.
type Impact struct {
	At        time.Time        `json:"at"`
	Held      bool             `json:"held"`
	Posts     int              `json:"posts"`
	Citations int              `json:"citations"`
	Contexts  int              `json:"contexts"`
	Releases  int              `json:"releases"`
	Missions  int              `json:"missions"`
	Revisions int              `json:"revisions"`
	Items     []ImpactRevision `json:"items"`
	Next      string           `json:"next,omitempty"`
}
type ImpactRevision struct {
	Mission   string        `json:"mission"`
	Revision  int           `json:"revision"`
	Current   int           `json:"current"`
	State     string        `json:"state"`
	Mode      string        `json:"mode"`
	Withheld  bool          `json:"withheld"`
	Causes    int           `json:"causes"`
	Decisions []ImpactCount `json:"decisions"`
	Effects   []ImpactCount `json:"effects"`
}
type ImpactCount struct {
	Kind  string `json:"kind"`
	State string `json:"state"`
	Count int    `json:"count"`
}

func (t *Tx) InspectImpact(id, after string) (Impact, error) {
	p, err := t.caseSource(id, "Trace impact of ")
	if err != nil {
		return Impact{}, err
	}
	var out Impact
	mission, rev := "", 0
	if after != "" {
		m, r, ok := strings.Cut(after, "/")
		n, e := strconv.Atoi(r)
		if !ok || !ValidID(m) || e != nil || n < 1 || n > 2147483647 || strconv.Itoa(n) != r {
			return out, ErrInvalid
		}
		mission, rev = m, n
	}
	// Page by distinct mission revision, not edge. Effects and decisions are
	// associated by revision, never presented as proof of causation.
	t.traceGraph(`, groups AS (
   SELECT mission,revision,count(*) AS causes FROM touched GROUP BY mission,revision
 ), selected AS (
   SELECT * FROM groups WHERE (mission,revision)>($5::text,$6::int)
    ORDER BY mission,revision LIMIT $7
 )
 SELECT jsonb_build_object(
   'posts',(SELECT count(*) FROM affected),
   'citations',(SELECT count(*) FROM reach WHERE kind='citation'),
   'contexts',(SELECT count(*) FROM reach WHERE kind='context'),
   'releases',(SELECT count(*) FROM reach WHERE kind='release'),
   'missions',(SELECT count(DISTINCT mission) FROM groups),
   'revisions',(SELECT count(*) FROM groups),
   'items',coalesce((SELECT jsonb_agg(jsonb_build_object(
      'mission',s.mission,'revision',s.revision,'causes',s.causes,
      'current',(m.data->>'revision')::int,'state',m.data->>'state','mode',m.data->>'mode',
      'withheld',s.revision<=coalesce((m.data->>'withheldThrough')::int,0),
      'decisions',coalesce((SELECT jsonb_agg(to_jsonb(d) ORDER BY d.kind,d.state) FROM (
        SELECT data->>'kind' AS kind,data->>'state' AS state,count(*) AS count
        FROM ensemble.decisions WHERE tenant=$1 AND space=$2 AND mission=s.mission AND (data->>'revision')::int=s.revision
        GROUP BY 1,2) d),'[]'::jsonb),
      'effects',coalesce((SELECT jsonb_agg(to_jsonb(e) ORDER BY e.kind,e.state) FROM (
        SELECT data->>'target' AS kind,data->>'state' AS state,count(*) AS count
        FROM ensemble.effects WHERE tenant=$1 AND space=$2 AND mission=s.mission AND (data->>'revision')::int=s.revision
        GROUP BY 1,2) e),'[]'::jsonb)
     ) ORDER BY s.mission,s.revision) FROM selected s
       JOIN ensemble.missions m ON m.tenant=$1 AND m.space=$2 AND m.id=s.mission),'[]'::jsonb)
 )`, &out, t.Tenant, t.Space, p.ID, p.Thread, mission, rev, ImpactPageSize+1)
	out.At = t.Now
	out.Held = p.Held
	if len(out.Items) > ImpactPageSize {
		out.Items = out.Items[:ImpactPageSize]
		last := out.Items[len(out.Items)-1]
		out.Next = last.Mission + "/" + strconv.Itoa(last.Revision)
	}
	t.record(Event{Kind: "incident.traced", Subject: id, Detail: fmt.Sprintf("Inspected %d of %d linked revisions", len(out.Items), out.Revisions), Private: true})
	return out, t.failure
}

type ImpactDelivery struct {
	Request  string    `json:"request,omitempty"`
	Usage    bool      `json:"usage"`
	Attempt  string    `json:"attempt"`
	At       time.Time `json:"at"`
	Role     string    `json:"role"`
	Link     string    `json:"link"`
	Provider string    `json:"provider"`
	Gate     bool      `json:"gate"`
	Cost     string    `json:"cost"`
	Charged  int64     `json:"charged"`
	Reserved int64     `json:"reserved"`
	Outputs  []string  `json:"outputs"`
}
type ImpactLedger struct {
	Requests       int `json:"requests"`
	SourceRequests int `json:"sourceRequests"`
	LinkedRequests int `json:"linkedRequests"`
	Usage          int `json:"usage"`
	Page[ImpactDelivery]
	At         time.Time `json:"at"`
	Total      int       `json:"total"`
	Direct     int       `json:"direct"`
	Descendant int       `json:"descendant"`
	Context    int       `json:"context"`
	Gates      int       `json:"gates"`
	Outputs    int       `json:"outputs"`
	Patches    int       `json:"patches"`
	Passed     int       `json:"passed"`
	Failed     int       `json:"failed"`
	Charged    int64     `json:"charged"`
	Reserved   int64     `json:"reserved"`
}

func (t *Tx) ImpactDeliveries(id, mission string, revision int, after string) (ImpactLedger, error) {
	var out ImpactLedger
	p, err := t.caseSource(id, "Trace deliveries of ")
	if err != nil {
		return out, err
	}
	if !ValidID(mission) || revision < 1 || revision > 2147483647 || after != "" && !ValidID(after) {
		return out, ErrInvalid
	}
	// Resolve every drill-down against the currently authorized graph. A
	// mission ID or page cursor is never evidence of authority.
	var sources []string
	if !t.traceGraph(` SELECT array_agg(source) FROM touched WHERE mission=$5 AND revision=$6 HAVING count(*)>0`,
		&sources, t.Tenant, t.Space, p.ID, p.Thread, mission, revision) {
		return out, ErrMissing
	}
	// A direct input was handed to an adapter. Providers may receive fewer
	// posts under their own input limits. A paid dispatch authorization still
	// says nothing about whether the provider accepted or used the request.
	// Stale estimates can turn an IN subquery into one complete linked
	// scan per artifact. Group the two streams by attempt once. Keep
	// every artifact for included attempts, including repeated kinds.
	// Limit the remaining receipt probes to one exact primary key each.
	t.read(`WITH linked AS (
   SELECT e.id,e.data->>'task' AS task,e.data->>'at' AS at,
     CASE WHEN e.data->'direct' ? $5 THEN 'direct'
          WHEN e.data->'direct' ?| $6 THEN 'descendant' ELSE 'context' END AS link,
     CASE split_part(e.data->>'provider','/',1) WHEN 'openai' THEN 'openai'
       WHEN 'anthropic' THEN 'anthropic' WHEN 'wasi' THEN 'wasi' WHEN 'local' THEN 'local'
       ELSE 'other' END AS provider
   FROM ensemble.exposures e WHERE e.tenant=$1 AND e.space=$2 AND e.for_mission=$3
    AND (e.for_revision=$4 OR (e.for_revision IS NULL AND EXISTS(
      SELECT 1 FROM ensemble.tasks x WHERE x.tenant=$1 AND x.space=$2 AND x.id=e.data->>'task' AND x.task_revision=$4)))
    AND e.data->'sources' ?| $6
 ), affected AS (
   SELECT l.*,s.attempt IS NOT NULL AS gate,c.data->>'state' AS cost,
     CASE WHEN req.id IS NULL THEN ''
          WHEN req.data->'forum' @> jsonb_build_array(jsonb_build_object('id',$5::text)) THEN 'direct'
          WHEN EXISTS(SELECT 1 FROM jsonb_array_elements(req.data->'forum') v WHERE v->>'id'=ANY($6::text[])) THEN 'descendant'
          ELSE 'absent' END AS request,
     req.id IS NOT NULL AND coalesce((c.data->>'input')::int,0)>0 AND c.data->>'state'='settled' AS usage,
     coalesce((c.data->>'charged')::bigint,0) AS charged,
     CASE WHEN c.data->>'state' IN ('held','unknown') THEN (c.data->>'reserved')::bigint ELSE 0 END AS reserved
   FROM linked l
   LEFT JOIN LATERAL (
     SELECT mission,data FROM ensemble.expenses WHERE tenant=$1 AND space=$2 AND id=l.id OFFSET 0
   ) c ON c.mission=$3
   LEFT JOIN LATERAL (
     SELECT attempt FROM ensemble.model_starts WHERE tenant=$1 AND space=$2 AND attempt=l.id OFFSET 0
   ) s ON true
   LEFT JOIN LATERAL (
     SELECT id,data FROM ensemble.model_requests WHERE tenant=$1 AND space=$2 AND id=l.id OFFSET 0
   ) req ON true
 ), facts AS (
   SELECT id AS attempt,true AS received,NULL::text AS kind,false AS passed FROM linked
   UNION ALL
   SELECT data->>'author',false,data->>'kind',coalesce((data->>'passed')::boolean,false)
   FROM ensemble.artifacts WHERE tenant=$1 AND space=$2 AND mission=$3 AND evidence_revision=$4
 ), outputs AS (
   SELECT attempt,kind,passed FROM (
     SELECT *,bool_or(received) OVER (PARTITION BY attempt) AS included FROM facts
   ) scored WHERE included AND NOT received
 ), selected AS (
   SELECT * FROM affected WHERE id>$7 ORDER BY id LIMIT $8
 )
 SELECT jsonb_build_object(
  'total',count(*),'direct',count(*) FILTER(WHERE link='direct'),
  'descendant',count(*) FILTER(WHERE link='descendant'),'context',count(*) FILTER(WHERE link='context'),
  'requests',count(*) FILTER(WHERE request<>''),'sourceRequests',count(*) FILTER(WHERE request='direct'),
  'linkedRequests',count(*) FILTER(WHERE request='descendant'),'usage',count(*) FILTER(WHERE usage),
  'gates',count(*) FILTER(WHERE gate),'charged',coalesce(sum(charged),0),'reserved',coalesce(sum(reserved),0),
  'outputs',(SELECT count(*) FROM outputs),'patches',(SELECT count(*) FROM outputs WHERE kind='patch'),
  'passed',(SELECT count(*) FROM outputs WHERE kind='verdict' AND passed),
  'failed',(SELECT count(*) FROM outputs WHERE kind='verdict' AND NOT passed),
  'items',coalesce((SELECT jsonb_agg(jsonb_build_object(
     'attempt',s.id,'at',s.at,'role',x.data->>'role','link',s.link,'provider',s.provider,
     'request',s.request,'usage',s.usage,'gate',s.gate,'cost',s.cost,'charged',s.charged,'reserved',s.reserved,
     'outputs',coalesce((SELECT jsonb_agg(o.kind ORDER BY o.kind) FROM outputs o WHERE o.attempt=s.id),'[]'::jsonb)
   ) ORDER BY s.id) FROM selected s JOIN ensemble.tasks x ON x.tenant=$1 AND x.space=$2 AND x.id=s.task AND x.mission=$3),'[]'::jsonb)
 ) FROM affected`, &out, t.Tenant, t.Space, mission, revision, p.ID, sources, after, DeliveryPageSize+1)
	out.At = t.Now
	out.Page = page(out.Items, DeliveryPageSize, revision, func(d ImpactDelivery) string { return d.Attempt })
	t.record(Event{Kind: "incident.deliveries", Subject: id, Detail: fmt.Sprintf("Inspected %d inputs for %s revision %d", len(out.Items), mission, revision), Private: true})
	return out, t.failure
}
