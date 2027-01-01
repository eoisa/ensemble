package execution

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/core"
)

// Start from one ordinary lead. There is no bulk SQL injection of children
// or advance provisioning of leases. Only the test adapter and price are
// synthetic. No network API or paid provider participates.
func TestCascade(t *testing.T) {
	if testing.Short() || os.Getenv("ENSEMBLE_CASCADE_TEST") != "yes" {
		t.Skip("use make cascade")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Minute)
	defer cancel()
	if err := core.Migrate(ctx, os.Getenv("ENSEMBLE_ADMIN_URL")); err != nil {
		t.Fatal(err)
	}
	s, err := core.Open(ctx, os.Getenv("ENSEMBLE_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Pool.Close()
	customer := func() core.Principal {
		p := core.Principal{Scope: core.Scope{Tenant: core.ID("cases"), Space: "product"}, User: "owner"}
		if err := s.Provision(ctx, p.Scope, core.Workspace{ID: p.Space, Name: "Journey lab", MaxWorkers: 1000, Budget: core.Micro},
			[]core.Member{{ID: p.User, Name: "Owner", Role: "admin"}}); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p, q := customer(), customer()
	write := func(owner core.Principal, f func(*core.Tx) error) {
		t.Helper()
		if err := s.Write(ctx, owner, f); err != nil {
			t.Fatal(err)
		}
	}
	read := func(owner core.Principal, id string) core.Detail {
		var d core.Detail
		if err := s.View(ctx, owner, func(tx *core.Tx) error { var err error; d, err = tx.Detail(id); return err }); err != nil {
			t.Fatal(err)
		}
		if d.Mission.State != "running" && d.Mission.State != "publishing" && d.Mission.State != "delivered" {
			t.Fatal(d.Mission.State, d.Mission.Result)
		}
		return d
	}
	var id, other string
	const slots = 256
	write(p, func(tx *core.Tx) error {
		r, err := tx.Create(core.NewMission{Mode: core.Connected, Goal: "Compare both versions of the invitation flow in all 35,000 journeys.", Deliverable: "report", Roles: []string{"lead", "coordinator", "analyst"}})
		id = r.ID
		return err
	})
	// Use the ordinary owner decisions until the approved ceiling matches the
	// number of execution slots. A 35,000-case manifest never grants 35,000 slots.
	for _, n := range []int64{100, slots} {
		var request string
		write(p, func(tx *core.Tx) error {
			r, err := tx.CommandMission(id, core.Control{Action: "scale", Revision: 1, Generation: 1, Proposed: n, Text: "Use a bounded pool for the invitation matrix."})
			request = r.ID
			return err
		})
		d := read(p, id)
		i := slices.IndexFunc(d.Decisions, func(x core.Decision) bool { return x.ID == request })
		if i < 0 {
			t.Fatal("missing decision")
		}
		write(p, func(tx *core.Tx) error {
			_, err := tx.Respond(request, core.Response{Accept: true, Digest: d.Decisions[i].Digest})
			return err
		})
	}
	m := newMatrix(t)
	price := func(scope core.Scope, _ core.Mission, _ core.Task) (core.Quote, error) {
		if scope != p.Scope {
			return core.Quote{}, core.ErrDenied
		}
		return core.Quote{Provider: "local/journeys", Account: "lab", Tokens: 1, RequestsPerMinute: 50000, TokensPerMinute: 50000, Concurrent: slots}, nil
	}
	engine := Engine{Store: s, Slots: slots, Signal: make(chan struct{}, 1), Hints: make(chan core.Scope, 16), Scopes: []core.Scope{p.Scope, q.Scope}, Perform: m.perform, Pricing: price}
	s.Wake = engine.Hint
	execCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	start := time.Now()
	go func() { defer close(done); engine.Run(execCtx) }()
	defer func() { stop(); <-done }()
	var controlStart time.Time
	var secondary time.Duration
	peak, progress := 0, 0
	var d core.Detail
	var elapsed time.Duration
	for {
		d = read(p, id)
		if d.Counts.Leased > slots || d.Mission.Slots != slots {
			t.Fatal("approval exceeded", d.Counts)
		}
		peak = max(peak, d.Counts.Leased)
		if d.Counts.Accepted >= progress {
			t.Logf("elapsed=%v tasks=%+v", time.Since(start), d.Counts)
			progress += 5000
		}
		if other == "" && d.Counts.Accepted >= 5000 {
			controlStart = time.Now()
			write(q, func(tx *core.Tx) error {
				if _, err := tx.Mission(id); !errors.Is(err, core.ErrMissing) {
					return errors.New("secondary customer could read the primary mission")
				}
				r, err := tx.Create(core.NewMission{Goal: "Make onboarding better."})
				other = r.ID
				return err
			})
		}
		if other != "" && secondary == 0 {
			c := read(q, other)
			if c.Mission.State == "delivered" {
				secondary = time.Since(controlStart)
				if c.Mission.Candidate == "" || len(c.Effects) != 4 || c.Counts.Accepted != 8 {
					t.Fatal("secondary mission incomplete")
				}
				if d.Mission.State == "delivered" {
					t.Fatal("secondary mission starved")
				}
			}
		}
		if d.Mission.State == "delivered" {
			elapsed = time.Since(start)
			break
		}
		select {
		case <-time.After(100 * time.Millisecond):
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	stop()
	<-done
	const tasks = journeys + teams
	const turns = journeys + teams*2
	t.Logf("%d journeys · %d assignments · %d turns · elapsed %v · %.1f turns/s · sampled lease peak %d/%d · secondary delivered by %v", journeys, tasks, turns, elapsed, float64(turns)/elapsed.Seconds(), peak, slots, secondary)
	if secondary == 0 || d.Counts != (core.Counts{Total: tasks, Accepted: tasks}) || d.Mission.Result != partition(0, journeys) || d.Mission.Held != 0 || d.Mission.Spent != 0 || len(d.Effects) != 0 {
		t.Fatal("incomplete", d.Counts, d.Mission)
	}
	recount := time.Now()
	if err := s.View(ctx, p, func(tx *core.Tx) error { return auditJourneys(tx, d.Mission) }); err != nil {
		t.Fatal(err)
	}
	t.Logf("Recounted all leaf results, settlement and zero observed model activity in %v", time.Since(recount))
}

func auditJourneys(tx *core.Tx, m core.Mission) error {
	const turns = journeys + teams*2
	seen := map[string]string{}
	for n := range journeys {
		seen[expectation(n)] = caseGoal(n, 1)
	}
	after := ""
	for {
		page, err := tx.Tasks(m, after, "accepted")
		if err != nil {
			return err
		}
		for _, x := range page.Items {
			if x.Role != "analyst" {
				continue
			}
			expected, ok := seen[x.Output]
			if !ok || expected != x.Goal || x.Depth != 4 || x.Epoch != 1 {
				return fmt.Errorf("incorrect or repeated result %s", x.Goal)
			}
			delete(seen, x.Output)
		}
		after = page.Next
		if after == "" {
			break
		}
	}
	if len(seen) != 0 {
		return fmt.Errorf("missing %d journeys", len(seen))
	}
	expenses := 0
	for {
		page, err := tx.Expenses(m, after)
		if err != nil {
			return err
		}
		for _, e := range page.Items {
			if e.State != "settled" || e.Provider != "local/journeys" || e.Charged != 0 {
				return errors.New("incorrect receipt")
			}
			expenses++
		}
		after = page.Next
		if after == "" {
			break
		}
	}
	activity, err := tx.Activity(m)
	if err != nil {
		return err
	}
	if expenses != turns || activity.Settled != turns || activity.Recorded != 0 {
		return fmt.Errorf("invalid workload or credited activity %d %+v", expenses, activity)
	}
	return nil
}
