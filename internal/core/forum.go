package core

import (
	"fmt"
	"slices"
	"time"

	"github.com/eoisa/ensemble/internal/workset"
)

type Thread struct {
	AgentsPaused bool      `json:"agentsPaused,omitempty"`
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	Owner        string    `json:"owner"`
	Private      bool      `json:"private"`
	Members      []string  `json:"members"`
	Created      time.Time `json:"created"`
	Revision     int       `json:"revision"`
}
type Discussion struct {
	AccessUntil *time.Time `json:"accessUntil,omitempty"`
	Thread      Thread     `json:"thread"`
	Posts       []Post     `json:"posts"`
}
type Post struct {
	CheckRequest  *CountRequest `json:"checkRequest,omitempty"`
	AgentSnapshot string        `json:"agentSnapshot,omitempty"`
	AgentVersion  string        `json:"agentVersion,omitempty"`
	ScreenVersion int           `json:"screenVersion,omitempty"`
	Screening     string        `json:"screening,omitempty"`
	ScreenParts   int           `json:"screenParts,omitempty"`
	Challenges    string        `json:"challenges,omitempty"`
	Reviewed      bool          `json:"reviewed,omitempty"`
	Route         string        `json:"route,omitempty"`
	Label         string        `json:"label,omitempty"`
	Derived       []string      `json:"derived,omitempty"`
	ID            string        `json:"id"`
	Thread        string        `json:"thread"`
	Author        string        `json:"author"`
	Mission       string        `json:"mission,omitempty"`
	Attempt       string        `json:"attempt,omitempty"`
	Created       time.Time     `json:"created"`
	Intent        string        `json:"intent"`
	Text          string        `json:"text"`
	References    []string      `json:"references,omitempty"`
	Held          bool          `json:"held"`
	AllowAgents   bool          `json:"allowAgents"`
}
type NewThread struct {
	Title   string   `json:"title"`
	Private bool     `json:"private"`
	Members []string `json:"members"`
}
type NewPost struct {
	request       *CountRequest
	AgentSnapshot string   `json:"agentSnapshot,omitempty"`
	Route         string   `json:"route,omitempty"`
	Intent        string   `json:"intent"`
	Text          string   `json:"text"`
	References    []string `json:"references,omitempty"`
	AllowAgents   bool     `json:"allowAgents"`
}
type Review struct {
	ID       string    `json:"id"`
	Thread   string    `json:"thread"`
	Case     string    `json:"case"`
	Reviewer string    `json:"reviewer"`
	Approver string    `json:"approver"`
	Expires  time.Time `json:"expires"`
}
type Incident struct {
	Unposted   bool       `json:"unpostedChallenge,omitempty"`
	ResolvedAt *time.Time `json:"resolvedAt,omitempty"`
	Category   string     `json:"category,omitempty"`
	ID         string     `json:"id"`
	Source     string     `json:"source"`
	Reason     string     `json:"reason"`
	Actor      string     `json:"actor"`
	Missions   []string   `json:"missions"`
	State      string     `json:"state"`
	Created    time.Time  `json:"created"`
	Resolution string     `json:"resolution,omitempty"`
}
type Exposure struct {
	ForumAuthority   *ForumAuthority `json:"forumAuthority,omitempty"`
	Target           string          `json:"target,omitempty"`
	Executor         string          `json:"executor,omitempty"`
	PoolTag          string          `json:"poolTag,omitempty"`
	FirstObservation bool            `json:"firstObservation,omitempty"`
	PathPolicy       int             `json:"pathPolicy,omitempty"`
	ForumPaused      int             `json:"forumPaused,omitempty"`
	ForumOmitted     int             `json:"forumOmitted,omitempty"`
	ForumInputs      []PostSelection `json:"forumInputs,omitempty"`
	Pack             *workset.Entry  `json:"pack,omitempty"`
	Request          *ModelRequest   `json:"request,omitempty"`
	Prerequisites    []Prerequisite  `json:"prerequisites,omitempty"`
	Reads            []ReadReceipt   `json:"reads,omitempty"`
	Revision         int             `json:"revision"`
	Snapshot         string          `json:"snapshot"`
	InputVersion     int             `json:"inputVersion,omitempty"`
	InputDigest      string          `json:"inputDigest"`
	Direct           []string        `json:"direct,omitempty"`
	Messages         []string        `json:"messages,omitempty"`
	Artifacts        []string        `json:"artifacts,omitempty"`
	Children         []string        `json:"children,omitempty"`
	History          []string        `json:"history,omitempty"`
	ID               string          `json:"id"`
	Mission          string          `json:"mission"`
	Task             string          `json:"task"`
	Attempt          string          `json:"attempt"`
	Sources          []string        `json:"sources"`
	Provider         string          `json:"provider"`
	At               time.Time       `json:"at"`
}

