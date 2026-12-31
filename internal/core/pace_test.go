package core

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"testing"
	"time"
)

func TestMatrixPaceWarnings(t *testing.T) {
	now := time.Now()
	s := paceSample{MatrixPace: MatrixPace{At: now, JobSeconds: 100, Jobs: 12, Graded: 2}}
	// At 60s, compare with 50% after allowing one check-in. Four complete
	// pages plus one of grace exactly meet that threshold on ten pages.
	for _, row := range []struct {
		age, count, partial int
		stale               bool
	}{
		{60, 960, 384, false},
		{60, 960, 288, false},
		{60, 960, 0, false},
		{110, 960, 864, false},
		{25, 960, 0, false},
		{40, 96, 0, false},
		{80, 960, 480, true},
	} {
		expiry := now.Add(time.Second)
		if row.stale {
			expiry = now
		}
		if err := s.add(now.Add(-time.Duration(row.age)*time.Second), expiry, row.count, row.partial); err != nil {
			t.Fatal(err)
		}
	}
	r, err := s.finish()
	if err != nil || r.Behind != 2 || r.PastBudget != 1 || r.Assessed != 4 || r.Unexpired != 6 || r.NoPage != 3 || r.Expired != 1 || r.Unassigned != 3 || r.OldestMS != 110000 ||
		r.AssignedCases != 4896 || r.Reported != 1536 || r.Progress == nil || *r.Progress != (PageFractions{0, 0, 9000}) {
		t.Fatal(r, err)
	}
	for _, n := range []int{-1, 95, 960} {
		if !errors.Is(s.add(now, now.Add(time.Second), 960, n), ErrConflict) {
			t.Fatal(n)
		}
	}
	e := paceSample{MatrixPace: MatrixPace{At: now, JobSeconds: 3600, Jobs: 1}}
	if err := e.add(now.Add(-time.Hour), now.Add(time.Second), 4_000_000, 0); err != nil {
		t.Fatal(err)
	}
	if r, err := e.finish(); err != nil || r.Behind != 1 || r.PastBudget != 1 {
		t.Fatal(r, err)
	}
}

func TestMatrixPaceAccess(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id, _ := registerMatrix(t, s, p)
	read := func(as Principal, want error) {
		t.Helper()
		err := s.View(t.Context(), as, func(tx *Tx) error {
			m, err := tx.Mission(id)
			if err != nil {
				return err
			}
			r, err := tx.MatrixPace(m)
			if err == nil && (r.Unassigned != 4 || r.Unexpired != 0 || r.Progress != nil) {
				t.Fatal(r)
			}
			return err
		})
		if !errors.Is(err, want) {
			t.Fatalf("pace for %s got %v want %v", as.User, err, want)
		}
	}
	read(p, nil)
	read(Principal{p.Scope, "zoe"}, nil)
	read(Principal{p.Scope, "sam"}, ErrDenied)
	read(seed(t, s), ErrMissing)
	runCommand(t, s, p, id, Control{Action: "pause"})
	read(p, ErrMissing)
}

func TestMatrixPaceRecordedWindow(t *testing.T) {
	raw, err := os.ReadFile("../../docs/results/pace-window.psv.gz")
	if err != nil {
		t.Fatal(err)
	}
	z, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	b, err := io.ReadAll(io.LimitReader(z, 2<<20))
	if err != nil || Digest(b) != "a963cdab8dc5538bd956cfe7de828fd2fcf674124ebf244a3941eaaccd31ea14" {
		t.Fatal("different clock sample", err)
	}
	now := time.UnixMilli(1798746851512)
	sample := paceSample{MatrixPace: MatrixPace{At: now, JobSeconds: 3600, Jobs: 30000, Graded: 9}}
	const total = 68719476736
	last := 0
	for _, line := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		var stamp, age, renew int64
		var i, n, partial int
		if _, err := fmt.Sscanf(string(line), "%d|%d|%d|%d|%d|%d", &stamp, &i, &n, &partial, &age, &renew); err != nil ||
			stamp != now.UnixMilli() || i <= last || i > 30000 || int64(n) != int64(i)*total/30000-int64(i-1)*total/30000 ||
			age < 0 || age > 3600000 || renew <= 0 || renew > Lease.Milliseconds() {
			t.Fatal("invalid job", i, err)
		}
		if err := sample.add(now.Add(-time.Duration(age)*time.Millisecond), now.Add(time.Duration(renew)*time.Millisecond), n, partial); err != nil {
			t.Fatal(i, err)
		}
		last = i
	}
	r, err := sample.finish()
	if err != nil || r.Unexpired != 28000 || r.Unassigned != 1991 || r.NoPage != 0 || r.Expired != 0 || r.Assessed != 27998 || r.Behind != 27473 || r.PastBudget != 0 ||
		r.Reported != 41429393632 || r.AssignedCases != 64138178289 || r.OldestMS != 2420621 || r.Progress == nil || *r.Progress != (PageFractions{6376, 6453, 6526}) {
		t.Fatal("wrong reading", r, err)
	}
}
