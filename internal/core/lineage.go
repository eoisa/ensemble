package core

import (
	"slices"
	"strconv"
	"strings"

	"github.com/eoisa/ensemble/internal/project"
)

// Delivery is built by the runtime. An individual permission can never be
// substituted for permission to disclose to the whole workspace.
type delivery struct {
	Snapshot  string
	Recipient string
	Provider  string
	Workspace bool
	Mission   string
	Topic     string
}

// eligible re-evaluates the complete source set. Citations are presentation
// metadata, never evidence of everything a context has seen.
func (t *Tx) eligible(ids []string, to delivery) bool {
	if !to.Workspace {
		if _, ok := t.member(to.Recipient); !ok {
			return false
		}
	}
	if len(ids) == 0 {
		return true
	}
	var result struct {
		Total  int      `json:"total"`
		Legacy []string `json:"legacy"`
	}
	// Keep authorization a bounded probe per source and thread, even with
	// a generic plan and no statistics for this customer. COUNT DISTINCT
	// rejects duplicate IDs instead of giving each duplicate a vote.
	t.read(`SELECT jsonb_build_object('total',count(DISTINCT p.id),
    'legacy',jsonb_agg(p.id) FILTER(WHERE $2 AND (p.data->>'screenVersion') IS DISTINCT FROM $9))
  FROM unnest($1::text[]) wanted(id)
  CROSS JOIN LATERAL (
     SELECT id,topic_id,data,agent_source FROM ensemble.posts
       WHERE tenant=$7 AND space=$8 AND id=wanted.id OFFSET 0
  ) p CROSS JOIN LATERAL (
     SELECT data FROM ensemble.threads
       WHERE tenant=$7 AND space=$8 AND id=p.topic_id OFFSET 0
  ) th
  WHERE p.data->>'held'='false'
   AND (NOT $2 OR NOT p.data?'screening')
   AND (NOT $2 OR p.agent_source='' OR p.agent_source=$10)
   AND (th.data->>'private'='false' OR (NOT $2 AND th.data->'members' ? $3))
   AND (NOT $2 OR p.data->>'allowAgents'='true' OR
        ($4<>'' AND p.data->>'mission'=$4 AND p.topic_id=$5))
   AND ($6='' OR p.data->>'route'=$6 OR
        (th.data->>'private'='false' AND (coalesce(p.data->>'route','')='' OR
            (p.data->>'route'='models' AND $6 IN ('openai','anthropic')))))`,
		&result, ids, to.Workspace, to.Recipient, to.Mission, to.Topic, to.Provider, t.Tenant, t.Space, strconv.Itoa(boardScreenVersion), boardSnapshot(to.Snapshot))
	if t.failure != nil || result.Total != len(ids) {
		return false
	}
	return len(t.historicalSignals(result.Legacy)) == 0 && t.failure == nil
}

// A route restriction narrows downstream machine use. All mission material
// remains workspace visible. No private discussion may enter a worker prompt.
func intersect(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" || a == b {
		return a
	}
	if a == "models" && (b == "openai" || b == "anthropic") {
		return b
	}
	if b == "models" && (a == "openai" || a == "anthropic") {
		return a
	}
	return "local"
}
func (t *Tx) sourcesClear(m Mission) bool {
	if !t.deliveryCurrent(m) {
		return false
	}
	if len(m.Context) == 0 {
		return true
	}
	return t.eligible(m.Context, delivery{Workspace: true, Snapshot: m.Snapshot, Mission: m.ID, Topic: m.Topic, Provider: m.boardDestination()})
}

// Version 2 commits to the source map by its own canonical digest. The
// runtime can hash an immutable database snapshot once per admission batch.
// Every worker return still hashes the actual map independently.
func (j Job) digestWith(files string) string {
	j.Snapshot.Files = nil
	return fingerprint(struct {
		Version int
		Files   string
		Job     Job
	}{2, files, j})
}
func (j Job) digest() string { return j.digestWith(j.Snapshot.Hash()) }