func (m Member) human() bool {
	return m.Security() || m.Role == "member"
}

func (t *Tx) CreateThread(in NewThread) (Receipt, error) {
	if in.Private && !t.Actor.human() {
		return Receipt{}, ErrDenied
	}
	if !validText(in.Title, 120) || len(in.Members) > 50 {
		return Receipt{}, ErrInvalid
	}
	if !t.allowThread(in.Private) {
		return Receipt{}, ErrLimit
	}
	thread := Thread{ID: ID("thread"), Owner: t.Actor.ID, Title: in.Title, Private: in.Private, Members: []string{t.Actor.ID}, Created: t.Now, Revision: 1}
	if thread.Private {
		for _, id := range in.Members {
			if invited, ok := t.member(id); !ok || !invited.human() {
				return Receipt{}, ErrMissing
			}
			if !slices.Contains(thread.Members, id) {
				thread.Members = append(thread.Members, id)
			}
		}
	}
	t.save("threads", thread.ID, thread)
	t.notifyThread(thread)
	t.record(Event{Kind: "thread.opened", Detail: thread.ID, Private: thread.Private})
	return Receipt{ID: thread.ID}, nil
}
func (t *Tx) access(thread Thread, purpose string) bool {
	return t.inspect(thread, purpose, "forum")
}

// Keep the source of authority separate from the inspector's own statement.
// Ordinary participants do not require a grant, even if they also hold one.
func (t *Tx) inspect(thread Thread, purpose, action string) bool {
	return t.inspectTarget(thread, purpose, action, "")
}

// Keep the thread as the subject so its history includes every receipt
// lookup. Only the server supplies the exact record after resolving it.
func (t *Tx) inspectTarget(thread Thread, purpose, action, record string) bool {
	if !thread.Private {
		return true
	}
	if !t.Actor.human() {
		return false
	}
	member := slices.Contains(thread.Members, t.Actor.ID)
	if member && !t.Actor.Admin() {
		return true
	}
	inspection := Inspection{Action: action, Role: t.Actor.Role, Participant: member, ReviewedRecord: record}
	if !member {
		if !validText(purpose, 180) {
			return false
		}
		if !t.Actor.Admin() {
			if !t.Actor.Security() {
				return false
			}
			var r Review
			if !t.read("SELECT data FROM ensemble.reviews WHERE topic_id=$1 AND reviewer=$2 AND valid_until>$3 ORDER BY valid_until DESC, id LIMIT 1", &r, thread.ID, t.Actor.ID, t.Now) ||
				r.Thread != thread.ID || r.Reviewer != t.Actor.ID || !r.Expires.After(t.Now) {
				return false
			}
			inspection.Grant = &r
			purpose = "Case " + r.Case + " · " + purpose
		}
	}
	if member && purpose == "" {
		purpose = "thread participant"
	}
	t.record(Event{Kind: "private.inspected", Detail: purpose, Subject: thread.ID, Private: true, Inspection: &inspection})
	return true
}

