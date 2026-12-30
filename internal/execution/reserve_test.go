package execution

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
)

// Hold all but one execution slot behind simulated external calls. A later
// arrival must complete a full workflow and a pause must preserve the open
// bills. Late returns settle once without publishing their content.
func TestCustomerUnderSaturation(t *testing.T) {
	engine, small, prior := start(t)
	s := engine.Store
	large := core.Principal{Scope: core.Scope{Tenant: core.ID("large"), Space: "home"}, User: small.User}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	if err := s.Provision(ctx, large.Scope, core.Workspace{ID: "home", Name: "Large", Budget: 5_000_000, MaxWorkers: 32}, []core.Member{{ID: large.User, Name: "Owner", Role: "admin"}}); err != nil {
		t.Fatal(err)
	}
	write := func(p core.Principal, f func(*core.Tx) error) {
		t.Helper()
		if err := s.Write(ctx, p, f); err != nil {
			t.Fatal(err)
		}
	}
	write(small, func(tx *core.Tx) error { _, err := tx.CommandMission(prior, core.Control{Action: "stop"}); return err })
	var big, control string
	write(large, func(tx *core.Tx) error {
		r, err := tx.Create(core.NewMission{Mode: core.Connected, Goal: "Compare twelve groups", Deliverable: "report", Roles: []string{"lead", "analyst"}})
		big = r.ID
		return err
	})
	engine.Slots = 4
	engine.Hints = make(chan core.Scope, 16)
	engine.Scopes = []core.Scope{large.Scope, small.Scope}
	engine.Pricing = func(scope core.Scope, _ core.Mission, _ core.Task) (core.Quote, error) {
		if scope != large.Scope {
			return core.Quote{}, core.ErrDenied
		}
		return core.Quote{Provider: "local/paused", Account: "test-billing", Tokens: 100, MaxCost: 1000, RequestsPerMinute: 100, TokensPerMinute: 20000, Concurrent: 24}, nil
	}
	arrived := make(chan string, 16)
	release := make(chan struct{})
	engine.Perform = func(call context.Context, j core.Job) core.Outcome {
		out := core.Outcome{Reference: j.Task.Attempt, Charge: 100}
		if j.Task.Role == "lead" {
			out.Action = core.Action{Kind: "fork", Text: "Delegate twelve groups."}
			for i := range 12 {
				out.Action.Team = append(out.Action.Team, core.Assignment{Role: "analyst", Name: fmt.Sprintf("Group %d", i), Goal: fmt.Sprintf("Compare group %d", i)})
			}
			return out
		}
		arrived <- j.Task.ID
		select {
		case <-release:
		case <-call.Done():
		}
		out.Action = core.Action{Kind: "report", Text: "Late text must not be accepted"}
		return out
	}
	s.Wake = engine.Hint
	done := make(chan struct{})
	go func() { defer close(done); engine.Run(ctx) }()
	defer func() { cancel(); <-done }()
	seen := map[string]bool{}
	for range 3 {
		select {
		case id := <-arrived:
			seen[id] = true
		case <-ctx.Done():
			t.Fatal("failed to fill the first customer's share")
		}
	}
	if len(seen) != 3 {
		t.Fatal("duplicate occupancy")
	}
	write(small, func(tx *core.Tx) error {
		if _, err := tx.Mission(big); !errors.Is(err, core.ErrMissing) {
			return errors.New("shared customer data")
		}
		r, err := tx.Create(core.NewMission{Goal: "Make onboarding better."})
		control = r.ID
		return err
	})
	read := func(p core.Principal, id string) core.Detail {
		t.Helper()
		var d core.Detail
		if err := s.View(ctx, p, func(tx *core.Tx) error { var err error; d, err = tx.Detail(id); return err }); err != nil {
			t.Fatal(err)
		}
		return d
	}
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	await := func() {
		t.Helper()
		select {
		case id := <-arrived:
			t.Fatalf("slot borrowed from the quiet customer by %s", id)
		case <-ctx.Done():
			t.Fatal("customer or command starved")
		case <-tick.C:
		}
	}
	for {
		d := read(small, control)
		if d.Mission.State == "delivered" {
			if d.Counts.Accepted != 8 || len(d.Effects) != 4 || d.Mission.Spent != 0 {
				t.Fatal("incomplete second customer workflow")
			}
			break
		}
		await()
	}
	write(large, func(tx *core.Tx) error { _, err := tx.CommandMission(big, core.Control{Action: "pause"}); return err })
	d := read(large, big)
	if len(arrived) > 0 || d.Mission.Held != 3000 || d.Mission.Spent != 100 || d.Counts.Leased != 0 || d.Mission.State != "paused" {
		t.Fatalf("pause failed: %+v", d.Mission)
	}
	close(release)
	for {
		d = read(large, big)
		if d.Mission.Held == 0 {
			break
		}
		await()
	}
	if d.Mission.Spent != 400 || d.Mission.State != "paused" || len(d.Artifacts) != 0 || len(d.Expenses) != 4 || d.Counts.Accepted != 0 {
		t.Fatal("late returns changed state or were billed incorrectly", d.Counts, d.Mission.Spent, len(d.Artifacts))
	}
}
