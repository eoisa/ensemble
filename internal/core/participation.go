package core

import (
	"errors"
	"strings"
)

var errDiscussionPaused = errors.New("agent participation paused")

type AgentParticipation struct {
	Revision int    `json:"revision"`
	Action   string `json:"action"`
	Reason   string `json:"reason"`
}

// SetParticipation is a prospective control over agent delivery and
// contributions. A safety hold has different semantics for past exposure.
// Never change a private thread's membership or surface its existence.
func (t *Tx) SetParticipation(id string, in AgentParticipation) (Receipt, error) {
	if !t.Actor.Admin() {
		return Receipt{}, ErrDenied
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if !validText(in.Reason, 240) || in.Revision < 1 || (in.Action != "pause" && in.Action != "resume") {
		return Receipt{}, ErrInvalid
	}
	var th Thread
	if !t.get("threads", id, &th) || th.Private {
		return Receipt{}, ErrMissing
	}
	paused := in.Action == "pause"
	if th.Revision != in.Revision || th.AgentsPaused == paused {
		return Receipt{}, ErrConflict
	}
	th.Revision++
	th.AgentsPaused = paused
	t.save("threads", id, th)
	t.notifyThread(th)
	state := "resumed"
	if paused {
		state = "paused"
	}
	t.record(Event{Kind: "forum.agents_" + state, Subject: id, Detail: "Agent participation " + state + " in " + id})
	t.record(Event{Kind: "forum.participation_note", Private: true, Subject: id, Detail: in.Reason})
	return Receipt{ID: id, State: state}, t.failure
}

func (t *Tx) agentDiscussion(id string) bool {
	var th Thread
	return id != "" && t.get("threads", id, &th) && !th.Private && !th.AgentsPaused
}

// Resolve once per distinct discussion, even for an old assignment
// dependency. Missing and private discussions cannot supply new inputs.
func (t *Tx) openDiscussions(posts []Post) map[string]bool {
	open := map[string]bool{}
	ids := make([]string, 0, len(posts))
	for _, p := range posts {
		if _, ok := open[p.Thread]; !ok {
			open[p.Thread] = false
			ids = append(ids, p.Thread)
		}
	}
	if len(ids) > 0 {
		for _, id := range list[string](t, `SELECT th.id FROM ensemble.threads th
   WHERE th.tenant=$1 AND th.space=$2 AND th.id=ANY($3)
   AND th.data->>'private'='false' AND coalesce(th.data->>'agentsPaused','false')='false'`, t.Tenant, t.Space, ids) {
			open[id] = true
		}
	}
	return open
}

func (t *Tx) forumPaused(m Mission, x *Task) {
	x.History = append(x.History, "Agent participation in this discussion is paused. Continue without posting. Direct alerts remain available.")
	t.record(Event{Mission: m.ID, Actor: x.Attempt, Subject: x.ID, Kind: "forum.post_skipped", Detail: "Agent participation paused"})
}
