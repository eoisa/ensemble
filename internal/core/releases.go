package core

import (
	"slices"
	"strings"
	"time"
)

// A release authorizes one exact, independently reviewed summary. The
// private source and human identities are kept in a separate relation.
type NewRelease struct {
	AgentSnapshot string `json:"agentSnapshot,omitempty"`
	Revision      int    `json:"revision"`
	Target        string `json:"target"`
	Summary       string `json:"summary"`
	Limitation    string `json:"limitation"`
	Audience      string `json:"audience"`
}
type Release struct {
	NewRelease
	AgentVersion string    `json:"agentVersion,omitempty"`
	Rendered     string    `json:"rendered"`
	ID           string    `json:"id"`
	Source       string    `json:"source"`
	Thread       string    `json:"thread"`
	Destination  string    `json:"destination"`
	Requester    string    `json:"requester"`
	Approver     string    `json:"approver,omitempty"`
	Digest       string    `json:"digest"`
	State        string    `json:"state"`
	Output       string    `json:"output,omitempty"`
	Created      time.Time `json:"created"`
	Expires      time.Time `json:"expires"`
}

func (r NewRelease) render() NewPost {
	out := NewPost{AgentSnapshot: r.AgentSnapshot, Intent: "finding", Text: r.Summary + "\n\nLimitations\n" + r.Limitation, AllowAgents: r.Audience != "workspace"}
	if out.AllowAgents && r.Audience != "all" {
		out.Route = r.Audience
	}
	return out
}

type releaseContext struct {
	Source      Post
	Thread      Thread
	Destination Thread
	Requester   Member
}

func (t *Tx) releaseContext(source, target, by string) (releaseContext, error) {
	var ctx releaseContext
	if t.Workspace.Frozen || t.Actor.Role == "service" {
		return ctx, ErrDenied
	}
	if !t.get("posts", source, &ctx.Source) || !t.get("threads", ctx.Source.Thread, &ctx.Thread) || !ctx.Thread.Private ||
		!slices.Contains(ctx.Thread.Members, t.Actor.ID) || !t.inspect(ctx.Thread, "Review a proposed workspace finding", "release") {
		return ctx, ErrMissing
	}
	if !t.get("threads", target, &ctx.Destination) || ctx.Destination.Private {
		return ctx, ErrMissing
	}
	user, ok := t.member(by)
	if !ok || user.Role == "service" || !slices.Contains(ctx.Thread.Members, by) || ctx.Source.Held {
		return ctx, ErrConflict
	}
	ctx.Requester = user
	return ctx, t.failure
}
func (t *Tx) releaseDigest(r Release, ctx releaseContext) string {
	r.Digest = ""
	return fingerprint([]any{"reviewed-finding-v1", t.Scope, t.pin(), t.Workspace.Revision, r, r.render(), ctx})
}