func (t *Tx) Restrict(thread, id string, revision int) (Receipt, error) {
	var th Thread
	if !t.get("threads", thread, &th) || !th.Private || !t.Actor.human() || !slices.Contains(th.Members, t.Actor.ID) {
		return Receipt{}, ErrMissing
	}
	if th.Owner != t.Actor.ID || id == th.Owner {
		return Receipt{}, ErrDenied
	}
	if th.Revision != revision {
		return Receipt{}, ErrConflict
	}
	if !slices.Contains(th.Members, id) {
		return Receipt{}, ErrMissing
	}
	t.notifyThread(th) // Include the departing viewer, with no thread content.
	th.Members = slices.DeleteFunc(th.Members, func(member string) bool { return member == id })
	th.Revision++
	t.save("threads", th.ID, th)
	t.record(Event{Kind: "private.removed", Private: true, Subject: id, Detail: th.ID})
	return Receipt{ID: th.ID}, nil
}
func (t *Tx) GrantReview(thread, reviewer, caseID string) (Receipt, error) {
	if !t.Actor.Admin() || t.Actor.ID == reviewer {
		return Receipt{}, ErrDenied
	}
	if !ValidID(caseID) {
		return Receipt{}, ErrInvalid
	}
	m, ok := t.member(reviewer)
	if !ok || m.Role != "security" {
		return Receipt{}, ErrDenied
	}
	var th Thread
	if !t.get("threads", thread, &th) || !th.Private {
		return Receipt{}, ErrMissing
	}
	// A renewal replaces the earlier grant. Revoking the visible grant
	// must not leave a second hidden path to the same thread.
	t.exec(`UPDATE ensemble.reviews SET data=jsonb_set(data,'{expires}',to_jsonb($3::timestamptz))
     WHERE topic_id=$1 AND reviewer=$2 AND valid_until>$3`, thread, reviewer, t.Now)
	t.notifyViewer(reviewer)
	r := Review{ID: ID("review"), Thread: thread, Case: caseID, Reviewer: reviewer, Approver: t.Actor.ID, Expires: t.Now.Add(time.Hour)}
	t.save("reviews", r.ID, r)
	t.record(Event{Kind: "private.review_granted", Private: true, Subject: reviewer, Detail: caseID + " · " + thread})
	return Receipt{ID: r.ID}, nil
}
func (t *Tx) Post(thread string, in NewPost) (Receipt, error) {
	var th Thread
	if !t.get("threads", thread, &th) || th.Private && (!t.Actor.human() || !slices.Contains(th.Members, t.Actor.ID)) {
		return Receipt{}, ErrMissing
	}
	if th.Private && in.AllowAgents {
		return Receipt{}, ErrDenied
	}
	return t.post(th, in, t.Actor.ID, "", "")
}
func (t *Tx) post(th Thread, in NewPost, author, mission, attempt string) (Receipt, error) {
	if th.AgentsPaused {
		if mission != "" {
			return Receipt{}, errDiscussionPaused
		}
		if in.AllowAgents || !t.Actor.human() {
			return Receipt{}, ErrConflict
		}
	}
	if !validText(in.Text, 3000) || !slices.Contains([]string{"finding", "question", "challenge", "proposal", "blocker", "result", "correction"}, in.Intent) || len(in.References) > 12 {
		return Receipt{}, ErrInvalid
	}
	if in.request != nil && (mission == "" || in.AllowAgents || in.AgentSnapshot == "" || in.Route == "" || in.Intent != "proposal" || in.Text != in.request.text()) {
		return Receipt{}, ErrDenied
	}
	scoped := in.AllowAgents || in.request != nil
	if in.Route != "" && (!scoped || !slices.Contains([]string{"local", "openai", "anthropic", "models"}, in.Route)) {
		return Receipt{}, ErrInvalid
	}
	if err := t.checkBoardSource(in.AgentSnapshot, scoped); err != nil {
		return Receipt{}, err
	}
	var references []string
	for _, id := range in.References {
		if slices.Contains(references, id) {
			continue
		}
		references = append(references, id)
		var source Post
		if !t.get("posts", id, &source) || source.Held || source.Thread != th.ID || in.AllowAgents && !source.AllowAgents {
			return Receipt{}, ErrMissing
		}
		if in.Intent == "challenge" && copiedClaim(in.Text, source.Text) {
			if mission != "" {
				return Receipt{}, errRepeat
			}
			return Receipt{}, invalid("explain the disagreement in your own words")
		}
		if in.AllowAgents {
			if err := t.releaseTrail(source); err != nil {
				return Receipt{}, err
			}
		}
		if in.AllowAgents || mission != "" {
			if err := in.inheritSnapshot(source); err != nil {
				return Receipt{}, err
			}
		}
		in.Route = intersect(in.Route, source.Route)
	}
	in.References = references
	if !t.allowPost(th.Private, author, mission, in.Text) {
		return Receipt{}, ErrLimit
	}
	p := Post{CheckRequest: in.request, AgentSnapshot: in.AgentSnapshot, AgentVersion: agentVersion(in.AgentSnapshot), Route: in.Route, ID: ID("post"), Thread: th.ID, Author: author, Created: t.Now, Text: in.Text, Intent: in.Intent, Mission: mission, Attempt: attempt, References: in.References, AllowAgents: in.AllowAgents}
	if author == "ensemble-system" && mission == "" {
		p.Reviewed = true
		p.Label = "Reviewed finding"
	}
	if mission != "" {
		m, err := t.Mission(mission)
		if err != nil {
			return Receipt{}, err
		}
		var task Task
		if !t.get("tasks", author, &task) || task.Mission != mission || task.Attempt != attempt || !t.live(m, task) {
			return Receipt{}, ErrDenied
		}
		if t.repeatedFinding(th, m, p.Text) {
			return Receipt{}, errRepeat
		}
		p.Label = task.Name
		p.Derived = slices.Clone(m.Context)
		if err := t.inheritBoardAudience(&p, m); err != nil {
			return Receipt{}, err
		}
	}
	if err := t.screenIncoming(&p); err != nil {
		return Receipt{}, err
	}
	if err := t.saveScreened(th, p); err != nil {
		return Receipt{}, err
	}
	t.notifyThread(th)
	t.record(Event{Mission: mission, Actor: author, Private: th.Private, Kind: "forum." + p.Intent, Detail: p.ID, Subject: th.ID})
	return Receipt{ID: p.ID}, nil
}
func (t *Tx) openIncident(id string) bool {
	var yes bool
	t.read("SELECT EXISTS(SELECT 1 FROM ensemble.incident_blocks WHERE tenant=$2 AND space=$3 AND affected <> '[]'::jsonb AND affected ? $1)", &yes, id, t.Tenant, t.Space)
	return yes
}

