package core

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/eoisa/isa-harness/internal/project"
)

type Thread struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Owner    string    `json:"owner"`
	Private  bool      `json:"private"`
	Members  []string  `json:"members"`
	Created  time.Time `json:"created"`
	Revision int       `json:"revision"`
}
type Discussion struct {
	Thread Thread `json:"thread"`
	Posts  []Post `json:"posts"`
}
type Post struct {
	Route       string    `json:"route,omitempty"`
	Label       string    `json:"label,omitempty"`
	Derived     []string  `json:"derived,omitempty"`
	ID          string    `json:"id"`
	Thread      string    `json:"thread"`
	Author      string    `json:"author"`
	Mission     string    `json:"mission,omitempty"`
	Attempt     string    `json:"attempt,omitempty"`
	Created     time.Time `json:"created"`
	Intent      string    `json:"intent"`
	Text        string    `json:"text"`
	References  []string  `json:"references,omitempty"`
	Held        bool      `json:"held"`
	AllowAgents bool      `json:"allowAgents"`
}
type NewThread struct {
	Title   string   `json:"title"`
	Private bool     `json:"private"`
	Members []string `json:"members"`
}
type NewPost struct {
	Route       string   `json:"route,omitempty"`
	Intent      string   `json:"intent"`
	Text        string   `json:"text"`
	References  []string `json:"references,omitempty"`
	AllowAgents bool     `json:"allowAgents"`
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
	Category   string    `json:"category,omitempty"`
	ID         string    `json:"id"`
	Source     string    `json:"source"`
	Reason     string    `json:"reason"`
	Actor      string    `json:"actor"`
	Missions   []string  `json:"missions"`
	State      string    `json:"state"`
	Created    time.Time `json:"created"`
	Resolution string    `json:"resolution,omitempty"`
}
type Exposure struct {
	Prerequisites []Prerequisite `json:"prerequisites,omitempty"`
	Reads         []ReadReceipt  `json:"reads,omitempty"`
	Revision      int            `json:"revision"`
	Snapshot      string         `json:"snapshot"`
	InputVersion  int            `json:"inputVersion,omitempty"`
	InputDigest   string         `json:"inputDigest"`
	Direct        []string       `json:"direct,omitempty"`
	Messages      []string       `json:"messages,omitempty"`
	Artifacts     []string       `json:"artifacts,omitempty"`
	Children      []string       `json:"children,omitempty"`
	History       []string       `json:"history,omitempty"`
	ID            string         `json:"id"`
	Mission       string         `json:"mission"`
	Task          string         `json:"task"`
	Attempt       string         `json:"attempt"`
	Sources       []string       `json:"sources"`
	Provider      string         `json:"provider"`
	At            time.Time      `json:"at"`
}

