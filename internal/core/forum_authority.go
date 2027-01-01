package core

import "slices"

// ForumAuthority records the assignment at issue time. It is an audit
// receipt only. Posting still requires the live task, thread and policy.
type ForumAuthority struct {
	Owner  string               `json:"owner"`
	Thread string               `json:"thread"`
	Chain  []DeliveryAssignment `json:"chain"`
	Grant  Grant                `json:"grant"`
}

// Limit the receipt to assignments that can use the forum. Cache shared
// parents within one mission's admission batch. No lookups or additional
// evidence are needed for evaluations or other non-forum assignments.
func (t *Tx) forumAuthority(m Mission, x Task, parents map[string]Task) *ForumAuthority {
	if !m.Forum || m.Topic == "" || m.Owner == "" || m.ID == "" ||
		x.Depth < 1 || x.Depth > MaxDepth {
		return nil
	}
	a := ForumAuthority{Owner: m.Owner, Thread: m.Topic, Grant: x.Grant}
	a.Grant.Delegate = slices.Clone(x.Grant.Delegate)
	for {
		if x.Mission != m.ID || x.Revision != m.Revision || x.ID == "" || !x.Grant.Forum {
			return nil
		}
		a.Chain = append(a.Chain, DeliveryAssignment{ID: x.ID, Role: x.Role, Depth: x.Depth})
		if x.Depth == 1 {
			if x.Role != "lead" || x.Parent != "" {
				return nil
			}
			slices.Reverse(a.Chain)
			return &a
		}
		if x.Parent == "" || x.Role == "lead" {
			return nil
		}
		p, ok := parents[x.Parent]
		if !ok {
			if !t.get("tasks", x.Parent, &p) {
				return nil
			}
			parents[x.Parent] = p
		}
		if p.ID != x.Parent || p.Depth != x.Depth-1 || !p.Grant.Plan ||
			!slices.Contains(p.Grant.Delegate, x.Role) {
			return nil
		}
		x = p
	}
}
