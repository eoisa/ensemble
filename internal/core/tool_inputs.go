package core

import "slices"

// ToolFact is an entire host-formatted row. It is never inferred from an
// agent's text, a truncated excerpt, a forum quote or a previous revision.
type ToolFact struct {
	Artifact string `json:"artifact"`
	Body     string `json:"body"`
}

type ToolRead struct {
	Artifact string `json:"artifact"`
	Digest   string `json:"sha256"`
	Bytes    int    `json:"bytes"`
}

func (f ToolFact) Receipt() ToolRead {
	return ToolRead{Artifact: f.Artifact, Digest: Digest([]byte(f.Body)), Bytes: len(f.Body)}
}

func (m Mission) fact(a Artifact) (ToolFact, bool) {
	if a.Tool == nil || a.Kind != "tool" || a.Mission != m.ID || a.Revision != m.Revision || !ValidID(a.ID) {
		return ToolFact{}, false
	}
	p := a.Tool
	for _, g := range m.Tools {
		if g.Input != p.Input || g.Result != a.ID || g.Revision != m.Revision || g.Task != a.Task || g.ID != p.ID || p.ToolSpec.Digest() != g.ID || g.Attempts != p.Attempt ||
			g.RequestedBy != p.RequestedBy || g.RequesterRole != p.RequesterRole || g.Parent != p.Parent || a.Hash != p.ID || a.Base != p.Source {
			continue
		}
		body, err := g.Format(p.ToolResult)
		if err == nil && body == a.Body {
			return ToolFact{Artifact: a.ID, Body: body}, true
		}
	}
	return ToolFact{}, false
}

func (j Job) ToolFacts() []ToolFact {
	var result []ToolFact
	if len(j.Mission.Tools) == 0 || !j.Task.Grant.Read || j.Task.Role == "reviewer" || j.Task.Role == "verifier" || j.Task.FirstObservation(j.Mission) {
		return nil
	}
	for _, a := range j.Artifacts {
		if fact, ok := j.Mission.fact(a); ok {
			result = append(result, fact)
		}
	}
	return result
}

func (r ModelRequest) validTools(j Job, in Exposure) (int, bool) {
	if len(r.Tools) == 0 {
		return 0, true
	}
	if len(r.Tools) > MaxTools || len(r.Tools) > len(in.Artifacts) {
		return 0, false
	}
	facts := j.ToolFacts()
	seen := map[string]bool{}
	size := 0
	for _, v := range r.Tools {
		if seen[v.Artifact] || !slices.Contains(in.Artifacts, v.Artifact) || !slices.ContainsFunc(facts, func(f ToolFact) bool { return f.Receipt() == v }) {
			return 0, false
		}
		seen[v.Artifact] = true
		size += v.Bytes
	}
	return size, true
}

func (t *Tx) appendTools(m Mission, request ModelRequest, in Exposure, lines, refs []string) ([]string, []string, error) {
	for i, v := range request.Tools {
		var a Artifact
		if !slices.Contains(in.Artifacts, v.Artifact) || !t.get("artifacts", v.Artifact, &a) {
			return nil, nil, ErrDenied
		}
		fact, ok := m.fact(a)
		if !ok || fact.Receipt() != v {
			return nil, nil, ErrDenied
		}
		if i == 0 {
			lines = append(lines, "Approved analysis of the original workspace data")
		}
		lines = append(lines, fact.Body)
		refs = append(refs, v.Artifact)
	}
	return lines, refs, t.failure
}
