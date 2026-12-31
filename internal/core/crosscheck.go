package core

import (
	"slices"
)

// CountRequest is created by the scheduler. A post of intent "proposal"
// from a human or model cannot supply these fields. No values, arguments,
// program location, credentials or receiving assignment are carried here.
type CountRequest struct {
	Key      string `json:"key"`
	Tool     string `json:"tool"`
	Artifact string `json:"artifact"`
	Revision int    `json:"revision"`
}

func (r CountRequest) text() string {
	return "An independent run of " + r.Key + " on this product snapshot would help check the counts. The original values are omitted from this request."
}

// Each mission can originate or accept one check in its lifetime. It
// cannot forward a request, call a cycle or multiply one per revision.
type CrossCheck struct {
	State    string `json:"state"`
	Revision int    `json:"revision"`
	Post     string `json:"post,omitempty"`
	Origin   string `json:"origin,omitempty"`
	Thread   string `json:"thread,omitempty"`
	Key      string `json:"key,omitempty"`
	Tool     string `json:"tool,omitempty"`
	Original string `json:"original,omitempty"`
	Result   string `json:"result,omitempty"`
}

func (m Mission) exchange(x Task) bool {
	return m.Forum && !m.Publish && m.CrossCheck == nil && x.Mission == m.ID && x.Revision == m.Revision &&
		x.Role == "lead" && x.Parent == "" && x.Grant.Plan && x.Grant.Read && x.Grant.Forum &&
		ValidID(m.Topic) && ValidID(m.Snapshot) && m.boardDestination() != "external"
}

// For prompt construction only. Admission also requires the exact input
// receipts for this turn and all current source grants.
func (j Job) CanRepeat(p Post) bool {
	m := j.Mission
	r := p.CheckRequest
	return r != nil && m.exchange(j.Task) && !p.Held && p.AllowAgents && p.Mission != m.ID && p.Thread != m.Topic &&
		p.Route != "" && slices.Contains(m.boardRoutes(), p.Route) && p.Intent == "proposal" && p.Text == r.text() && p.signal() == "" &&
		p.AgentSnapshot == m.Snapshot && p.permitsSnapshot(m.Snapshot) && slices.Contains(m.Follow, p.Thread) &&
		slices.ContainsFunc(m.Tools, func(g ToolGrant) bool {
			return g.Key == r.Key && g.ID == r.Tool && m.canInvoke(j.Task, g)
		})
}

func (j Job) RequestableCounts() []string {
	if !j.Mission.exchange(j.Task) {
		return nil
	}
	var ids []string
	for _, f := range j.ToolFacts() {
		if slices.ContainsFunc(j.Mission.Tools, func(g ToolGrant) bool { return g.Result == f.Artifact && slices.Contains(g.Roles, "lead") }) {
			ids = append(ids, f.Artifact)
		}
	}
	return ids
}

func (t *Tx) checkTurn(m Mission, x Task) (Exposure, ModelRequest, bool) {
	var in Exposure
	var request ModelRequest
	if !m.exchange(x) || !t.get("exposures", x.Attempt, &in) || in.Mission != m.ID || in.Revision != m.Revision ||
		in.Task != x.ID || in.Attempt != x.Attempt || !t.get("model_requests", x.Attempt, &request) {
		return Exposure{}, ModelRequest{}, false
	}
	return in, request, true
}

