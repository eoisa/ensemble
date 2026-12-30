package core

import (
	"context"
	"slices"
)

// Watch identifies one generation of model/tool or publication work.
// It conveys no authority. The dispatch, renewal, settlement and external
// write checks remain mandatory regardless of the observation.
type Watch struct {
	Mission              string
	Revision, Generation int
	Publishing           bool
}

// Revoked is a read-only cancellation hint for the process that already
// holds the assignments. No clock is extended and no bill is touched.
// The caller supplies its distinct watches, bounded by the process limit.
func (s *Store) Revoked(ctx context.Context, scope Scope, watches []Watch) ([]Watch, error) {
	if len(watches) < 1 || len(watches) > 512 {
		return nil, ErrInvalid
	}
	ids := make([]string, len(watches))
	revisions := make([]int32, len(watches))
	generations := make([]int32, len(watches))
	states := make([]string, len(watches))
	for i, k := range watches {
		if k.Mission == "" || k.Revision <= 0 || k.Generation <= 0 || k.Revision > 1<<31-1 || k.Generation > 1<<31-1 {
			return nil, ErrInvalid
		}
		ids[i], revisions[i], generations[i] = k.Mission, int32(k.Revision), int32(k.Generation)
		states[i] = "running"
		if k.Publishing {
			states[i] = "publishing"
		}
	}
	var stopped []Watch
	err := s.run(ctx, Principal{Scope: scope}, false, false, func(t *Tx) error {
		if t.Workspace.Frozen {
			stopped = slices.Clone(watches)
			return nil
		}
		// Correlated probes bind all three key columns. A missing row or an
		// earlier generation cannot be mistaken for an active mission.
		rows, err := t.db.Query(ctx, `SELECT w.i FROM unnest($1::text[],$2::integer[],$3::integer[],$4::text[])
        WITH ORDINALITY AS w(id,revision,generation,state,i)
      WHERE (SELECT data->>'state'=w.state AND (data->>'revision')::int=w.revision
           AND (data->>'generation')::int=w.generation AND (data->>'expires')::timestamptz>$7
         FROM isa.missions WHERE tenant=$5 AND space=$6 AND id=w.id) IS NOT TRUE`,
			ids, revisions, generations, states, t.Tenant, t.Space, t.Now)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var i int
			if err = rows.Scan(&i); err != nil {
				return err
			}
			if i < 1 || i > len(watches) {
				return ErrInvalid
			}
			stopped = append(stopped, watches[i-1])
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return stopped, nil
}