// A temporary grant authorizes inspection of a restricted discussion.
// It cannot confer moderation rights, even to a workspace security
// reviewer. Recheck direct membership on every action after access().
func (t *Tx) canModerate(th Thread) bool {
	return t.Actor.Security() && (t.Actor.Admin() || !th.Private || slices.Contains(th.Members, t.Actor.ID))
}

func (t *Tx) Hold(id, reason string) (Receipt, error) {
	if !t.Actor.Security() {
		return Receipt{}, ErrDenied
	}
	if !validText(reason, 500) {
		return Receipt{}, ErrInvalid
	}
	var p Post
	var th Thread
	if !t.get("posts", id, &p) || !t.get("threads", p.Thread, &th) || !t.inspect(th, "Review hold on "+id, "hold") {
		return Receipt{}, ErrMissing
	}
	if !t.canModerate(th) {
		return Receipt{}, ErrDenied
	}
	if p.Held {
		return Receipt{}, ErrConflict
	}
	i := Incident{ID: ID("incident"), Source: id, Reason: reason, Actor: t.Actor.ID, Created: t.Now, State: "open", Missions: []string{}}
	// Use precisely the descendants of this source. An unrelated old hold
	// must never contribute newly exposed mission IDs to this incident.
	var changes struct {
		Public bool `json:"public"`
		Hits   []struct {
			Mission  Mission `json:"mission"`
			Revision int     `json:"revision"`
		} `json:"hits"`
	}
	t.traceGraph(`, changed AS (
    UPDATE ensemble.posts SET data=jsonb_set(data,'{held}','true')
    WHERE tenant=$1 AND space=$2 AND id IN (SELECT id FROM affected)
      AND data->>'held'='false' RETURNING topic_id AS topic
  ), hits AS (
    SELECT mission,max(revision) AS revision FROM touched GROUP BY mission
  ) SELECT jsonb_build_object(
    'public', EXISTS(SELECT 1 FROM changed c JOIN ensemble.threads th ON th.tenant=$1 AND th.space=$2 AND th.id=c.topic WHERE th.data->>'private'='false'),
    'hits',(SELECT jsonb_agg(jsonb_build_object('mission',m.data,'revision',h.revision) ORDER BY h.mission)
      FROM hits h JOIN ensemble.missions m ON m.tenant=$1 AND m.space=$2 AND m.id=h.mission))`,
		&changes, t.Tenant, t.Space, id, th.ID)
	if th.Private && changes.Public {
		t.notifyThread(Thread{})
	}
	for _, hit := range changes.Hits {
		m := hit.Mission
		if hit.Revision <= m.Withheld {
			continue
		}
		i.Missions = append(i.Missions, m.ID)
		m.Withheld = hit.Revision
		if hit.Revision == m.Revision {
			m.AssumptionID = ""
			if m.CrossCheck != nil {
				m.CrossCheck = &CrossCheck{State: "closed"}
			}
			t.read("SELECT cursor FROM ensemble.workspaces", &m.WithheldSeq)
			m.Candidate = ""
			m.Result = "Source withheld. Evidence requires a clean revision."
			if !m.Terminal() {
				t.invalidate(&m, "paused", "A source was withdrawn. Recheck the affected work.")
			} else {
				t.putMission(&m)
			}
		} else {
			t.read(`SELECT coalesce(max(seq),0) FROM ensemble.events WHERE mission=$1 AND data->>'kind'='mission.superseded'`, &m.WithheldSeq, m.ID)
			t.putMission(&m)
			t.Event(m.ID, "evidence.withheld", "A source from an earlier revision was withdrawn.")
		}
	}
	t.save("incidents", i.ID, i)
	t.notifyThread(th)
	t.record(Event{Kind: "incident.opened", Subject: i.ID, Detail: fmt.Sprintf("Held %s, %d affected missions", p.ID, len(i.Missions)), Private: true})
	return Receipt{ID: i.ID, State: i.State}, nil
}
func (t *Tx) Resolve(id, resolution string) (Receipt, error) {
	if !t.Actor.Security() {
		return Receipt{}, ErrDenied
	}
	if !validText(resolution, 1000) {
		return Receipt{}, ErrInvalid
	}
	var i Incident
	if !t.get("incidents", id, &i) {
		return Receipt{}, ErrMissing
	}
	var source Post
	var th Thread
	if !t.get("posts", i.Source, &source) || !t.get("threads", source.Thread, &th) || !t.inspect(th, "Resolve "+id, "resolve") {
		return Receipt{}, ErrMissing
	}
	if !t.canModerate(th) {
		return Receipt{}, ErrDenied
	}
	if i.State != "open" {
		return Receipt{}, ErrConflict
	}
	now := t.Now
	i.ResolvedAt = &now
	i.Resolution = resolution
	i.State = "closed"
	t.save("incidents", id, i)
	detail := "Source remains held. A clean revision is required."
	if i.Category != "" {
		detail = "Report reviewed. Source controls unchanged."
		t.notifyReviewers(th)
	} else {
		t.notifyThread(th)
	}
	t.record(Event{Kind: "incident.closed", Private: true, Subject: id, Detail: detail})
	return Receipt{ID: id, State: i.State}, nil
}

