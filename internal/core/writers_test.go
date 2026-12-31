package core

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestWriteQueueFairness(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var w writers
		a, b := Scope{"a", "shared"}, Scope{"b", "shared"}
		if err := w.enter(t.Context(), a, txWorker); err != nil {
			t.Fatal(err)
		}
		result := make(chan string, 12)
		request := func(ctx context.Context, id string, command txMode) {
			go func() {
				if err := w.enter(ctx, a, command); err != nil {
					if id != "cancelled" || !errors.Is(err, context.Canceled) {
						t.Errorf("unexpected error %v", err)
					}
					return
				}
				result <- id
				w.leave(a)
			}()
			synctest.Wait()
		}
		ctx, cancel := context.WithCancel(t.Context())
		request(t.Context(), "worker-1", txWorker)
		request(ctx, "cancelled", txCommand)
		request(t.Context(), "worker-2", txWorker)
		for _, id := range []string{"stop", "2", "3", "4", "5", "6"} {
			request(t.Context(), id, txCommand)
		}
		cancel()
		synctest.Wait()
		if len(result) != 0 {
			t.Fatal("overlapping workspace writes")
		}
		if err := w.enter(t.Context(), b, txWorker); err != nil {
			t.Fatal(err)
		}
		w.leave(b)
		w.leave(a)
		synctest.Wait()
		for _, id := range []string{"stop", "2", "3", "4", "worker-1", "5", "6", "worker-2"} {
			if got := <-result; got != id {
				t.Fatalf("expected %s, got %s", id, got)
			}
		}
		if len(result) != 0 || len(w.active) != 0 {
			t.Fatal("retained completed scope")
		}
	})
}

func TestWriteQueueCancellationRaces(t *testing.T) {
	var w writers
	scope := Scope{"test", "space"}
	var running atomic.Int32
	for range 50 {
		var group sync.WaitGroup
		ctx, cancel := context.WithCancel(t.Context())
		if err := w.enter(ctx, scope, txWorker); err != nil {
			t.Fatal(err)
		}
		for i := range 32 {
			group.Go(func() {
				job := ctx
				if i%3 == 0 {
					job = t.Context()
				}
				if err := w.enter(job, scope, []txMode{txWorker, txIntervention, txCommand}[i%3]); err != nil {
					if !errors.Is(err, context.Canceled) || i%3 == 0 {
						t.Errorf("wrong error %v", err)
					}
					return
				}
				if running.Add(1) != 1 {
					t.Error("two entrants")
				}
				running.Add(-1)
				w.leave(scope)
			})
		}
		group.Go(cancel)
		w.leave(scope)
		group.Wait()
		if len(w.active) > 0 {
			t.Fatal("leaked scope")
		}
	}
}

func TestReplicaWriterLane(t *testing.T) {
	s, other := database(t), database(t)
	p, q := seed(t, s), seed(t, s)
	probe := func(scope Scope, want bool) {
		t.Helper()
		a, b := scope.writerLane()
		var got bool
		if err := other.Pool.QueryRow(t.Context(), "SELECT pg_try_advisory_xact_lock($1::int,$2::int)", a, b).Scan(&got); err != nil || got != want {
			t.Fatalf("other connection for %v got lane=%t, want %t: %v", scope, got, want, err)
		}
	}
	check := func(*Tx) error {
		probe(p.Scope, false)
		probe(q.Scope, true)
		probe(Scope{p.Tenant, "another"}, true)
		return nil
	}
	mustWrite(t, s, p, check)
	probe(p.Scope, true)
	rollback := errors.New("test rollback")
	if err := s.system(t.Context(), p.Scope, func(tx *Tx) error {
		if err := check(tx); err != nil {
			return err
		}
		return rollback
	}); !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	probe(p.Scope, true)
	if err := s.View(t.Context(), p, func(*Tx) error { probe(p.Scope, true); return nil }); err != nil {
		t.Fatal(err)
	}
}

func TestInterventionFairness(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var w writers
		key := Scope{"one", "space"}
		if err := w.enter(t.Context(), key, txWorker); err != nil {
			t.Fatal(err)
		}
		order := make(chan string, 16)
		add := func(id string, mode txMode) {
			go func() {
				if err := w.enter(t.Context(), key, mode); err != nil {
					t.Error(err)
					return
				}
				order <- id
				w.leave(key)
			}()
			synctest.Wait()
		}
		for _, name := range []string{"post", "create", "search", "question"} {
			add(name, txCommand)
		}
		add("renew", txWorker)
		add("settle", txWorker)
		for _, name := range []string{"pause", "freeze", "stop", "suspend", "pause2", "stop2", "stop3"} {
			add(name, txIntervention)
		}
		w.leave(key)
		synctest.Wait()
		for _, want := range []string{"pause", "freeze", "post", "stop", "renew", "suspend", "create", "pause2", "stop2", "settle", "search", "stop3", "question"} {
			select {
			case got := <-order:
				if want != got {
					t.Fatalf("expected %s, got %s", want, got)
				}
			default:
				t.Fatalf("missing %s", want)
			}
		}
		if len(w.active) != 0 || len(order) != 0 {
			t.Fatal("writer leak")
		}
	})
}

