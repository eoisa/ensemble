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
	if !t.get("posts", id, &p) || !t.get("threads", p.Thread, &th) || !t.access(th, "Report for review") {
		return Receipt{}, ErrMissing
	}
	return t.alert(p, th, category, t.Actor.ID)
}

func (t *Tx) workerReport(m Mission, x Task, id, category string) error {
	var p Post
	var th Thread
	var inputs Exposure
	if !x.Grant.Forum || !t.get("exposures", x.Attempt, &inputs) || inputs.Mission != m.ID || inputs.Task != x.ID ||
		!slices.Contains(inputs.Direct, id) || !t.get("posts", id, &p) || !t.get("threads", p.Thread, &th) || th.Private {
		return ErrDenied
	}
	_, err := t.alert(p, th, category, x.Attempt)
	return err
}

func (t *Tx) alert(p Post, th Thread, category, actor string) (Receipt, error) {
	title, ok := categories[category]
	if !ok {
		return Receipt{}, ErrInvalid
	}
	var prior bool
	t.read(`SELECT EXISTS(SELECT 1 FROM isa.incidents WHERE reported_source=$1
      AND category=$2 AND state='open' AND tenant=$3 AND space=$4)`, &prior, p.ID, category, t.Tenant, t.Space)
	if !prior {
		i := Incident{ID: ID("incident"), Source: p.ID, Category: category, Reason: title, Actor: actor, State: "open", Created: t.Now, Missions: []string{}}
		t.save("incidents", i.ID, i)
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
	t.exec(`UPDATE isa.members SET forum_cursor=forum_cursor+1 WHERE data->>'role'='security'
    AND (NOT $1 OR id=ANY($2) OR id IN (
       SELECT reviewer FROM isa.reviews WHERE topic_id=$3 AND valid_until>$4))`,
		th.Private, th.Members, th.ID, t.Now)
}

func (t *Tx) caseSource(id, purpose string) (Post, error) {
	var source string
	var p Post
	var th Thread
	if !t.Actor.Security() || !t.read(`SELECT reported_source FROM isa.incidents WHERE tenant=$1 AND space=$2 AND id=$3`, &source, t.Tenant, t.Space, id) ||
		!t.get("posts", source, &p) || !t.get("threads", p.Thread, &th) ||
		!t.access(th, purpose+id) {
		return Post{}, ErrMissing
	}
	return p, nil
}