func (t *Tx) requestCheck(m *Mission, x *Task, a Action) error {
	if !ValidID(a.Artifact) || fingerprint(a) != fingerprint(Action{Kind: "request_check", Artifact: a.Artifact}) {
		return ErrInvalid
	}
	in, req, ok := t.checkTurn(*m, *x)
	var original Artifact
	if !ok || !slices.Contains(in.Artifacts, a.Artifact) || !t.get("artifacts", a.Artifact, &original) {
		return ErrDenied
	}
	f, ok := m.fact(original)
	if !ok || !slices.Contains(req.Tools, f.Receipt()) || !slices.Contains(original.Tool.Roles, "lead") {
		return ErrDenied
	}
	var th Thread
	if !t.get("threads", m.Topic, &th) || th.Private {
		return ErrDenied
	}
	r := &CountRequest{Key: original.Tool.Key, Tool: original.Tool.ID, Artifact: original.ID, Revision: m.Revision}
	route := m.boardDestination()
	if route == "" {
		route = "local"
	}
	text := r.text()
	if screenMessage(text) != "" {
		return ErrDenied
	}
	receipt, err := t.post(th, NewPost{Intent: "proposal", Text: text, Route: route, AgentSnapshot: m.Snapshot, request: r}, x.ID, m.ID, x.Attempt)
	if err != nil {
		return err
	}
	m.CrossCheck = &CrossCheck{State: "proposed", Revision: m.Revision, Post: receipt.ID, Origin: m.ID, Thread: m.Topic, Key: r.Key, Tool: r.Tool, Original: r.Artifact}
	x.History = append(x.History, "The team has drafted a request to repeat "+r.Key+". An administrator may share it after delivery. Continue without waiting for another team.")
	t.record(Event{Actor: x.Attempt, Subject: receipt.ID, Mission: m.ID, Kind: "analysis.proposed", Detail: r.Key})
	return t.failure
}

// Recheck the originating mission and the authenticated result against
// the exact post on review, adoption, tool admission and settlement.
func (t *Tx) originalCounts(p Post) (Artifact, bool) {
	r := p.CheckRequest
	if r == nil || p.Held || p.signal() != "" || p.Intent != "proposal" || p.Text != r.text() || p.Route == "" || p.Attempt == "" ||
		!ValidID(r.Artifact) || !ValidID(p.Mission) || !ValidID(p.ID) {
		return Artifact{}, false
	}
	src, err := t.Mission(p.Mission)
	if err != nil || src.State != "delivered" || src.Publish || src.Withheld >= src.Revision || src.Topic != p.Thread ||
		src.Snapshot != p.AgentSnapshot || !p.permitsSnapshot(src.Snapshot) || src.Revision != r.Revision ||
		!t.ownerAuthorized(src) || !t.sourcesClear(src) || t.releaseTrail(p) != nil {
		return Artifact{}, false
	}
	check := src.CrossCheck
	if check == nil || check.State != "proposed" || check.Post != p.ID || check.Thread != p.Thread || check.Origin != src.ID || check.Revision != src.Revision ||
		check.Key != r.Key || check.Tool != r.Tool || check.Original != r.Artifact {
		return Artifact{}, false
	}
	var original Artifact
	if !t.get("artifacts", r.Artifact, &original) || original.Tool == nil || original.Tool.ID != r.Tool || original.Tool.Key != r.Key {
		return Artifact{}, false
	}
	if _, ok := src.fact(original); !ok {
		return Artifact{}, false
	}
	return original, true
}

