package core

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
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

// Positive bigint keys with bit 62 set cannot overlap the migration
// number, negative admission slots or two-integer writer locks. An
// accidental match can at most interrupt a call. It cannot change a grant.
func (s Scope) stopKey(target string) int64 {
	key := sha256.Sum256([]byte("ensemble.stop\x00" + s.Tenant + "\x00" + s.Space + "\x00" + target))
	return int64(binary.BigEndian.Uint64(key[:8])>>2) | (1 << 62)
}

// Hold both hints only during an authorized command, after the workspace
// writer lock. Neither side waits on a hint. A contended reader may
// delay cancellation until the durable stop. If the command rolls back,
// cancellation may already have reached local clients. Grant validation,
// billing and reconciliation still run against the committed state.
func (t *Tx) signalStop(target string) {
	t.exec("SELECT pg_try_advisory_xact_lock($1::bigint),pg_try_advisory_xact_lock($2::bigint)", t.stopKey("gate"), t.stopKey(target))
}

// The common path takes a single shared lock per workspace transaction,
// even with 512 unrelated active missions. Only a contended gate warrants
// inspecting the held intent keys. Keep the lookup in a scalar CASE so
// pg_locks is never scanned on the ordinary path and at most once on stop.
const watchList = `SELECT w.i FROM unnest($1::text[],$2::integer[],$3::integer[],$4::text[])
        WITH ORDINALITY AS w(id,revision,generation,state,i) `
const committedStop = `(SELECT data->>'state'=w.state AND (data->>'revision')::int=w.revision
           AND (data->>'generation')::int=w.generation AND (data->>'expires')::timestamptz>$7
         FROM ensemble.missions WHERE tenant=$5 AND space=$6 AND id=w.id) IS NOT TRUE`

const checkWatches = `WITH intent AS MATERIALIZED (
  SELECT CASE WHEN pg_try_advisory_xact_lock_shared($8::bigint) THEN '{}'::bigint[]
  ELSE ARRAY(
    SELECT (classid::bigint << 32) | objid::bigint
    FROM pg_catalog.pg_locks
    WHERE locktype='advisory' AND mode='ExclusiveLock' AND granted AND objsubid=1
      AND database=(SELECT oid FROM pg_catalog.pg_database WHERE datname=current_database())
      AND ((classid::bigint << 32) | objid::bigint) = ANY($9::bigint[])
  ) END AS keys
)
` + watchList + `CROSS JOIN intent
      WHERE ($9::bigint[])[1] = ANY(intent.keys) OR ($9::bigint[])[w.i::int+1] = ANY(intent.keys)
      OR ` + committedStop

// Revoked is a read-only cancellation hint for the process that already
// holds the assignments. No clock is extended and no bill is touched.
// The caller supplies its distinct watches, bounded by the process limit.
func (s *Store) Revoked(ctx context.Context, scope Scope, watches []Watch) ([]Watch, error) {
	if len(watches) < 1 || len(watches) > MaxPoolSlots {
		return nil, ErrInvalid
	}
	ids := make([]string, len(watches))
	revisions := make([]int32, len(watches))
	generations := make([]int32, len(watches))
	states := make([]string, len(watches))
	keys := make([]int64, len(watches)+1)
	keys[0] = scope.stopKey("freeze")
	for i, k := range watches {
		if k.Mission == "" || k.Revision <= 0 || k.Generation <= 0 || k.Revision > 1<<31-1 || k.Generation > 1<<31-1 {
			return nil, ErrInvalid
		}
		ids[i], revisions[i], generations[i] = k.Mission, int32(k.Revision), int32(k.Generation)
		keys[i+1] = scope.stopKey("mission:" + k.Mission)
		states[i] = "running"
		if k.Publishing {
			states[i] = "publishing"
		}
	}
	var stopped []Watch
	err := s.run(ctx, Principal{Scope: scope}, txRead, func(t *Tx) error {
		if t.Workspace.Frozen {
			stopped = slices.Clone(watches)
			return nil
		}
		// Correlated probes bind all three key columns. A missing row or an
		// earlier generation cannot be mistaken for an active mission.
		query := watchList + "WHERE " + committedStop
		args := []any{ids, revisions, generations, states, t.Tenant, t.Space, t.Now}
		if s.stopHints {
			query = checkWatches
			args = append(args, scope.stopKey("gate"), keys)
		}
		rows, err := t.db.Query(ctx, query, args...)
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
