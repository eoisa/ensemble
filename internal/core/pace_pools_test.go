package core

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestMatrixPoolBreakdown(t *testing.T) {
	now := time.Now()
	m := MatrixPace{At: now, JobSeconds: 100}
	groups := poolSamples{}
	add := func(tag string, until time.Duration, partial int) {
		t.Helper()
		if err := groups.add(tag, m, now.Add(-80*time.Second), now.Add(until), 960, partial); err != nil {
			t.Fatal(err)
		}
	}
	label := func(i int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", i) }
	if err := groups.add("operator-login", m, now.Add(-time.Minute), now.Add(Lease), 960, 96); !errors.Is(err, ErrConflict) {
		t.Fatal("unrecognized pool label", err)
	}
	add("shared", 0, 96)
	add("", 10*time.Second, 768)
	add(label(7), 10*time.Second+1, 0)
	add(label(7), 30*time.Second, 576)
	r := groups.finish()
	if r.Count != 3 || len(r.Rows) != 3 || r.Expiring != 1 || r.Seconds != 10 || r.Other != nil {
		t.Fatal(r)
	}
	if r.Rows[0].FirstDueMillis != nil || r.Rows[2].FirstDueMillis != nil ||
		r.Rows[1].FirstDueMillis == nil || *r.Rows[1].FirstDueMillis != 10000 {
		t.Fatalf("first deadline is only present on expiring leases: %+v", r.Rows)
	}
	if p := r.Rows[0]; p.Tag != "shared" || p.Expired != 1 || p.NoPage != 0 || p.Unexpired != 0 || p.Median != nil || p.Expiring != 0 {
		t.Fatal(p)
	}
	if p := r.Rows[1]; p.Tag != "legacy" || p.Expired != 0 || p.Expiring != 1 || p.Unexpired != 1 || p.Median == nil || *p.Median != 8000 {
		t.Fatal(p)
	}
	if p := r.Rows[2]; p.Tag != label(7) || p.NoPage != 1 || p.Expiring != 0 || p.Behind != 1 || p.Assessed != 2 || p.Median == nil || *p.Median != 0 {
		t.Fatal(p)
	}
	for i := 100; i < 100+shownPools; i++ {
		add(label(i), Lease, 864)
	}
	r = groups.finish()
	if len(r.Rows) != shownPools || r.Count != shownPools+3 || r.Rows[3].Tag != label(100) || r.Other == nil || r.Other.Tag != "" || r.Other.Unexpired != 3 || r.Other.Median == nil || *r.Other.Median != 9000 {
		t.Fatal(r)
	}
}

func TestMatrixPoolFirstDue(t *testing.T) {
	now := time.Now()
	m := MatrixPace{At: now, JobSeconds: 100}
	groups := poolSamples{}
	add := func(id int, remaining time.Duration) {
		t.Helper()
		tag := fmt.Sprintf("00000000-0000-4000-8000-%012d", id)
		if err := groups.add(tag, m, now.Add(-80*time.Second), now.Add(remaining), 960, 96); err != nil {
			t.Fatal(err)
		}
	}
	for i := range shownPools {
		add(i, 8*time.Second)
		add(i, 4999*time.Microsecond)
		add(i, 9*time.Second)
	}
	// Single expiring jobs rank below three. Do not lose their first
	// deadline when the individual tags are collapsed into one row.
	add(shownPools, time.Second)
	add(shownPools+1, 900*time.Microsecond)
	add(shownPools+2, Lease)
	r := groups.finish()
	if r.Other == nil || r.Other.Expiring != 2 || r.Other.FirstDueMillis == nil || *r.Other.FirstDueMillis != 0 {
		t.Fatal(r.Other)
	}
	for _, row := range r.Rows {
		if row.Expiring != 3 || row.FirstDueMillis == nil || *row.FirstDueMillis != 4 {
			t.Fatal(row)
		}
	}
}

func TestMatrixPoolAccess(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id, _ := registerMatrix(t, s, p)
	read := func(as Principal, own bool, want error) {
		t.Helper()
		err := s.View(t.Context(), as, func(tx *Tx) error {
			m, err := tx.Mission(id)
			if err != nil {
				return err
			}
			if own {
				m.Owner = as.User
				simple, err := tx.MatrixPace(m)
				if err != nil || simple.Pools != nil {
					t.Fatal("owner should still see only ordinary pace", err)
				}
			}
			response, err := tx.PoolPace(m)
			if err == nil && (response.Pools == nil || response.Pools.Count != 0 || response.Pools.Rows == nil || response.Unassigned != 4) {
				t.Fatal(response)
			}
			return err
		})
		if !errors.Is(err, want) {
			t.Fatalf("pool pace for %s got %v want %v", as.User, err, want)
		}
	}
	read(p, false, nil)
	read(Principal{p.Scope, "zoe"}, false, nil)
	read(Principal{p.Scope, "sam"}, true, ErrDenied)
	read(Principal{p.Scope, "sam"}, false, ErrDenied)
	read(seed(t, s), false, ErrMissing)
	runCommand(t, s, p, id, Control{Action: "pause"})
	read(p, false, ErrMissing)
}