func TestClaimPressure(t *testing.T) {
	ctx := t.Context()
	s, other := database(t), database(t)
	p, q := seed(t, s), seed(t, s)
	id := makeMission(t, s, p, 10000, false)
	next := makeMission(t, s, q, 10000, false)
	lane := p.Scope.claimLane()
	if lane >= 0 || lane&3 != 0 || lane == q.Scope.claimLane() || lane == (Scope{p.Tenant, "second"}).claimLane() {
		t.Fatal("invalid lane allocation")
	}
	tx, err := other.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	lock := func(i int64) {
		t.Helper()
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1::bigint)", lane+i); err != nil {
			t.Fatal(err)
		}
	}
	for i := range int64(3) {
		lock(i)
	}
	// The final permit works and is returned at commit. Then block all four.
	j := take(t, s, p, 10)
	if j.Mission.ID != id {
		t.Fatal("wrong mission")
	}
	lock(3)
	candidate := makeMission(t, s, p, 10000, false)
	var calls atomic.Int32
	price := func(a Scope, b Mission, c Task) (Quote, error) {
		calls.Add(1)
		return quote(10)(a, b, c)
	}
	if jobs, err := s.tryClaim(ctx, p.Scope, price, MaxBatch, AllTasks); !errors.Is(err, errAdmissionBusy) || len(jobs) != 0 || calls.Load() != 0 {
		t.Fatal("failed admission reached pricing or reserved work", err)
	}
	// A different customer can still admit work. A renewal, pause and
	// cancellation can all finish before any of the four permits return.
	if take(t, s, q, 10).Mission.ID != next {
		t.Fatal("peer workspace blocked")
	}
	if err := s.Renew(ctx, j); err != nil {
		t.Fatal(err)
	}
	if err := s.Intervene(ctx, p, func(t *Tx) error { _, err := t.CommandMission(id, Control{Action: "pause"}); return err }); err != nil {
		t.Fatal(err)
	}
	if err := s.Renew(ctx, j); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	call, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	if _, err := s.ClaimBatch(call, p.Scope, price, 1); !errors.Is(err, context.DeadlineExceeded) || calls.Load() != 0 {
		t.Fatal("ignored cancellation", err)
	}
	if d := inspect(t, s, p, candidate); d.Mission.Held != 0 || d.Counts.Ready != 1 {
		t.Fatal("partial admission")
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	jobs, err := s.ClaimBatch(ctx, p.Scope, price, MaxBatch)
	if err != nil || len(jobs) != 1 || jobs[0].Mission.ID != candidate || calls.Load() != 1 || inspect(t, s, p, candidate).Mission.Held != 10 {
		t.Fatal("failed to resume", err)
	}
}

func TestRenewalPriorityDoesNotDelayControlOrStarvePreflight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var w writers
		p := Scope{"first", "shared"}
		if err := w.enter(t.Context(), p, txWorker); err != nil {
			t.Fatal(err)
		}
		result := make(chan string, 16)
		request := func(ctx context.Context, id string, m txMode) {
			go func() {
				if err := w.enter(ctx, p, m); err != nil {
					if id != "cancelled" || !errors.Is(err, context.Canceled) {
						t.Error(err)
					}
					return
				}
				result <- id
				w.leave(p)
			}()
			synctest.Wait()
		}
		request(t.Context(), "claim", txClaim)
		request(t.Context(), "preflight", txMatrixStart)
		request(t.Context(), "grade", txWorker)
		ctx, cancel := context.WithCancel(t.Context())
		request(ctx, "cancelled", txMatrixRenew)
		for _, id := range []string{"heartbeat-1", "heartbeat-2", "heartbeat-3", "heartbeat-4"} {
			request(t.Context(), id, txMatrixRenew)
		}
		request(t.Context(), "owner", txCommand)
		request(t.Context(), "stop", txIntervention)
		cancel()
		synctest.Wait()
		w.leave(p)
		synctest.Wait()
		for _, want := range []string{"stop", "owner", "heartbeat-1", "claim", "heartbeat-2", "preflight", "heartbeat-3", "grade", "heartbeat-4"} {
			select {
			case got := <-result:
				if got != want {
					t.Fatalf("got %s, expected %s", got, want)
				}
			default:
				t.Fatal("missing", want)
			}
		}
		if len(result) != 0 || len(w.active) != 0 {
			t.Fatal("leaked scope")
		}
	})
}
