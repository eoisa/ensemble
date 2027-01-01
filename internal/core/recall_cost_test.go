package core

import (
	"errors"
	"os"
	"slices"
	"testing"
	"time"
)

// Run this identical client against both revisions. Only scripts/residents
// supplies the dedicated cluster required for an isolated WAL measurement.
func TestRecallCost(t *testing.T) {
	if os.Getenv("ENSEMBLE_STOP_COST") != "private" {
		t.Skip("use make recall-cost")
	}
	s := database(t)
	p, q := seed(t, s), seed(t, s)
	id, peer := scaleMission(t, s, p), makeMission(t, s, q, 100, false)
	seedTree(t, s, p, id, "running")
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.View(ctx, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		if tx.counts(m).Leased != 35000 {
			return errors.New("wrong initial lease count")
		}
		return nil
	}))
	wal := func() int64 {
		var n int64
		check(s.Pool.QueryRow(ctx, `SELECT pg_wal_lsn_diff(pg_current_wal_insert_lsn(),'0/0')::bigint`).Scan(&n))
		return n
	}
	read := func() time.Duration {
		start := time.Now()
		check(s.View(ctx, q, func(tx *Tx) error {
			m, err := tx.Mission(peer)
			if err != nil || m.Owner != q.User || tx.Head() == 0 {
				return errors.New("unexpected peer mission")
			}
			return nil
		}))
		return time.Since(start)
	}
	for range 20 {
		read()
	}
	// Use the same closed loop in both conditions. Keep all samples that
	// actually finished while the control transaction was still running.
	quiet := make([]time.Duration, 1000)
	for i := range quiet {
		quiet[i] = read()
	}
	type outcome struct {
		start, finish time.Time
		err           error
	}
	ready := make(chan struct{})
	done := make(chan outcome, 1)
	before := wal()
	go func() {
		start := time.Now()
		err := s.Intervene(ctx, p, func(tx *Tx) error {
			close(ready)
			_, err := tx.Safety(SafetyChange{Action: "freeze", Reason: "End of synthetic test"})
			return err
		})
		done <- outcome{start, time.Now(), err}
	}()
	select {
	case <-ready:
	case result := <-done:
		t.Fatal("never started", result.err)
	case <-time.After(5 * time.Second):
		t.Fatal("writer timeout")
	}
	var busy []time.Duration
	var result outcome
	for {
		elapsed := read()
		select {
		case result = <-done:
		default:
			busy = append(busy, elapsed)
			continue
		}
		break
	}
	check(result.err)
	size := wal() - before
	if len(busy) < 1000 || size <= 0 {
		t.Fatal("insufficient samples", len(busy), size)
	}
	check(s.View(ctx, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		if m.State != "paused" || tx.counts(m).Leased != 0 || !tx.Workspace.Frozen {
			return errors.New("incomplete freeze")
		}
		return nil
	}))
	if admission(t, s, p, 0) {
		t.Fatal("post-freeze admission")
	}
	p95 := func(values []time.Duration) time.Duration {
		slices.Sort(values)
		return values[(len(values)*95+99)/100-1]
	}
	t.Logf("stop-cost ns=%d wal=%d quiet=%d busy=%d n=%d", result.finish.Sub(result.start).Nanoseconds(), size, p95(quiet), p95(busy), len(busy))
}