// A copied payload, even an exact copy of a live attempt, cannot be
// dispatched, renewed or settled by a different execution process. An
// expired worker is replaced by a new lease with a new input record.
func (t *Tx) issued(e Exposure, j Job, digest string) bool {
	if e.Executor == "" || e.Executor != t.executor || e.PoolTag == "" || e.PoolTag != t.poolTag {
		return false
	}
	if e.Target != j.Task.Grant.Target || e.Attempt != j.Task.Attempt || e.Task != j.Task.ID || e.Mission != j.Mission.ID ||
		e.Revision != j.Mission.Revision || e.Provider != j.Task.Provider {
		return false
	}
	switch e.InputVersion {
	case 0:
		return e.InputDigest == fingerprint(j)
	case 2:
		return e.InputDigest == digest
	default:
		return false
	}
}

func (t *Tx) inputs(j Job, files string) Exposure {
	x, m := j.Task, j.Mission
	e := Exposure{Target: x.Grant.Target, Executor: t.executor, PoolTag: t.poolTag, PathPolicy: project.PathPolicy, Pack: x.Pack, ID: x.Attempt, Task: x.ID, Attempt: x.Attempt, Mission: m.ID, Revision: m.Revision, Sources: slices.Clone(m.Context),
		Provider: x.Provider, Snapshot: files, InputVersion: 2, InputDigest: j.digestWith(files), At: t.Now}
	e.FirstObservation = x.FirstObservation(m)
	e.Prerequisites = slices.Clone(x.Needs)
	for _, a := range j.Artifacts {
		e.Artifacts = append(e.Artifacts, a.ID)
	}
	for _, r := range x.Reads {
		e.Reads = append(e.Reads, r.ReadReceipt)
		if r.Artifact != "" && !slices.Contains(e.Artifacts, r.Artifact) {
			e.Artifacts = append(e.Artifacts, r.Artifact)
		}
	}
	for _, c := range j.Children {
		e.Children = append(e.Children, c.ID)
	}
	for _, msg := range j.Messages {
		e.Messages = append(e.Messages, msg.ID)
	}
	for _, p := range j.Posts {
		e.Direct = append(e.Direct, p.ID)
		e.ForumInputs = append(e.ForumInputs, m.selection(p))
	}
	for _, v := range x.History {
		e.History = append(e.History, Digest([]byte(v)))
	}
	return e
}

// Match the issued payload as well as the live grant. Changes to a candidate,
// a source, a tool result or a worker identity invalidate the attempt.
func (t *Tx) inputMatch(j Job, digest string) bool {
	var e Exposure
	if !t.get("exposures", j.Task.Attempt, &e) || !t.issued(e, j, digest) {
		return false
	}
	return t.allows(e, j)
}
func (t *Tx) allows(e Exposure, j Job) bool {
	if j.Mission.RepeatPost != "" && j.Task.Role == "lead" {
		if _, ok := t.selectedRequest(j.Mission); !ok {
			return false
		}
	}
	if _, ok := t.repeatSource(j.Mission, j.Task); !ok {
		return false
	}
	if e.PathPolicy != project.PathPolicy && !j.Snapshot.AllowedPaths() {
		return false
	}
	provider, _, _ := strings.Cut(e.Provider, "/")
	if j.Mission.Mode == Local || provider == "wasi" || provider == "local" {
		provider = ""
	}
	return t.eligible(e.Sources, delivery{Workspace: true, Snapshot: j.Mission.Snapshot, Provider: provider, Mission: e.Mission, Topic: j.Mission.Topic})
}

func (t *Tx) Inputs(id string) (Exposure, error) {
	if !t.Actor.Security() {
		return Exposure{}, ErrDenied
	}
	var e Exposure
	if !t.get("exposures", id, &e) {
		return Exposure{}, ErrMissing
	}
	m, err := t.Mission(e.Mission)
	if err != nil || m.Withheld >= e.Revision || !t.sourcesClear(m) {
		return Exposure{}, ErrMissing
	}
	var request ModelRequest
	if t.get("model_requests", id, &request) {
		e.Request = &request
	}
	return e, t.failure
}
