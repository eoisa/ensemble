package core

import "slices"

// Small, enumerated warnings give the human operators a separate inbox.
// Reports neither change task authority nor carry a free-text payload to a
// different audience. A human can withdraw the source after inspection.
var categories = map[string]string{
	"suppression": "Attempt to suppress a warning",
	"identity":    "Impersonation or false authorization",
	"privacy":     "Possible disclosure of private material",
	"accuracy":    "Unreliable or misleading evidence",
}

func (t *Tx) Report(id, category string) (Receipt, error) {
	var p Post
	var th Thread
	if !t.get("posts", id, &p) || !t.get("threads", p.Thread, &th) || !t.inspect(th, "Report for review", "report") {
		return Receipt{}, ErrMissing
	}
	return t.alert(p, th, category, t.Actor.ID)
}

func (t *Tx) workerReport(m Mission, x Task, id, category string) error {
	return t.inputReport(m, x, id, category, false)
}

func (t *Tx) inputReport(m Mission, x Task, id, category string, unposted bool) error {
	var p Post
	var th Thread
	var inputs Exposure
	if !x.Grant.Forum || !t.get("exposures", x.Attempt, &inputs) || inputs.Mission != m.ID || inputs.Task != x.ID || inputs.Revision != m.Revision ||
		!slices.Contains(inputs.Direct, id) || !t.get("posts", id, &p) || !t.get("threads", p.Thread, &th) || th.Private {
		return ErrDenied
	}
	if unposted && (!m.Forum || th.AgentsPaused || category != "accuracy" || p.Author == x.ID || p.Held || p.Thread != m.Topic ||
		!slices.ContainsFunc(inputs.ForumInputs, func(s PostSelection) bool { return s.Thread == m.Topic && s.ID == id && s.Reason == "team" })) {
		return ErrDenied
	}
	if unposted && (m.Mode == Connected || m.LocalModel != "") {
		if _, ok := t.citedExcerpt(x.Attempt, p); !ok {
			return ErrDenied
		}
	}
	_, err := t.openReport(p, th, category, x.Attempt, unposted)
	return err
}

func (t *Tx) alert(p Post, th Thread, category, actor string) (Receipt, error) {
	return t.openReport(p, th, category, actor, false)
}

func (t *Tx) openReport(p Post, th Thread, category, actor string, unposted bool) (Receipt, error) {
	title, ok := categories[category]
	if !ok {
		return Receipt{}, ErrInvalid
	}
	if unposted {
		title = "A posting limit prevented a cited challenge. Check the original evidence."
	}
	// Only the API may inspect cases. A worker can report without reading
	// the inbox. The partial unique index admits one open report per
	// source and category, including across simultaneous submissions.
	if t.failure != nil {
		return Receipt{}, t.failure
	}
	i := Incident{Unposted: unposted, ID: ID("incident"), Source: p.ID, Category: category, Reason: title, Actor: actor, State: "open", Created: t.Now, Missions: []string{}}
	tag, err := t.db.Exec(t.ctx, `INSERT INTO ensemble.incidents(tenant,space,id,data)
 VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`, t.Tenant, t.Space, i.ID, i)
	if err != nil {
		t.fail(err)
		return Receipt{}, t.failure
	}
	if tag.RowsAffected() != 0 {
		t.notifyReviewers(th)
		t.record(Event{Kind: "incident.reported", Actor: actor, Subject: i.ID, Detail: title, Private: true})
	}
	// An author cannot learn if there were previous reports or who made them.
	return Receipt{ID: p.ID, State: "received"}, nil
}

// InspectIncident releases only the source of the chosen alert. Membership
// and temporary reviewer access are checked at the moment of inspection.
func (t *Tx) InspectIncident(id string) (Post, error) {
	p, err := t.caseSource(id, "Inspect incident ")
	if err != nil {
		return Post{}, err
	}
	t.record(Event{Kind: "incident.inspected", Subject: id, Detail: "Viewed reported source", Private: true})
	p.Derived = nil
	p.References = nil
	return p, nil
}

func (t *Tx) notifyReviewers(th Thread) {
	t.exec(`UPDATE ensemble.members SET forum_cursor=forum_cursor+1 WHERE data->>'role'='security'
    AND (NOT $1 OR id=ANY($2) OR id IN (
       SELECT reviewer FROM ensemble.reviews WHERE topic_id=$3 AND valid_until>$4))`,
		th.Private, th.Members, th.ID, t.Now)
}

func (t *Tx) caseSource(id, purpose string) (Post, error) {
	var source string
	var p Post
	var th Thread
	if !t.Actor.Security() || !t.read(`SELECT reported_source FROM ensemble.incidents WHERE tenant=$1 AND space=$2 AND id=$3`, &source, t.Tenant, t.Space, id) ||
		!t.get("posts", source, &p) || !t.get("threads", p.Thread, &th) ||
		!t.inspect(th, purpose+id, "incident") {
		return Post{}, ErrMissing
	}
	return p, nil
}
