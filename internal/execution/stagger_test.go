package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/core"
)

// Production renewal path, synthetic leases. No tool or model dispatch.
// Give each of 70 stores 500 jobs and submit a single heartbeat at a time
// across each period. Previously only synchronized full batches were tested.
const (
	staggerStores = 70
	staggerSlots  = journeys / staggerStores
	staggerPeriod = core.Lease / 3
	probePeriod   = 100 * time.Millisecond
)

type staggerClient struct {
	engine Engine
	jobs   []core.Job
}

type controlPair struct {
	Pause int64 `json:"pauseNs"`
	Cycle int64 `json:"cycleNs"`
	Lag   int64 `json:"lagNs"`
}

func TestStaggeredControl(t *testing.T) {
	var rounds int
	name := os.Getenv("ENSEMBLE_STAGGER_TEST")
	switch name {
	case "stagger", "forum-load":
		rounds = 2
	case "steady", "forum-window", "forum-isolated":
		rounds = 12
	default:
		t.Skip("use make stagger, steady, forum-load, forum-window or forum-isolated")
	}
	if testing.Short() || os.Getenv("ENSEMBLE_ADMIN_URL") == "" || os.Getenv("ENSEMBLE_DATABASE_URL") == "" {
		t.Fatal("requires an isolated database")
	}
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(core.Migrate(ctx, os.Getenv("ENSEMBLE_ADMIN_URL")))
	openDB := func(dsn string) *core.Store {
		s, err := core.Open(ctx, dsn+" pool_max_conns=1")
		check(err)
		t.Cleanup(s.Pool.Close)
		return s
	}
	dsn := os.Getenv("ENSEMBLE_DATABASE_URL")
	open := func() *core.Store { return openDB(dsn) }
	peerDSN, peerEndpoint := dsn, ""
	if name == "forum-isolated" {
		peerDSN = os.Getenv("ENSEMBLE_PEER_URL")
		peerAdmin := os.Getenv("ENSEMBLE_PEER_ADMIN_URL")
		if peerDSN == "" || peerAdmin == "" || peerDSN == dsn || peerAdmin == os.Getenv("ENSEMBLE_ADMIN_URL") {
			t.Fatal("missing separate customer cluster")
		}
		check(core.Migrate(ctx, peerAdmin))
		peerEndpoint = peerDSN
	}
	controller, observer := open(), openDB(peerDSN)
	customer := func(store *core.Store) core.Principal {
		p := core.Principal{Scope: core.Scope{Tenant: core.ID("cases"), Space: "product"}, User: "owner"}
		check(store.Provision(ctx, p.Scope, forumWorkspace(p.Space), []core.Member{{ID: p.User, Name: "Owner", Role: "admin"}}))
		return p
	}
	p, q := customer(controller), customer(observer)
	var b *discussionProbe
	if name == "forum-load" || name == "forum-window" || name == "forum-isolated" {
		b = startDiscussion(t, p, q, peerEndpoint)
	}
	var id, other string
	check(controller.Write(ctx, p, func(tx *core.Tx) error {
		r, err := tx.Create(core.NewMission{Mode: core.Connected, Goal: "Inspect all invitation journeys", Deliverable: "report", Roles: []string{"lead", "coordinator", "analyst"}})
		id = r.ID
		return err
	}))
	detail := func() core.Detail {
		var d core.Detail
		check(controller.View(ctx, p, func(tx *core.Tx) error { var err error; d, err = tx.Detail(id); return err }))
		return d
	}
	for _, n := range []int64{100, 1000, 5000, 10000, 25000, journeys} {
		var request string
		check(controller.Write(ctx, p, func(tx *core.Tx) error {
			r, err := tx.CommandMission(id, core.Control{Action: "scale", Revision: 1, Generation: 1, Proposed: n, OptIn: true, Text: "Synthetic staggered control test"})
			request = r.ID
			return err
		}))
		d := detail()
		i := slices.IndexFunc(d.Decisions, func(x core.Decision) bool { return x.ID == request })
		if i < 0 {
			t.Fatal("missing decision")
		}
		check(controller.Write(ctx, p, func(tx *core.Tx) error {
			_, err := tx.Respond(request, core.Response{Accept: true, Digest: d.Decisions[i].Digest})
			return err
		}))
	}
	price := func(s core.Scope, _ core.Mission, x core.Task) (core.Quote, error) {
		if s != p.Scope {
			return core.Quote{}, core.ErrDenied
		}
		if x.Role == "analyst" {
			return core.Quote{Provider: "local/drill", MaxCost: 1, Account: "synthetic", Tokens: 1, RequestsPerMinute: journeys, TokensPerMinute: journeys, Concurrent: journeys}, nil
		}
		return core.Quote{Provider: "local/planner"}, nil
	}
	// The ordinary nested journey planners create the full set of leaf
	// assignments via the same fork, grant and budget checks as a run.
	planner := Engine{Store: controller, Slots: 1, Pricing: price, Perform: newMatrix(t).perform}
	for range teams {
		check(planner.Step(ctx, p.Scope))
	}
	if d := detail(); d.Counts.Ready != journeys || d.Mission.Slots != journeys || d.Mission.Held != 0 {
		t.Fatal("wrong planning state", d.Counts, d.Mission.State)
	}
	t.Logf("%d synthetic planners created %d ready assignments", teams, journeys)
	check(observer.Write(ctx, q, func(tx *core.Tx) error {
		r, err := tx.Create(core.NewMission{Goal: "Make onboarding better."})
		other = r.ID
		return err
	}))
	pause := func() error {
		if b != nil {
			return b.pause(ctx, other)
		}
		return observer.Write(ctx, q, func(tx *core.Tx) error { _, err := tx.CommandMission(other, core.Control{Action: "pause"}); return err })
	}
	check(pause())
	probe := func(due time.Time) (controlPair, error) {
		start := time.Now()
		err := observer.Write(ctx, q, func(tx *core.Tx) error {
			m, err := tx.Mission(other)
			if err != nil {
				return err
			}
			_, err = tx.CommandMission(other, core.Control{Action: "resume", Revision: m.Revision, Generation: m.Generation})
			return err
		})
		if err != nil {
			return controlPair{}, err
		}
		j, err := observer.Claim(ctx, q.Scope, LocalPricing)
		if err != nil || j.Mission.ID != other {
			return controlPair{}, fmt.Errorf("wrong peer lease: %v", err)
		}
		at := time.Now()
		if err = pause(); err != nil {
			return controlPair{}, err
		}
		elapsed := time.Since(at)
		if err = observer.Renew(ctx, j); !errors.Is(err, core.ErrStale) {
			return controlPair{}, fmt.Errorf("renewal after pause: %v", err)
		}
		err = observer.View(ctx, q, func(tx *core.Tx) error {
			if m, err := tx.Mission(other); err != nil || m.State != "paused" || tx.Workspace.Held != 0 {
				return errors.New("wrong paused state")
			}
			if _, err := tx.Mission(id); !errors.Is(err, core.ErrMissing) {
				return errors.New("cross-customer read")
			}
			return nil
		})
		return controlPair{elapsed.Nanoseconds(), time.Since(start).Nanoseconds(), start.Sub(due).Nanoseconds()}, err
	}
	for range 20 {
		_, err := probe(time.Now())
		check(err)
	}
	// Each run owns a fresh database cluster. Sample the whole cluster's
	// WAL insertion position outside the measured commands. This includes
	// background work. The end reading follows the final renewal response.
	meter := open()
	type storageSample struct {
		Label      string `json:"phase"`
		Position   int64  `json:"position"`
		TaskBytes  int64  `json:"taskBytes"`
		LeaseBytes int64  `json:"leaseBytes"`
		Requested  int64  `json:"requested"`
		Timed      int64  `json:"timed"`
	}
	var storage []storageSample
	sample := func(label string) {
		x := storageSample{Label: label}
		check(meter.Pool.QueryRow(ctx, `SELECT pg_wal_lsn_diff(pg_current_wal_insert_lsn(),'0/0')::bigint,
     pg_total_relation_size('ensemble.tasks'::regclass),
     coalesce(pg_total_relation_size(to_regclass('ensemble.live_leases')),0),
     num_requested,num_timed FROM pg_stat_checkpointer`).Scan(&x.Position, &x.TaskBytes, &x.LeaseBytes, &x.Requested, &x.Timed))
		storage = append(storage, x)
		t.Logf("storage %s: position=%d task=%d leases=%d", x.Label, x.Position, x.TaskBytes, x.LeaseBytes)
	}
	sample("quiet")
	probes := func(run context.Context, start time.Time) ([]controlPair, error) {
		data := make([]controlPair, rounds*int(staggerPeriod/probePeriod))
		for i := range data {
			due := start.Add(time.Duration(i) * probePeriod)
			time.Sleep(time.Until(due))
			if err := context.Cause(run); err != nil {
				return nil, err
			}
			x, err := probe(due)
			if err != nil {
				return nil, err
			}
			data[i] = x
			if b != nil && i == len(data)/2 {
				if err := b.submit(run); err != nil {
					return nil, err
				}
			}
		}
		return data, nil
	}
	baseline, err := probes(ctx, time.Now())
	check(err)
	sample("admission")
	t.Logf("quiet customer control cycles: %d", len(baseline))
	clients := make([]staggerClient, staggerStores)
	for i := range clients {
		clients[i].engine = Engine{Store: open(), Slots: staggerSlots}
	}
	var wg sync.WaitGroup
	claimsCtx := ctx
	var pulses *admissionPulses
	var admission admissionEvidence
	if b != nil {
		pulses = beginPulses(ctx)
		claimsCtx = pulses.ctx
	}
	at := time.Now()
	for i := range clients {
		c := &clients[i]
		wg.Go(func() {
			for len(c.jobs) < staggerSlots {
				jobs, err := c.engine.Store.ClaimBatch(claimsCtx, p.Scope, price, min(staggerSlots-len(c.jobs), core.MaxBatch))
				if err != nil || len(jobs) == 0 {
					t.Errorf("client %d lease %d: %v", i, len(c.jobs), err)
					return
				}
				c.jobs = append(c.jobs, jobs...)
				if pulses != nil {
					pulses.join(&c.engine, jobs)
				}
			}
		})
	}
	wg.Wait()
	filled := time.Since(at)
	if pulses != nil {
		admission, err = pulses.end()
		t.Logf("%d renewals during admission, slowest %s, drained in %s", admission.Calls, time.Duration(admission.Slowest), time.Duration(admission.Drain))
		if err != nil {
			t.Error(err)
		}
	}
	if t.Failed() {
		d := detail()
		t.Fatalf("admission interrupted in %s, %s with %d assignments held, %s", filled, d.Mission.State, d.Mission.Held, d.Mission.Result)
	}
	t.Log("35,000 synthetic admissions", filled)
	ids, attempts := map[string]bool{}, map[string]bool{}
	for i := range clients {
		for _, j := range clients[i].jobs {
			if j.Scope != p.Scope || j.Mission.ID != id || j.Mission.Owner != p.User || j.Task.Role != "analyst" || j.Reservation != 1 || j.Task.Attempt == "" || ids[j.Task.ID] || attempts[j.Task.Attempt] {
				t.Fatal("duplicated or misdirected assignment")
			}
			ids[j.Task.ID], attempts[j.Task.Attempt] = true, true
		}
	}
	if d := detail(); len(ids) != journeys || d.Counts.Leased != journeys || d.Mission.Held != journeys {
		t.Fatal("missing control leases", d.Counts)
	}
	run, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	delays := make([][]time.Duration, rounds)
	for i := range delays {
		delays[i] = make([]time.Duration, journeys)
	}
	sample("renewals")
	start := time.Now().Add(250 * time.Millisecond)
	for k := range clients {
		c := &clients[k]
		for i := range c.jobs {
			n := i*len(clients) + k
			wg.Go(func() {
				due := start.Add(time.Duration(n) * staggerPeriod / journeys)
				for r := range rounds {
					time.Sleep(time.Until(due))
					if run.Err() != nil {
						return
					}
					call, cancel := context.WithDeadline(run, due.Add(staggerPeriod))
					err := c.engine.persist(call, c.jobs[i], nil, nil)
					cancel()
					lag := time.Since(due)
					if err != nil || lag >= staggerPeriod {
						stop(fmt.Errorf("round %d worker %d after %s: %v", r+1, n, lag, err))
						return
					}
					delays[r][n] = lag
					due = due.Add(staggerPeriod)
				}
			})
		}
	}
	if b != nil {
		wg.Go(func() {
			if err := b.flood(run, start, rounds*int(staggerPeriod/forumPeriod)); err != nil {
				stop(err)
			}
		})
	}
	peer, err := probes(run, start)
	if err != nil {
		stop(err)
	}
	wg.Wait()
	check(context.Cause(run))
	sample("freeze")
	if d := detail(); d.Counts.Leased != journeys || d.Mission.Held != journeys || d.Mission.Spent != 0 {
		t.Fatal("control lease lost", d.Counts)
	}
	at = time.Now()
	check(controller.Write(ctx, p, func(tx *core.Tx) error {
		_, err := tx.Safety(core.SafetyChange{Action: "freeze", Reason: "End of synthetic test"})
		return err
	}))
	stopped := time.Since(at)
	sample("refusals")
	// Make every heartbeat due again at once. Count the rejection returned
	// by the scheduler to each caller, including a partial final batch.
	var refused, grouped atomic.Int64
	at = time.Now()
	for i := range clients {
		c := &clients[i]
		for j := range c.jobs {
			wg.Go(func() {
				err := c.engine.persist(ctx, c.jobs[j], nil, nil)
				if errors.Is(err, core.ErrStale) {
					refused.Add(1)
				} else {
					stop(fmt.Errorf("post-freeze lease: %v", err))
				}
				if errors.Is(err, core.ErrGroupStale) {
					grouped.Add(1)
				}
			})
		}
	}
	wg.Wait()
	rejectedIn := time.Since(at)
	sample("end")
	check(context.Cause(run))
	if refused.Load() != journeys || grouped.Load() < journeys-staggerStores {
		t.Fatalf("post-freeze rejections: %d in groups of %d total", grouped.Load(), refused.Load())
	}
	t.Logf("After freeze, %d renewals rejected in %s, %d without individual retries", refused.Load(), rejectedIn, grouped.Load())
	if d := detail(); d.Counts.Leased != 0 || d.Mission.Held != journeys || d.Mission.Spent != 0 {
		t.Fatal("post-freeze state", d.Counts)
	}
	var maxima []int64
	for _, row := range delays {
		maxima = append(maxima, slices.Max(row).Nanoseconds())
	}
	show := func(data []controlPair) time.Duration {
		pauses := make([]int64, len(data))
		for i := range data {
			pauses[i] = data[i].Pause
		}
		slices.Sort(pauses)
		return time.Duration(pauses[(len(data)*95-1)/100])
	}
	t.Log("pause p95", show(baseline), "with renewals", show(peer), "longest heartbeat from scheduled time", time.Duration(slices.Max(maxima)), "freeze", stopped)
	observations := map[string]any{
		"storage": storage,
		"refused": refused.Load(), "grouped": grouped.Load(), "rejectedNs": rejectedIn.Nanoseconds(),
		"kind": "synthetic-staggered-renewals", "clients": len(clients), "perClient": staggerSlots, "rounds": rounds, "maxBatch": core.MaxBatch, "leaseNs": core.Lease.Nanoseconds(),
		"renewals": rounds * journeys, "probePeriodNs": probePeriod.Nanoseconds(), "periodNs": staggerPeriod.Nanoseconds(), "start": start.UTC(), "fillNs": filled.Nanoseconds(), "freezeNs": stopped.Nanoseconds(), "maxNs": maxima, "baseline": baseline, "withRenewals": peer,
	}
	if b != nil {
		check(b.verify(ctx))
		observations["kind"] = "synthetic-renewals-with-scheduled-forum"
		if name == "forum-isolated" {
			observations["kind"] = "synthetic-renewals-with-scheduled-forum-isolated"
		}
		observations["forum"] = b.result
		observations["ramp"] = admission
		t.Logf("%d HTTP bursts, %d of %d posts persisted and checked, peer project denied access", len(b.result.Burst), b.result.Visible, len(b.result.Burst)*forumBurst)
	}
	record, err := json.Marshal(observations)
	check(err)
	t.Logf("stagger-summary %s", record)
}
