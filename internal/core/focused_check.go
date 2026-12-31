package core

import "slices"

const RepeatGoal = "Independently repeat this approved count request. Compare the results and report any disagreement."

// A focused check is a new human-funded mission. It names one reviewed
// post, one product and one explicit grant. No additional forum items,
// arbitrary objective, edits, publishing or delegation travel with it.
func (t *Tx) prepareRepeat(m *Mission, in NewMission) error {
	if in.RequireCheck {
		if in.RepeatPost != "" || !in.Forum || !in.TeamOnly || len(in.Follow) != 0 || in.Publish || in.Deliverable != "report" || len(m.Tools) != 1 || !slices.Contains(m.Tools[0].Roles, "lead") || m.boardDestination() == "external" {
			return invalid("a required request needs one tool approved for the lead, a report and a team-only thread")
		}
		m.RequireCheck = true
		return nil
	}
	if in.RepeatPost == "" {
		return nil
	}
	if !ValidID(in.RepeatPost) || !in.Forum || in.TeamOnly || len(in.Follow) != 0 || in.Publish || in.Deliverable != "report" || m.Goal != RepeatGoal ||
		len(m.Tools) != 1 || m.Measurement != nil || in.Measurement != nil || in.ReviewSlots != 0 || in.ReviewLarge || in.RepairLimit != 0 || m.boardDestination() == "external" {
		return invalid("choose a single released request, a matching tool and a read-only report")
	}
	var p Post
	if !t.get("posts", in.RepeatPost, &p) || !p.AllowAgents || p.CheckRequest == nil || p.Held || p.AgentSnapshot != m.Snapshot || !t.agentDiscussion(p.Thread) ||
		!t.eligible([]string{p.ID}, delivery{Workspace: true, Snapshot: m.Snapshot, Provider: m.boardDestination()}) {
		return ErrMissing
	}
	g := m.Tools[0]
	a, ok := t.originalCounts(p)
	if !ok || p.CheckRequest.Tool != g.ID || p.CheckRequest.Key != g.Key || a.Tool.Input != g.Input || !slices.Contains(g.Roles, "lead") {
		return ErrDenied
	}
	m.RepeatPost = p.ID
	m.Follow = []string{p.Thread}
	m.Context = []string{p.ID}
	m.ForumSeeded = true
	m.Slots = 1
	return nil
}

func (t *Tx) selectedRequest(m Mission) (Post, bool) {
	var p Post
	if len(m.Tools) != 1 || len(m.Follow) != 1 || len(m.Context) != 1 || m.Context[0] != m.RepeatPost || !m.Forum || m.Publish || m.Deliverable != "report" ||
		!t.get("posts", m.RepeatPost, &p) || !p.AllowAgents || p.Thread != m.Follow[0] || p.AgentSnapshot != m.Snapshot ||
		!slices.Contains(m.boardRoutes(), p.Route) || p.CheckRequest == nil || p.CheckRequest.Tool != m.Tools[0].ID {
		return Post{}, false
	}
	a, ok := t.originalCounts(p)
	return p, ok && a.Tool.Input == m.Tools[0].Input
}

// A human who requested only a comparison need not fund a second model
// response or disclose the returned counts to an external provider.
func (t *Tx) deliverRepeat(m *Mission, child Task, a Artifact) {
	var lead Task
	if !t.get("tasks", child.Parent, &lead) || lead.Mission != m.ID || lead.Role != "lead" || lead.Parent != "" ||
		lead.Revision != m.Revision || lead.State != "ready" || m.CrossCheck == nil || m.CrossCheck.Post != m.RepeatPost || m.CrossCheck.State != "agreed" {
		t.fail(ErrConflict)
		return
	}
	text := m.CrossCheck.explanation() + "\n\n" + a.Body
	t.artifact(*m, lead, Artifact{Kind: "report", Title: "Independent count comparison", Body: text})
	t.accept(*m, &lead, text)
	m.Result = text
	m.State = "delivered"
	t.say(*m, "lead", "result", text, a.ID)
	t.Event(m.ID, "mission.delivered", "Independent count comparison recorded")
}

// The operator may require a draft. The lead must actively choose both
// actions or stop. Only an authenticated reviewer can release the result.
func (m Mission) RequiredCheckAction() Action {
	if !m.RequireCheck || m.CrossCheck != nil || len(m.Tools) != 1 {
		return Action{}
	}
	g := m.Tools[0]
	if g.Revision != m.Revision || g.Result == "" {
		return Action{Kind: "invoke", Tool: g.Key}
	}
	return Action{Kind: "request_check", Artifact: g.Result}
}

func (t *Tx) requiredReceipt(m Mission) (ToolFact, error) {
	c := m.CrossCheck
	if c == nil || c.State != "proposed" || m.Withheld >= m.Revision || c.Revision != m.Revision || c.Origin != m.ID || c.Thread != m.Topic || len(m.Tools) != 1 || c.Tool != m.Tools[0].ID || c.Original != m.Tools[0].Result {
		return ToolFact{}, ErrDenied
	}
	var a Artifact
	var p Post
	if !t.get("artifacts", c.Original, &a) || !t.get("posts", c.Post, &p) || p.CheckRequest == nil || p.Held || p.signal() != "" || p.Mission != m.ID || p.Thread != m.Topic ||
		p.Text != p.CheckRequest.text() || p.AllowAgents || p.AgentSnapshot != m.Snapshot || !p.permitsSnapshot(m.Snapshot) ||
		*p.CheckRequest != (CountRequest{Key: c.Key, Tool: c.Tool, Artifact: c.Original, Revision: m.Revision}) {
		return ToolFact{}, ErrDenied
	}
	f, ok := m.fact(a)
	if !ok {
		return ToolFact{}, ErrDenied
	}
	return f, nil
}