func (t *Tx) ProposeRelease(source string, in NewRelease) (Receipt, error) {
	in.Summary = strings.TrimSpace(in.Summary)
	in.Limitation = strings.TrimSpace(in.Limitation)
	if !validText(in.Summary, 900) || !validText(in.Limitation, 400) || !ValidID(in.Target) ||
		!slices.Contains([]string{"workspace", "local", "openai", "anthropic", "models", "all"}, in.Audience) {
		return Receipt{}, ErrInvalid
	}
	ctx, err := t.releaseContext(source, in.Target, t.Actor.ID)
	if err != nil {
		return Receipt{}, err
	}
	if err := t.releaseTrail(ctx.Source); err != nil {
		return Receipt{}, err
	}
	if err := t.checkBoardSource(in.AgentSnapshot, in.Audience != "workspace"); err != nil {
		return Receipt{}, err
	}
	if in.Revision != ctx.Thread.Revision {
		return Receipt{}, ErrConflict
	}
	// There must be a distinct current administrator participating in this
	// thread. An inspection purpose or case grant cannot create that authority.
	var reviewer bool
	t.read(`SELECT EXISTS (SELECT 1 FROM ensemble.members WHERE id=ANY($1) AND id<>$2
    AND data->>'role'='admin' AND data->>'disabled'='false' AND coalesce(data->>'suspended','false')='false')`, &reviewer, ctx.Thread.Members, t.Actor.ID)
	if !reviewer {
		return Receipt{}, invalid("a different participating administrator is required")
	}
	var duplicate bool
	t.read(`SELECT EXISTS(SELECT 1 FROM ensemble.releases WHERE source_id=$1 AND
   ((target_id=$2 AND data->>'state'='approved') OR (data->>'state'='pending' AND (data->>'expires')::timestamptz>$3)))`, &duplicate, source, in.Target, t.Now)
	if duplicate {
		return Receipt{}, ErrConflict
	}
	var recent int
	t.read(`SELECT count(*) FROM ensemble.releases WHERE topic_id=$1 AND (data->>'created')::timestamptz>$2`, &recent, ctx.Thread.ID, t.Now.Add(-time.Minute))
	if recent >= 12 {
		return Receipt{}, ErrLimit
	}
	t.exec(`UPDATE ensemble.releases SET data=data||'{"state":"expired"}'::jsonb
   WHERE source_id=$1 AND data->>'state'='pending' AND (data->>'expires')::timestamptz<=$2`, source, t.Now)
	r := Release{NewRelease: in, AgentVersion: agentVersion(in.AgentSnapshot), Rendered: in.render().Text, ID: ID("release"), Source: source, Thread: ctx.Thread.ID, Destination: ctx.Destination.Title,
		Requester: t.Actor.ID, Created: t.Now, Expires: t.Now.Add(15 * time.Minute), State: "pending"}
	r.Digest = t.releaseDigest(r, ctx)
	t.save("releases", r.ID, r)
	t.notifyThread(ctx.Thread)
	t.record(Event{Kind: "private.release_proposed", Subject: r.ID, Detail: source, Private: true})
	return Receipt{ID: r.ID, State: r.State}, t.failure
}

func (t *Tx) DecideRelease(id string, in Response) (Receipt, error) {
	if !t.Actor.Admin() {
		return Receipt{}, ErrDenied
	}
	var r Release
	if !t.get("releases", id, &r) {
		return Receipt{}, ErrMissing
	}
	if r.Requester == t.Actor.ID {
		return Receipt{}, ErrDenied
	}
	ctx, err := t.releaseContext(r.Source, r.Target, r.Requester)
	if err != nil {
		return Receipt{}, err
	}
	if r.State != "pending" || !t.Now.Before(r.Expires) || r.Thread != ctx.Thread.ID || r.Digest != in.Digest || t.releaseDigest(r, ctx) != r.Digest {
		return Receipt{}, ErrConflict
	}
	r.Approver = t.Actor.ID
	r.State = "rejected"
	if in.Accept {
		if r.AgentVersion != agentVersion(r.AgentSnapshot) {
			return Receipt{}, ErrConflict
		}
		if err := t.releaseTrail(ctx.Source); err != nil {
			return Receipt{}, err
		}
		// The public event and post have a neutral service author. The source,
		// approver and requester remain in the private review record.
		p, err := t.post(ctx.Destination, r.render(), "ensemble-system", "", "")
		if err != nil {
			return Receipt{}, err
		}
		r.Output = p.ID
		r.State = "approved"
	}
	t.save("releases", r.ID, r)
	t.notifyThread(ctx.Thread)
	t.record(Event{Kind: "private.release_" + r.State, Subject: r.ID, Detail: r.Output, Private: true})
	return Receipt{ID: r.ID, State: r.State}, t.failure
}

// Only the proposer and participating administrators see release details,
// and only beside a source that is visible on the current page.
func (t *Tx) forumReleases(d Discussion) []Release {
	if !d.Thread.Private || t.Actor.Role == "service" || !slices.Contains(d.Thread.Members, t.Actor.ID) {
		return nil
	}
	ids := []string{}
	for _, p := range d.Posts {
		if !p.Held {
			ids = append(ids, p.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows := list[Release](t, `SELECT data FROM ensemble.releases WHERE tenant=$1 AND space=$2 AND topic_id=$3 AND source_id=ANY($4)
   AND ($5 OR data->>'requester'=$6)
   ORDER BY (data->>'state'='pending' AND (data->>'expires')::timestamptz>$7) DESC,(data->>'created')::timestamptz DESC LIMIT 64`,
		t.Tenant, t.Space, d.Thread.ID, ids, t.Actor.Admin(), t.Actor.ID, t.Now)
	for i, r := range rows {
		if r.State == "pending" && !t.Now.Before(r.Expires) {
			rows[i].State = "expired"
		}
	}
	return rows
}
