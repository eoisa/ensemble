package core

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/workset"
)

// Insert an entire wave without committing it. Background ANALYZE cannot
// see the new rows yet. The receipt and lease for a job have distinct IDs.
func seedPaceWave(tx *Tx, id string, n int, firstChange string) (Mission, error) {
	missing := firstChange == "missing"
	if missing || firstChange == "" {
		firstChange = "{}"
	}
	m, err := tx.Mission(id)
	if err != nil {
		return Mission{}, err
	}
	m.Corpus.Jobs = n
	m.Corpus.Cases = n * 192
	m.Corpus.JobSeconds = 3600
	m.Partial = &MatrixProgress{At: tx.Now, Cases: 96 * n, Jobs: n}
	m.Slots = n
	m.Tally = nil
	tx.putMission(&m)
	restore := tx.preferRange()
	defer restore()
	for first := 1; first <= n; first += MaxBatch {
		end := min(n, first+MaxBatch-1)
		entries := make([]workset.Entry, 0, end-first+1)
		for number := first; number <= end; number++ {
			shard, ok := m.Corpus.Shard(number)
			if !ok {
				return Mission{}, ErrInvalid
			}
			entries = append(entries, shard.Entry())
		}
		tx.exec(`INSERT INTO ensemble.exposures(tenant,space,id,data)
 SELECT $1,$2,'attempt_'||(b->>'number'),$3::jsonb||jsonb_build_object(
   'id','attempt_'||(b->>'number'),'attempt','attempt_'||(b->>'number'),
   'task','worker_'||(b->>'number'),'pack',b)||
   CASE WHEN b->>'number'='1' THEN $5::jsonb ELSE '{}'::jsonb END
 FROM jsonb_array_elements($4::jsonb) b WHERE NOT $6::boolean OR b->>'number'<>'1'`, tx.Tenant, tx.Space,
			Exposure{Mission: id, Revision: m.Revision, At: tx.Now.Add(-25 * time.Minute), Provider: m.CheckProvider(), Executor: "process", PoolTag: tx.poolTag}, entries, firstChange, missing)
		tx.exec(`INSERT INTO ensemble.tasks(tenant,space,id,mission,data)
 SELECT $1,$2,'worker_'||n,$3,$4::jsonb||jsonb_build_object(
   'id','worker_'||n,'attempt','attempt_'||n,'epoch',1)
 FROM generate_series($5::int,$6::int) n`, tx.Tenant, tx.Space, id,
			Task{Mission: id, State: "running", Role: "analyst", Revision: m.Revision, Until: tx.Now.Add(Lease), Partial: 96, Created: tx.Now, ReadyAt: tx.Now}, first, end)
		if tx.failure != nil {
			return Mission{}, tx.failure
		}
	}
	return m, tx.failure
}

func TestMatrixPaceBurst(t *testing.T) {
	if os.Getenv("ENSEMBLE_SCALE_TEST") != "yes" {
		t.Skip("use make pace-drill")
	}
	const n = 28000
	s := database(t)
	p := seed(t, s)
	id, _ := registerMatrix(t, s, p)
	mustWrite(t, s, p, func(tx *Tx) error {
		m, err := seedPaceWave(tx, id, n, "")
		if err != nil {
			return err
		}
		var calls []string
		getPrefs := func() string {
			var v string
			tx.read(`SELECT concat_ws(',',current_setting('enable_seqscan'),current_setting('enable_bitmapscan'),current_setting('enable_sort'),current_setting('jit'))`, &v)
			return v
		}
		prefs := getPrefs()
		reads := func() int64 {
			var v int64
			tx.read(`SELECT coalesce(sum(coalesce(seq_tup_read,0)+coalesce(idx_tup_fetch,0)),0)::bigint FROM pg_stat_xact_user_tables
    WHERE schemaname='ensemble' AND relname IN ('live_leases','exposures')`, &v)
			return v
		}
		for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
			tx.exec("SELECT set_config('plan_cache_mode',$1,true)", mode)
			old := reads()
			start := time.Now()
			r, err := tx.MatrixPace(m)
			if err != nil {
				return fmt.Errorf("%s after %v: %w", mode, time.Since(start), err)
			}
			elapsed := time.Since(start)
			delta := reads() - old
			if delta < 2*n || delta > 6*n || getPrefs() != prefs {
				return fmt.Errorf("unexpected reads or changed plan settings in %s, rows %d", mode, delta)
			}
			if r.Unexpired != n || r.Assessed != n || r.Behind != 0 || r.Expired != 0 || r.Reported != m.Partial.Cases ||
				r.Progress == nil || *r.Progress != (PageFractions{5000, 5000, 5000}) || r.Unassigned != 0 {
				return fmt.Errorf("incorrect sample %+v", r)
			}
			calls = append(calls, fmt.Sprintf("%s · %v · %d lease and receipt rows read", mode, elapsed, delta))
			if r.Pools != nil {
				return errors.New("ordinary pace includes pool attribution")
			}
			old = reads()
			start = time.Now()
			g, err := tx.PoolPace(m)
			elapsed = time.Since(start)
			delta = reads() - old
			if err != nil || delta < 2*n || delta > 6*n || getPrefs() != prefs || g.Pools == nil || g.Pools.Count != 1 || len(g.Pools.Rows) != 1 || g.Pools.Other != nil || g.Pools.Expiring != 0 || g.Pools.Seconds != 10 {
				return fmt.Errorf("invalid grouped sample %v rows %d error %v", g.Pools, delta, err)
			}
			for _, p := range g.Pools.Rows {
				if p.Tag != tx.poolTag || p.Unexpired != n || p.Assessed != n || p.Expired+p.Behind+p.NoPage != 0 || p.Median == nil || *p.Median != 5000 {
					return fmt.Errorf("invalid pool %+v", p)
				}
			}
			g.Pools = nil
			if !reflect.DeepEqual(g, r) {
				return errors.New("grouping changed the overall result")
			}
			calls = append(calls, fmt.Sprintf("%s grouped · %v · %d lease and receipt rows read", mode, elapsed, delta))
		}
		t.Log(calls)
		return tx.failure
	})
}

// Never drop a lease lacking a matching exposure. A missing receipt is an
// integrity error even when no pages have been reported yet.
func TestMatrixPaceReceiptIdentity(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id, _ := registerMatrix(t, s, p)
	rollback := errors.New("discard synthetic mismatch")
	for _, change := range []string{"", `{"mission":"other"}`, `{"revision":7}`, `{"task":"worker_2"}`, `{"attempt":"attempt_9"}`, `{"provider":"other"}`, `{"pack":null}`, `{"pack":{"number":4}}`, "missing"} {
		err := s.Write(t.Context(), p, func(tx *Tx) error {
			m, err := seedPaceWave(tx, id, 3, change)
			if err != nil {
				return err
			}
			_, err = tx.MatrixPace(m)
			if change == "" && err != nil || change != "" && !errors.Is(err, ErrConflict) {
				t.Fatalf("unhandled receipt %q: %v", change, err)
			}
			return rollback
		})
		if !errors.Is(err, rollback) {
			t.Fatal(change, err)
		}
	}
}
