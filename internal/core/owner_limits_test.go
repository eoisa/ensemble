package core

import (
	"errors"
	"sync"
	"testing"
)

func approveWorkers(t *testing.T, s *Store, p Principal, id string, slots int) {
	t.Helper()
	runCommand(t, s, p, id, Control{Action: "scale", Proposed: int64(slots), Text: "Review the next group"})
	for _, d := range inspect(t, s, p, id).Decisions {
		if d.State == "pending" && d.Kind == "scale" {
			mustWrite(t, s, p, func(tx *Tx) error { _, err := tx.Respond(d.ID, Response{Accept: true, Digest: d.Digest}); return err })
			return
		}
	}
	t.Fatal("missing review")
}

func occupyWorkers(t *testing.T, s *Store, p Principal, slots, count int) string {
	t.Helper()
	roles := make([]string, count)
	for i := range roles {
		roles[i] = "analyst"
	}
	id := forkMany(t, s, p, 500, roles...)
	if slots > 16 {
		approveWorkers(t, s, p, id, slots)
	}
	jobs, err := s.ClaimBatch(t.Context(), p.Scope, quote(0), count)
	if err != nil || len(jobs) != count {
		t.Fatalf("%d of %d workers: %v", len(jobs), count, err)
	}
	for _, j := range jobs {
		if j.Mission.ID != id {
			t.Fatal("unexpected work")
		}
	}
	return id
}

func TestOwnerNoLending(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	large := makeMission(t, s, p, 500, false)
	approveWorkers(t, s, p, large, 100)
	lead := take(t, s, p, 0)
	small := occupyWorkers(t, s, p, 16, 8)
	occupyWorkers(t, s, p, 16, 8)
	waiting := makeMission(t, s, p, 500, false)
	if f := readForecast(t, s, p, waiting); f.Free != 0 {
		t.Errorf("an unrelated grant freed %d unreviewed slots", f.Free)
	}
	if _, err := s.Claim(t.Context(), p.Scope, quote(0)); !errors.Is(err, ErrIdle) {
		t.Fatal("borrowed an unrelated grant", err)
	}
	// Another person has independent authority in the same workspace.
	peer := Principal{p.Scope, "sam"}
	other := makeMission(t, s, peer, 500, false)
	if got := take(t, s, p, 0).Mission.ID; got != other {
		t.Fatal(got)
	}
	runCommand(t, s, p, large, Control{Action: "pause"})
	if err := s.Complete(t.Context(), lead, Outcome{}); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	if f := readForecast(t, s, p, waiting); f.Free != 0 {
		t.Fatal(f.Free)
	}
	runCommand(t, s, p, small, Control{Action: "pause"})
	if f := readForecast(t, s, p, waiting); f.Free != 8 {
		t.Fatal(f.Free)
	}
	if got := take(t, s, p, 0).Mission.ID; got != waiting {
		t.Fatal(got)
	}
}

func TestOwnerIntermediateLimit(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	high := occupyWorkers(t, s, p, 100, 5)
	middle := occupyWorkers(t, s, p, 24, 12)
	small := occupyWorkers(t, s, p, 16, 10)
	// The next two unreviewed jobs fit under 16 and 24. A third would
	// leave 25 live after withdrawal of the 100-slot review.
	for id, want := range map[string]int{high: 73, middle: 2, small: 2} {
		if got := readForecast(t, s, p, id).Free; got != want {
			t.Errorf("got %d free, want %d", got, want)
		}
	}
	for range 4 {
		makeMission(t, s, p, 500, false)
	}
	var wg sync.WaitGroup
	accepted := make(chan Job, 4)
	for range 4 {
		wg.Go(func() {
			j, err := s.Claim(t.Context(), p.Scope, quote(0))
			if err == nil {
				accepted <- j
			} else if !errors.Is(err, ErrIdle) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if len(accepted) != 2 {
		t.Fatalf("admitted %d, want 2", len(accepted))
	}
	runCommand(t, s, p, high, Control{Action: "pause"})
	if f := readForecast(t, s, p, small); f.Free != 0 {
		t.Fatal(f.Free)
	}
	// A fresh decision can expand this mission's own scope. Reforecast
	// against its proposed ceiling, including all its existing leases.
	approveWorkers(t, s, p, small, 30)
	d := inspect(t, s, p, small)
	if len(d.Decisions) != 1 || d.Decisions[0].Forecast.Free != 6 || readForecast(t, s, p, small).Free != 6 {
		t.Fatal("forecast does not reflect the approved change")
	}
	if f := readForecast(t, s, p, middle); f.Free != 6 {
		t.Fatal(f.Free)
	}
}

func TestOwnerRemainingSubsets(t *testing.T) {
	// An independent check for every possible combination of active
	// missions that might still be running once an assignment starts.
	s := database(t)
	p := seed(t, s)
	type group struct {
		id          string
		slots, live int
	}
	var groups []group
	for _, g := range []group{{"", 100, 5}, {"", 24, 12}, {"", 16, 6}, {"", 16, 4}} {
		g.id = occupyWorkers(t, s, p, g.slots, g.live)
		groups = append(groups, g)
	}
	occupyWorkers(t, s, Principal{p.Scope, "sam"}, 16, 4)
	groups = append(groups, group{makeMission(t, s, p, 500, false), 16, 0})
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		for i, g := range groups {
			m, err := tx.Mission(g.id)
			if err != nil {
				return err
			}
			for _, slots := range []int{1, 2, 16, 17, 23, 24, 25, 30, 99, 100, 1000, 5000, 10000, 25000, 35000} {
				if slots < g.slots && g.live != 0 {
					continue
				}
				m.Slots = slots
				for _, limit := range []int{30, 31, 34, 52, 111, 35000, 50000} {
					tx.Workspace.MaxWorkers = limit
					want := limit - 4
					for _, other := range groups {
						want -= other.live
					}
					for mask := 0; mask < 1<<len(groups); mask++ {
						largest, active := slots, g.live
						for j, other := range groups {
							if j != i && mask&(1<<j) != 0 {
								largest = max(largest, other.slots)
								active += other.live
							}
						}
						want = min(want, largest-active)
					}
					if got := tx.available(m); got != max(0, want) {
						t.Fatalf("group=%d review=%d workspace=%d got %d want %d", i, slots, limit, got, max(0, want))
					}
				}
			}
		}
		return tx.failure
	}); err != nil {
		t.Fatal(err)
	}
}
