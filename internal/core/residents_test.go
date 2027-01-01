package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"testing"
	"time"
)

// Exercise the actual admission, identity, quota, heartbeat, stop and
// reporting transactions. The assignments are synthetic. No process
// performs model/tool work, calls CheckIn, or claims active-work credit.
const clientCount, perClient = 70, 500
const residentCount = clientCount * perClient
const heartbeatPeriod = Lease / 3

type residentClient struct {
	store *Store
	jobs  []Job
}

type controlRound struct {
	Round       int   `json:"round"`
	Renewed     int   `json:"renewed"`
	DurationNS  int64 `json:"durationNS"`
	P95NS       int64 `json:"batchP95NS"`
	LongestNS   int64 `json:"batchMaxNS"`
	PeerNS      int64 `json:"peerPauseCycleNS"`
	BoardNS     int64 `json:"fourPostsNS"`
	RemainingNS int64 `json:"shortestLeaseRemainingNS"`
}

func TestResidentControl(t *testing.T) {
	var count int
	switch os.Getenv("ENSEMBLE_RESIDENT_TEST") {
	case "quick":
		count = 3
	case "window":
		count = 180
	default:
		t.Skip("use make residents or make residents-window")
	}
	if testing.Short() || os.Getenv("ENSEMBLE_ADMIN_URL") == "" || os.Getenv("ENSEMBLE_DATABASE_URL") == "" {
		t.Fatal("requires an isolated database")
	}
	ctx := t.Context()
	controller := database(t)
	p, q := seed(t, controller), seed(t, controller)
	var topic string
	mustWrite(t, controller, p, func(tx *Tx) error {
		r, err := tx.CreateThread(NewThread{Title: "Observations during the control drill"})
		topic = r.ID
		return err
	})
	id := scaleMission(t, controller, p)
	seedTree(t, controller, p, id, "ready")
	clients := make([]residentClient, clientCount)
	for i := range clients {
		// One writer lane per worker replica and a separate controller.
		// These are independent store instances in one test process.
		s, err := Open(ctx, os.Getenv("ENSEMBLE_DATABASE_URL")+" pool_max_conns=1")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Pool.Close)
		clients[i].store = s
	}
	price := func(Scope, Mission, Task) (Quote, error) {
		return Quote{Provider: "local/drill", Account: "one-provider", MaxCost: 1, Tokens: 1000, RequestsPerMinute: residentCount, TokensPerMinute: residentCount * 1000, Concurrent: residentCount}, nil
	}
	start := time.Now()
	var wg sync.WaitGroup
	for i := range clients {
		c := &clients[i]
		wg.Go(func() {
			for len(c.jobs) < perClient {
				jobs, err := c.store.ClaimBatch(ctx, p.Scope, price, min(perClient-len(c.jobs), MaxBatch))
				if err != nil || len(jobs) == 0 {
					t.Errorf("client %d admission %d/%d: %v", i, len(c.jobs), perClient, err)
					return
				}
				c.jobs = append(c.jobs, jobs...)
			}
		})
	}
	wg.Wait()
	if t.Failed() {
		t.FailNow()
	}
	filled := time.Since(start)
	ids, attempts := map[string]bool{}, map[string]bool{}
	for _, c := range clients {
		if len(c.jobs) != perClient {
			t.Fatal("client share", len(c.jobs))
		}
		for _, j := range c.jobs {
			if j.Scope != p.Scope || j.Mission.ID != id || j.Mission.Owner != p.User || j.Reservation != 1 || j.Task.Attempt == "" || ids[j.Task.ID] || attempts[j.Task.Attempt] {
				t.Fatal("claim mix-up")
			}
			ids[j.Task.ID], attempts[j.Task.Attempt] = true, true
		}
	}
	t.Logf("Synthetic residents only · %d clients × %d assignments in %s · one owner, one mission, no tool or model work", clientCount, perClient, filled)
	// An unrelated replica cannot take over a healthy lease.
	if err := clients[1].store.RenewBatch(ctx, clients[0].jobs[:MaxBatch]); !errors.Is(err, ErrStale) {
		t.Fatal("cross-client renewal", err)
	}
	check := func(expected int) time.Duration {
		t.Helper()
		var remaining int64
		err := controller.View(ctx, p, func(tx *Tx) error {
			m, err := tx.Mission(id)
			if err != nil {
				return err
			}
			if m.Held != residentCount || tx.Workspace.Held != residentCount || m.Spent != 0 || tx.Workspace.Spent != 0 {
				return fmt.Errorf("reservation mismatch %d %d", m.Held, tx.Workspace.Held)
			}
			var totals struct {
				Running, Held, Unknown int
				Margin                 int64
			}
			tx.read(`SELECT jsonb_build_object('running',count(*),'margin',
           coalesce((extract(epoch from (min(lease_end)-clock_timestamp()))*1e9)::bigint,0),
           'held',(SELECT count(*) FROM ensemble.expenses WHERE mission=$1 AND data->>'state'='held'),
           'unknown',(SELECT count(*) FROM ensemble.expenses WHERE mission=$1 AND data->>'state'='unknown'))
           FROM ensemble.live_leases WHERE mission=$1`, &totals, id)
			if tx.failure != nil {
				return tx.failure
			}
			if totals.Running != expected || totals.Held != expected || totals.Unknown != residentCount-expected || expected > 0 && totals.Margin <= 0 {
				return fmt.Errorf("expected %d live, got %+v", expected, totals)
			}
			remaining = totals.Margin
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return time.Duration(remaining)
	}
	check(residentCount)
	// Exercise the second workspace's human stop while the first is busy.
	peer := func() time.Duration {
		t.Helper()
		start := time.Now()
		other := makeMission(t, controller, q, 100, false)
		j := take(t, controller, q, 0)
		if j.Mission.ID != other {
			t.Fatal("unexpected second mission")
		}
		runCommand(t, controller, q, other, Control{Action: "pause"})
		if err := controller.Renew(ctx, j); !errors.Is(err, ErrStale) {
			t.Fatal("second workspace renewal after pause", err)
		}
		if err := controller.View(ctx, q, func(tx *Tx) error {
			if m, err := tx.Mission(other); err != nil || m.State != "paused" || tx.Workspace.Held != 0 {
				return errors.New("secondary state")
			}
			if _, err := tx.Mission(id); !errors.Is(err, ErrMissing) {
				return errors.New("cross-workspace mission")
			}
			if b, err := tx.Forum(ForumQuery{Thread: topic}); err != nil || b.Discussion != nil {
				return errors.New("cross-workspace forum")
			}
			return tx.failure
		}); err != nil {
			t.Fatal(err)
		}
		return time.Since(start)
	}
	// Compare the same customer control path on a quiet scheduler and
	// under synchronized contention. This is a local diagnostic, not an SLA.
	baseline := make([]int64, 30)
	for i := range baseline {
		baseline[i] = peer().Nanoseconds()
	}
	available := check(residentCount)
	startedAt := time.Now().UTC().Format(time.RFC3339Nano)
	start = time.Now()
	var longest time.Duration
	for round := range count {
		due := start.Add(time.Duration(round) * heartbeatPeriod)
		if delay := time.Until(due); delay > 0 {
			time.Sleep(delay)
		}
		var pulses sync.WaitGroup
		times := make([][]time.Duration, len(clients))
		for k, c := range clients {
			pulses.Go(func() {
				for jobs := range slices.Chunk(c.jobs, MaxBatch) {
					at := time.Now()
					if err := c.store.RenewBatch(ctx, jobs); err != nil {
						t.Errorf("round %d client %d: %v", round+1, k, err)
						return
					}
					times[k] = append(times[k], time.Since(at))
				}
			})
		}
		peerTime := peer()
		posted := time.Now()
		for i := range 4 {
			mustWrite(t, controller, p, func(tx *Tx) error {
				_, err := tx.Post(topic, NewPost{Intent: "finding", Text: fmt.Sprintf("Control window %d · observation %d", round+1, i+1)})
				return err
			})
		}
		posting := time.Since(posted)
		pulses.Wait()
		if t.Failed() {
			t.FailNow()
		}
		elapsed := time.Since(due)
		remaining := check(residentCount)
		latencies := slices.Concat(times...)
		slices.Sort(latencies)
		record := controlRound{
			Round: round + 1, Renewed: residentCount, DurationNS: elapsed.Nanoseconds(),
			P95NS: latencies[(len(latencies)*95-1)/100].Nanoseconds(), LongestNS: latencies[len(latencies)-1].Nanoseconds(),
			PeerNS: peerTime.Nanoseconds(), BoardNS: posting.Nanoseconds(), RemainingNS: remaining.Nanoseconds(),
		}
		raw, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("control-round %s", raw)
		if elapsed >= heartbeatPeriod {
			t.Fatalf("missed heartbeat period at round %d (%v)", round+1, elapsed)
		}
		longest = max(longest, elapsed)
	}
	end := start.Add(time.Duration(count) * heartbeatPeriod)
	if delay := time.Until(end); delay > 0 {
		time.Sleep(delay)
	}
	span := time.Since(start)
	finalMargin := check(residentCount)
	// Race another batch from each client against the freeze. Only jobs
	// serialized before it can renew. Every later use must fail.
	var race sync.WaitGroup
	for _, c := range clients {
		race.Go(func() {
			if err := c.store.RenewBatch(ctx, c.jobs[:MaxBatch]); err != nil && !errors.Is(err, ErrStale) {
				t.Error(err)
			}
		})
	}
	at := time.Now()
	mustWrite(t, controller, p, func(tx *Tx) error {
		_, err := tx.Safety(SafetyChange{Action: "freeze", Reason: "End of synthetic reservation window"})
		return err
	})
	stopped := time.Since(at)
	race.Wait()
	check(0)
	for _, c := range clients {
		if err := c.store.RenewBatch(ctx, c.jobs[:MaxBatch]); !errors.Is(err, ErrStale) {
			t.Fatal("post-freeze renewal", err)
		}
	}
	if admission(t, controller, p, 0) {
		t.Fatal("admitted into frozen workspace")
	}
	summary := map[string]any{
		"kind": "synthetic-reservations", "clients": clientCount, "perClient": perClient,
		"maxBatch": MaxBatch, "rounds": count, "leaseNS": Lease.Nanoseconds(),
		"periodNS": heartbeatPeriod.Nanoseconds(), "elapsedNS": span.Nanoseconds(),
		"filledNS": filled.Nanoseconds(), "windowUTC": startedAt,
		"beforeWindowMarginNS": available.Nanoseconds(), "afterWindowMarginNS": finalMargin.Nanoseconds(),
		"freezeNS": stopped.Nanoseconds(), "unknownAfterFreeze": residentCount,
		"renewals": count * residentCount, "quietPeerNS": baseline,
	}
	raw, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("control-summary %s", raw)
	t.Logf("Synthetic control window %v · %d renewals · slowest cycle %v · freeze %s · %d unknown reservations retained, no external charges", span, count*residentCount, longest, stopped, residentCount)
}