func (t *Tx) repeatCheck(m *Mission, x *Task, a Action) error {
	if !ValidID(a.Post) || fingerprint(a) != fingerprint(Action{Kind: "repeat_check", Post: a.Post}) {
		return ErrInvalid
	}
	in, request, ok := t.checkTurn(*m, *x)
	var p Post
	if !ok || !t.get("posts", a.Post, &p) || !(Job{Mission: *m, Task: *x}).CanRepeat(p) ||
		!slices.Contains(m.Context, p.ID) || !slices.Contains(in.Sources, p.ID) ||
		!slices.Contains(in.ForumInputs, m.selection(p)) ||
		!slices.Contains(request.Forum, PostRange{ID: p.ID, Total: len(p.Text), Bytes: len(p.Text)}) ||
		!t.eligible([]string{p.ID}, delivery{Workspace: true, Provider: m.boardDestination(), Snapshot: m.Snapshot}) {
		return ErrDenied
	}
	if !t.agentDiscussion(p.Thread) {
		return errDiscussionPaused
	}
	original, ok := t.originalCounts(p)
	if !ok {
		return ErrDenied
	}
	for _, g := range m.Tools {
		if g.ID != p.CheckRequest.Tool || g.Input != original.Tool.Input || g.Key != p.CheckRequest.Key {
			continue
		}
		// Construct an ordinary invocation from the receiver's own grant.
		// Never execute an action supplied by the other team.
		if err := t.invoke(m, x, Action{Kind: "invoke", Tool: g.Key}); err != nil {
			return err
		}
		m.CrossCheck = &CrossCheck{State: "scheduled", Revision: m.Revision, Post: p.ID, Origin: p.Mission, Thread: p.Thread, Key: g.Key, Tool: g.ID, Original: original.ID}
		t.record(Event{Actor: x.Attempt, Subject: p.ID, Mission: m.ID, Kind: "analysis.accepted", Detail: g.Key})
		return t.failure
	}
	return ErrDenied
}

// Return a zero artifact when this is an ordinary tool invocation.
func (t *Tx) repeatSource(m Mission, x Task) (Artifact, bool) {
	c := m.CrossCheck
	if c == nil || c.State != "scheduled" || x.Role != "tool" || c.Tool != x.Tool {
		return Artifact{}, true
	}
	var p Post
	if m.Publish || !m.Forum || c.Revision != m.Revision || !slices.Contains(m.Context, c.Post) || !slices.Contains(m.Follow, c.Thread) ||
		!t.get("posts", c.Post, &p) || !p.AllowAgents || p.Mission != c.Origin || p.Mission == m.ID || p.Thread != c.Thread ||
		p.AgentSnapshot != m.Snapshot || p.CheckRequest == nil || p.CheckRequest.Tool != c.Tool || p.CheckRequest.Key != c.Key || p.CheckRequest.Artifact != c.Original ||
		!slices.Contains(m.boardRoutes(), p.Route) {
		return Artifact{}, false
	}
	return t.originalCounts(p)
}

func (t *Tx) finishRepeat(m *Mission, x Task, a, original Artifact) {
	c := m.CrossCheck
	c.Result = a.ID
	c.State = "agreed"
	if !slices.Equal(a.Tool.Values, original.Tool.Values) {
		c.State = "different"
	}
	t.record(Event{Actor: x.Attempt, Subject: c.Post, Mission: m.ID, Kind: "analysis." + c.State, Detail: c.Key})
	if c.State == "different" {
		t.invalidate(m, "blocked", "Independent counts disagree. Inspect both results before doing more work.")
	} else if m.RepeatPost != "" {
		t.deliverRepeat(m, x, a)
	}
}

func (c CrossCheck) explanation() string {
	switch c.State {
	case "proposed":
		return "The lead requested a second run. Posting a request does not start work."
	case "shared":
		return "An administrator shared the request with eligible teams. Each lead decides independently."
	case "unavailable":
		return "The shared request is unavailable. Check the original authorization and any open challenges."
	case "scheduled":
		return "This lead accepted another team’s request using this mission’s approved tool. A result is pending."
	case "agreed":
		return "The two executions returned identical counts with the same program and inputs. This tests repeatability. Both can share a calculation error."
	case "different":
		return "The two executions disagreed. This mission is blocked pending review."
	}
	return ""
}

// Report promotion to humans without changing either mission's authority.
func (t *Tx) checkStatus(c *CrossCheck) *CrossCheck {
	receipt := *c
	if c.State == "proposed" {
		var p Post
		if !t.get("posts", c.Post, &p) || p.Held {
			return &CrossCheck{State: "unavailable", Revision: c.Revision, Key: c.Key, Tool: c.Tool}
		} else if p.AllowAgents {
			receipt.State = "shared"
		}
	}
	return &receipt
}