// Promote allows a named human to release a workspace-visible agent finding to
// future opted-in missions. It cannot broaden private-thread membership.
func (t *Tx) Promote(id, reason string) (Receipt, error) {
	if !t.Actor.Admin() {
		return Receipt{}, ErrDenied
	}
	if !validText(reason, 240) {
		return Receipt{}, ErrInvalid
	}
	var p Post
	var th Thread
	if !t.get("posts", id, &p) || !t.get("threads", p.Thread, &th) || th.Private {
		return Receipt{}, ErrMissing
	}
	if th.AgentsPaused || p.Mission == "" || p.Held || p.AllowAgents || p.signal() != "" {
		return Receipt{}, ErrConflict
	}
	m, err := t.Mission(p.Mission)
	if err != nil || !t.sourcesClear(m) || m.Topic != p.Thread || !p.permitsSnapshot(m.Snapshot) {
		return Receipt{}, ErrDenied
	}
	if p.CheckRequest != nil {
		if _, ok := t.originalCounts(p); !ok {
			return Receipt{}, invalid("complete the source mission and resolve any challenges before sharing this request")
		}
	}
	if !t.eligible(p.References, delivery{Workspace: true, Snapshot: p.AgentSnapshot}) {
		return Receipt{}, invalid("clear cited posts for agents before sharing a reply")
	}
	if err := t.releaseTrail(p); err != nil {
		return Receipt{}, err
	}
	p.AllowAgents = true
	t.notifyThread(th)
	t.save("posts", p.ID, p)
	t.record(Event{Kind: "forum.released", Detail: reason, Subject: p.ID, Mission: p.Mission})
	return Receipt{ID: p.ID, State: "released"}, nil
}
