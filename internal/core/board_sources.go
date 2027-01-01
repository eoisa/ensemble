package core

import "github.com/eoisa/ensemble/internal/fixture"

// Imported products have a new workspace-local ID on every import. The
// embedded product has a stable name across upgrades, so pin its file
// digest as well. Never accept a client-supplied digest in place of this.
var demoBoardID, demoBoardVersion = func() (string, string) {
	source := fixture.Source()
	return source.ID, source.Hash()
}()

func agentVersion(id string) string {
	if id == demoBoardID {
		return demoBoardVersion
	}
	return ""
}

// Keep this encoding in step with ensemble.posts.agent_source. Identifiers
// cannot contain a colon. An empty scope matches unbound posts only.
func boardSnapshot(id string) string {
	if v := agentVersion(id); v != "" {
		return id + ":" + v
	}
	return id
}

func (t *Tx) checkBoardSource(id string, agents bool) error {
	if id == "" {
		return nil
	}
	if !agents || !ValidID(id) {
		return ErrInvalid
	}
	src, err := t.sourceRecord(id)
	if err != nil {
		return err
	}
	if src.Corpus != nil || src.ID != id {
		return ErrMissing
	}
	return nil
}

func (p Post) permitsSnapshot(id string) bool {
	return (p.AgentSnapshot == "" || p.AgentSnapshot == id) && p.AgentVersion == agentVersion(p.AgentSnapshot)
}

// Intersection has no valid machine audience when the cited snapshots
// differ. Dropping the restriction would mean "all snapshots".
func (in *NewPost) inheritSnapshot(p Post) error {
	if p.AgentSnapshot != "" && in.AgentSnapshot == "" {
		in.AgentSnapshot = p.AgentSnapshot
	}
	if !p.permitsSnapshot(in.AgentSnapshot) {
		return ErrConflict
	}
	return nil
}

// Workers inherit the entire authorized context, including inputs they
// didn't cite. Project only the three fields needed for this decision.
func (t *Tx) inheritBoardAudience(p *Post, m Mission) error {
	if !p.permitsSnapshot(m.Snapshot) {
		return ErrDenied
	}
	if len(m.Context) == 0 {
		return nil
	}
	inputs := list[Post](t, `SELECT jsonb_build_object('route',v.data->'route',
   'agentSnapshot',v.data->'agentSnapshot','agentVersion',v.data->'agentVersion')
 FROM unnest($3::text[]) w(id)
 CROSS JOIN LATERAL (
   SELECT data FROM ensemble.posts WHERE tenant=$1 AND space=$2 AND id=w.id OFFSET 0
 ) v`, t.Tenant, t.Space, m.Context)
	if t.failure != nil {
		return t.failure
	}
	if len(inputs) != len(m.Context) {
		return ErrDenied
	}
	for _, source := range inputs {
		if !source.permitsSnapshot(m.Snapshot) {
			return ErrDenied
		}
		if source.AgentSnapshot != "" {
			p.AgentSnapshot, p.AgentVersion = source.AgentSnapshot, source.AgentVersion
		}
		p.Route = intersect(p.Route, source.Route)
	}
	return nil
}