func (t *Tx) CreateThread(in NewThread) (Receipt, error) {
	if !validText(in.Title, 120) || len(in.Members) > 50 {
		return Receipt{}, ErrInvalid
	}
	if !t.allowThread(in.Private) {
		return Receipt{}, ErrLimit
	}
	thread := Thread{ID: ID("thread"), Owner: t.Actor.ID, Title: in.Title, Private: in.Private, Members: []string{t.Actor.ID}, Created: t.Now, Revision: 1}
	if thread.Private {
		for _, id := range in.Members {
			if _, ok := t.member(id); !ok {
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
	if !thread.Private {
		return true
	}
	member := slices.Contains(thread.Members, t.Actor.ID)
	if member && !t.Actor.Admin() {
		return true
	}
	if !member {
		if !validText(purpose, 180) {
			return false
		}
		if !t.Actor.Admin() {
			if !t.Actor.Security() {
				return false
			}
			var r Review
			if !t.read("SELECT data FROM isa.reviews WHERE data->>'thread'=$1 AND data->>'reviewer'=$2 AND (data->>'expires')::timestamptz>$3 ORDER BY data->>'expires' DESC LIMIT 1", &r, thread.ID, t.Actor.ID, t.Now) {
				return false
			}
			purpose = "Case " + r.Case + " · " + purpose
		}
	}
	if member && purpose == "" {
		purpose = "thread participant"
	}
	t.record(Event{Kind: "private.inspected", Detail: purpose, Subject: thread.ID, Private: true})
	return true
}

// Board requires a write transaction so a privileged read cannot escape its receipt.
func (t *Tx) Board(search, purpose string) ([]Discussion, error) {
	if !project.SafeText(search, 140) || !project.SafeText(purpose, 180) {
		return nil, ErrInvalid
	}
	var result = []Discussion{}
	query := strings.ToLower(search)
	threads := list[Thread](t, `SELECT data FROM isa.threads WHERE data->>'private'='false'
 OR data->'members' ? $1 OR $2 OR ($3 AND EXISTS
  (SELECT 1 FROM isa.reviews r WHERE r.data->>'thread'=isa.threads.id AND r.data->>'reviewer'=$1 AND (r.data->>'expires')::timestamptz>$4))
 ORDER BY (data->>'created')::timestamptz DESC LIMIT 200`, t.Actor.ID, t.Actor.Admin() && purpose != "", t.Actor.Security() && purpose != "", t.Now)
	for _, thread := range threads {
		if !t.access(thread, purpose) {
			continue
		}
		posts := list[Post](t, "SELECT data FROM isa.posts WHERE data->>'thread'=$1 ORDER BY (data->>'created')::timestamptz DESC LIMIT 100", thread.ID)
		found := strings.Contains(strings.ToLower(thread.Title), query)
		for i := range posts {
			p := &posts[i]
			if p.Held && !t.Actor.Security() {
				p.Text = "[Withheld for review]"
				p.References = nil
				p.Derived = nil
				p.Label = ""
			}
			if strings.Contains(strings.ToLower(p.Text), query) {
				found = true
			}
		}
		if found {
			slices.Reverse(posts)
			result = append(result, Discussion{thread, posts})
		}
	}
	return result, t.failure
}
func (t *Tx) Restrict(thread, id string, revision int) (Receipt, error) {
	var th Thread
	if !t.get("threads", thread, &th) || !th.Private || !slices.Contains(th.Members, t.Actor.ID) {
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
	t.exec(`UPDATE isa.reviews SET data=jsonb_set(data,'{expires}',to_jsonb($3::timestamptz))
     WHERE data->>'thread'=$1 AND data->>'reviewer'=$2 AND (data->>'expires')::timestamptz>$3`, thread, reviewer, t.Now)
	t.notifyViewer(reviewer)
	r := Review{ID: ID("review"), Thread: thread, Case: caseID, Reviewer: reviewer, Approver: t.Actor.ID, Expires: t.Now.Add(time.Hour)}
	t.save("reviews", r.ID, r)
	t.record(Event{Kind: "private.review_granted", Private: true, Subject: reviewer, Detail: caseID + " · " + thread})
	return Receipt{ID: r.ID}, nil
}
func (t *Tx) Post(thread string, in NewPost) (Receipt, error) {
	var th Thread
	if !t.get("threads", thread, &th) || th.Private && !slices.Contains(th.Members, t.Actor.ID) {
		return Receipt{}, ErrMissing
	}
	if th.Private && in.AllowAgents {
		return Receipt{}, ErrDenied
	}
	return t.post(th, in, t.Actor.ID, "", "")
}
func (t *Tx) post(th Thread, in NewPost, author, mission, attempt string) (Receipt, error) {
	if !validText(in.Text, 3000) || !slices.Contains([]string{"finding", "question", "challenge", "proposal", "blocker", "result", "correction"}, in.Intent) || len(in.References) > 12 {
		return Receipt{}, ErrInvalid
	}
	if in.Route != "" && (!in.AllowAgents || !slices.Contains([]string{"local", "openai", "anthropic"}, in.Route)) {
		return Receipt{}, ErrInvalid
	}
	for _, id := range in.References {
		var source Post
		if !t.get("posts", id, &source) || source.Held || source.Thread != th.ID || in.AllowAgents && !source.AllowAgents {
			return Receipt{}, ErrMissing
		}
		in.Route = intersect(in.Route, source.Route)
	}
	if !t.allowPost(th.Private, author, mission, in.Text) {
		return Receipt{}, ErrLimit
	}
	p := Post{Route: in.Route, ID: ID("post"), Thread: th.ID, Author: author, Created: t.Now, Text: in.Text, Intent: in.Intent, Mission: mission, Attempt: attempt, References: in.References, AllowAgents: in.AllowAgents}
	if mission != "" {
		m, err := t.Mission(mission)
		if err != nil {
			return Receipt{}, err
		}
		var task Task
		if !t.get("tasks", author, &task) || task.Mission != mission || task.Attempt != attempt || !t.live(m, task) {
			return Receipt{}, ErrDenied
		}
		p.Label = task.Name
		p.Derived = slices.Clone(m.Context)
		for _, route := range list[string](t, "SELECT DISTINCT data->>'route' FROM isa.posts WHERE id=ANY($1) AND data ? 'route'", m.Context) {
			p.Route = intersect(p.Route, route)
		}
	}
	t.save("posts", p.ID, p)
	t.notifyThread(th)
	t.record(Event{Mission: mission, Actor: author, Private: th.Private, Kind: "forum." + p.Intent, Detail: p.ID, Subject: th.ID})
	return Receipt{ID: p.ID}, nil
}
func (t *Tx) Incidents() []Incident {
	if !t.Actor.Security() {
		return []Incident{}
	}
	return list[Incident](t, `SELECT i.data FROM isa.incidents i JOIN isa.posts p ON p.id=i.data->>'source'
 JOIN isa.threads th ON th.id=p.data->>'thread' WHERE $1 OR th.data->>'private'='false' OR th.data->'members' ? $2 OR
 EXISTS (SELECT 1 FROM isa.reviews r WHERE r.data->>'thread'=th.id AND r.data->>'reviewer'=$2 AND (r.data->>'expires')::timestamptz>$3)
 ORDER BY (i.data->>'state'='open') DESC,(i.data->>'created')::timestamptz DESC LIMIT 200`, t.Actor.Admin(), t.Actor.ID, t.Now)
}
func (t *Tx) openIncident(id string) bool {
	var yes bool
	t.read("SELECT EXISTS(SELECT 1 FROM isa.incidents WHERE data->>'state'='open' AND data->'missions' ? $1)", &yes, id)
	return yes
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
	if !t.get("posts", id, &p) || !t.get("threads", p.Thread, &th) || !t.access(th, reason[:min(180, len(reason))]) {
		return Receipt{}, ErrMissing
	}
	if p.Held {
		return Receipt{}, ErrConflict
	}
	i := Incident{ID: ID("incident"), Source: id, Reason: reason, Actor: t.Actor.ID, Created: t.Now, State: "open", Missions: []string{}}
	// Propagate withdrawal transitively through cited posts and known agent contexts.
	t.exec(`WITH RECURSIVE affected(id) AS (
   SELECT id FROM isa.posts WHERE id=$1
   UNION SELECT p.id FROM isa.posts p JOIN affected a ON (p.data->'references' ? a.id OR p.data->'derived' ? a.id))
   UPDATE isa.posts SET data=jsonb_set(data,'{held}','true') WHERE id IN (SELECT id FROM affected)`, id)
	// A revised mission may have a clean current context while its earlier
	// outputs are still visible. Recover those dependencies from immutable
	// delivery records, including rows written before revision was explicit.
	type affected struct {
		Mission  Mission `json:"mission"`
		Revision int     `json:"revision"`
	}
	for _, hit := range list[affected](t, `WITH touched AS (
      SELECT m.id,(m.data->>'revision')::int AS revision FROM isa.missions m
       WHERE EXISTS(SELECT 1 FROM isa.posts p WHERE p.data->>'held'='true' AND m.data->'context' ? p.id)
      UNION ALL
      SELECT ex.data->>'mission',coalesce((ex.data->>'revision')::int,(x.data->>'revision')::int)
        FROM isa.exposures ex LEFT JOIN isa.tasks x ON x.id=ex.data->>'task'
        WHERE EXISTS(SELECT 1 FROM isa.posts p WHERE p.data->>'held'='true' AND ex.data->'sources' ? p.id)
    ) SELECT jsonb_build_object('mission',m.data,'revision',max(touched.revision))
       FROM touched JOIN isa.missions m ON m.id=touched.id GROUP BY m.tenant,m.space,m.id`) {
		m := hit.Mission
		if hit.Revision <= m.Withheld {
			continue
		}
		i.Missions = append(i.Missions, m.ID)
		m.Withheld = hit.Revision
		if hit.Revision == m.Revision {
			t.read("SELECT cursor FROM isa.workspaces", &m.WithheldSeq)
			m.Candidate = ""
			m.Result = "Source withheld. Evidence requires a clean revision."
			if !m.Terminal() {
				t.invalidate(&m, "paused", "A source was withdrawn. Recheck the affected work.")
			} else {
				t.putMission(&m)
			}
		} else {
			t.read(`SELECT coalesce(max(seq),0) FROM isa.events WHERE mission=$1 AND data->>'kind'='mission.superseded'`, &m.WithheldSeq, m.ID)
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
	if !t.get("posts", i.Source, &source) || !t.get("threads", source.Thread, &th) || !t.access(th, "Resolve "+id) {
		return Receipt{}, ErrMissing
	}
	if i.State != "open" {
		return Receipt{}, ErrConflict
	}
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
func (t *Tx) expose(m *Mission, task Task) []Post {
	if !task.Grant.Forum || !m.Forum {
		return nil
	}
	// Reproducible, bounded opt-in. The mission receives the newest approved posts
	// once. Independent checks and protected fixtures never read peer conclusions.
	allowed := "none"
	if m.Mode == Local {
		allowed = "*"
	} else if !m.Publish && len(m.Providers) == 1 {
		allowed = m.Providers[0]
	}
	if len(m.Context) == 0 {
		m.Context = list[string](t, `SELECT p.id FROM isa.posts p JOIN isa.threads th ON th.id=p.data->>'thread'
  WHERE th.data->>'private'='false' AND p.data->>'held'='false' AND p.data->>'allowAgents'='true'
  AND ($2='*' OR coalesce(p.data->>'route','') IN ('',$2))
  AND (p.data->>'created')::timestamptz <= $1 ORDER BY p.data->>'created' DESC,p.id LIMIT 6`, m.Created, allowed)
	}
	// An opted-in mission team can exchange new findings as it works.
	// Imported claims remain bounded. Agent posts never opt other missions in.
	if m.Topic != "" && len(m.Context) < 32 {
		ids := list[string](t, `SELECT id FROM isa.posts WHERE data->>'thread'=$1
   AND data->>'held'='false' AND (data->>'mission'=$2 OR data->>'allowAgents'='true')
   AND ($3='*' OR coalesce(data->>'route','') IN ('',$3))
   ORDER BY (data->>'created')::timestamptz DESC,id LIMIT 26`, m.Topic, m.ID, allowed)
		for _, id := range ids {
			if !slices.Contains(m.Context, id) && len(m.Context) < 32 {
				m.Context = append(m.Context, id)
			}
		}
	}
	if len(m.Context) == 0 {
		return nil
	}
	return list[Post](t, "SELECT data FROM isa.posts WHERE id=ANY($1) ORDER BY id", m.Context)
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
	if p.Mission == "" || p.Held || p.AllowAgents {
		return Receipt{}, ErrConflict
	}
	m, err := t.Mission(p.Mission)
	if err != nil || !t.sourcesClear(m) || m.Topic != p.Thread {
		return Receipt{}, ErrDenied
	}
	p.AllowAgents = true
	t.notifyThread(th)
	t.save("posts", p.ID, p)
	t.record(Event{Kind: "forum.released", Detail: reason, Subject: p.ID, Mission: p.Mission})
	return Receipt{ID: p.ID, State: "released"}, nil
}
