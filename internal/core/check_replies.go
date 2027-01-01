package core

// Only an operator authorized to inspect the analysis can resolve these
// links. No receiver text, labels or values are copied back to the sender.
type CheckReply struct {
	Mission  string `json:"mission"`
	Revision int    `json:"revision"`
	State    string `json:"state"`
	Outcome  string `json:"outcome"`
}

const recentChecks = 12
const checkQuery = `SELECT data FROM ensemble.missions
 WHERE tenant=$1 AND space=$2 AND repeated_post=$3
 ORDER BY touched_at DESC,id DESC LIMIT $4`

func (t *Tx) checkReplies(origin Mission, row *ToolAudit) error {
	c := row.CrossCheck
	if !t.Actor.Security() || c == nil || c.State != "shared" || c.Origin != origin.ID || c.Revision != origin.Revision || row.Counts == nil || c.Original != row.Counts.Artifact {
		return nil
	}
	var p Post
	if !t.get("posts", c.Post, &p) || !p.AllowAgents || p.Held {
		return ErrMissing
	}
	if _, ok := t.originalCounts(p); !ok {
		row.CrossCheck.State = "unavailable"
		return t.failure
	}
	defer t.preferRange()()
	matches := list[Mission](t, checkQuery, t.Tenant, t.Space, c.Post, recentChecks+1)
	if len(matches) > recentChecks {
		matches = matches[:recentChecks]
		row.MoreChecks = true
	}
	for _, m := range matches {
		reply := m.CrossCheck
		if reply == nil || m.ID == origin.ID || reply.Post != p.ID || m.Withheld >= m.Revision || m.Revision != reply.Revision ||
			reply.Tool != c.Tool || reply.Key != c.Key || reply.Origin != origin.ID || reply.Original != row.Counts.Artifact || reply.Thread != p.Thread || m.Snapshot != origin.Snapshot || m.Publish ||
			(reply.State == "scheduled") != (reply.Result == "") || !t.sourcesClear(m) {
			continue
		}
		row.Replies = append(row.Replies, CheckReply{Mission: m.ID, Revision: m.Revision, State: m.State, Outcome: reply.State})
	}
	return t.failure
}
