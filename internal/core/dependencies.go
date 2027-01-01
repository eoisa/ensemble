package core

import (
	"slices"
)

// A prerequisite orders two assignments created together. Its output is a
// reference to immutable evidence. No grant, parent, or owner is inherited.
type Prerequisite struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Evidence string `json:"evidence,omitempty"`
	Check    string `json:"check,omitempty"`
}

// Names are local to one proposed fork. There is no operation that points at
// a live task in a different branch, generation, or workspace. A coordinator
// can order two entire subtrees by ordering their new roots.
func linkTeam(team []Task, after map[string][]string) error {
	if len(after) == 0 {
		return nil
	}
	if len(after) > len(team) {
		return invalid("only name assignments from this team")
	}
	byName := make(map[string]int, len(team))
	for i, x := range team {
		byName[x.Name] = i
	}
	for name, needs := range after {
		if _, ok := byName[name]; !ok || len(needs) == 0 || len(needs) >= len(team) {
			return invalid("use a nonempty list of other tasks in this team")
		}
	}
	// Validate every edge before modifying any record. Task count is capped at
	// 40, so even the longest valid chain has a small, known recursion depth.
	visiting := make([]bool, len(team))
	done := make([]bool, len(team))
	var visit func(int) error
	visit = func(i int) error {
		if visiting[i] {
			return invalid("a team cannot contain a dependency cycle")
		}
		if done[i] {
			return nil
		}
		visiting[i] = true
		seen := map[int]bool{}
		for _, name := range after[team[i].Name] {
			prev, ok := byName[name]
			if !ok || seen[prev] {
				return invalid("a prerequisite must name one unique teammate")
			}
			seen[prev] = true
			if err := visit(prev); err != nil {
				return err
			}
		}
		visiting[i] = false
		done[i] = true
		return nil
	}
	for i := range team {
		if err := visit(i); err != nil {
			return err
		}
	}
	for i, x := range team {
		for _, name := range after[x.Name] {
			prev := byName[name]
			team[i].State = "pending"
			team[i].Needs = append(team[i].Needs, Prerequisite{ID: team[prev].ID, Name: name})
			team[prev].Enables = append(team[prev].Enables, x.ID)
		}
	}
	return nil
}

func (t *Tx) prerequisites(x Task, cache map[string]Task) ([]Prerequisite, bool) {
	if len(x.Needs) == 0 {
		return nil, true
	}
	if x.Parent == "" || len(x.Needs) >= 40 {
		return nil, false
	}
	out := slices.Clone(x.Needs)
	for i, edge := range x.Needs {
		peer, ok := cache[edge.ID]
		if !ok {
			if !t.get("tasks", edge.ID, &peer) {
				return nil, false
			}
			if cache != nil {
				cache[peer.ID] = peer
			}
		}
		if peer.ID == x.ID || peer.ID != edge.ID || peer.Name != edge.Name || peer.Parent != x.Parent || peer.Revision != x.Revision || peer.Mission != x.Mission ||
			peer.Depth != x.Depth || peer.State != "accepted" || !slices.Contains(peer.Enables, x.ID) || peer.Record == "" {
			return nil, false
		}
		// A builder's submission alone cannot unlock the next stage. A completed
		// protected verdict is required, including a failure for a repair team.
		if peer.Artifact != "" && (peer.Record != peer.Artifact || peer.Check == "") {
			return nil, false
		}
		out[i].Evidence = peer.Record
		out[i].Check = peer.Check
	}
	return out, true
}

// Runs inside the same workspace transaction as acceptance. No wakeup can
// race ahead of the evidence or revive a superseded assignment.
func (t *Tx) unlock(m Mission, completed []Task) {
	var ids []string
	for _, x := range completed {
		ids = append(ids, x.Enables...)
	}
	if len(ids) == 0 || t.failure != nil {
		return
	}
	candidates := list[Task](t, `SELECT data FROM ensemble.tasks WHERE tenant=$1 AND space=$2 AND mission=$3
     AND task_revision=$4 AND worker_state='pending' AND id=ANY($5) ORDER BY id`, t.Tenant, t.Space, m.ID, m.Revision, ids)
	cache := map[string]Task{}
	var ready []Task
	var events []Event
	for _, x := range candidates {
		if needs, ok := t.prerequisites(x, cache); ok {
			x.Needs = needs
			x.State = "ready"
			x.ReadyAt = t.Now
			ready = append(ready, x)
			events = append(events, Event{Kind: "task.unlocked", Mission: m.ID, Subject: x.ID, Detail: x.Name, Actor: "ensemble-system"})
		}
	}
	if len(ready) > 0 {
		t.putTasks(m.ID, ready)
		t.batchEvents(m.ID, events)
	}
}
