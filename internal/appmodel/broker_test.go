package appmodel

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/eoisa/ensemble/internal/core"
)

func TestOneLiveDelivery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var b Broker
		s := core.Scope{Tenant: "local", Space: "first"}
		m := core.Mission{ID: "test", Owner: "owner", Revision: 1, Generation: 2, State: "running", ApplicationModel: &core.ApplicationModel{Grant: "grant"}}
		turn := ApplicationTurn{ID: "attempt", Role: "analyst", System: "system", Input: "input", MaxTokens: 4096}
		claim := ClaimApplicationTurn{Grant: "grant", Revision: 1, Generation: 2}
		answer := ApplicationResult{Turn: turn.ID, Grant: "grant", Text: "output"}
		received := make(chan ApplicationResult, 1)
		go func() {
			value, err := b.Invoke(t.Context(), s, m, turn)
			if err != nil {
				t.Error(err)
			}
			received <- value
		}()
		synctest.Wait()
		if err := b.Complete(s, m, answer); !errors.Is(err, core.ErrStale) {
			t.Fatal("accepted answer before claim")
		}
		for _, change := range []func(*core.Scope, *core.Mission, *ClaimApplicationTurn){
			func(s *core.Scope, _ *core.Mission, _ *ClaimApplicationTurn) { s.Space = "other" },
			func(_ *core.Scope, m *core.Mission, _ *ClaimApplicationTurn) { m.Owner = "other" },
			func(_ *core.Scope, m *core.Mission, _ *ClaimApplicationTurn) { m.ID = "other" },
			func(_ *core.Scope, m *core.Mission, _ *ClaimApplicationTurn) { m.State = "paused" },
			func(_ *core.Scope, m *core.Mission, c *ClaimApplicationTurn) { m.Generation++; c.Generation++ },
			func(_ *core.Scope, _ *core.Mission, c *ClaimApplicationTurn) { c.Revision++ },
			func(_ *core.Scope, _ *core.Mission, c *ClaimApplicationTurn) { c.Grant = "other" },
		} {
			other, mission, request := s, m, claim
			change(&other, &mission, &request)
			if b.Claim(other, mission, request).Turn != nil {
				t.Fatal("turn issued outside the live grant")
			}
		}
		if poll := b.Claim(s, m, claim); poll.Turn == nil || *poll.Turn != turn || b.Claim(s, m, claim).Turn != nil {
			t.Fatal("claim was not single use")
		}
		// A claimed call may outlive the connection grace period.
		time.Sleep(20 * time.Second)
		stale := m
		stale.Generation++
		if b.Complete(s, stale, answer) != core.ErrStale {
			t.Fatal("accepted stale reply")
		}
		if err := b.Complete(s, m, answer); err != nil {
			t.Fatal(err)
		}
		if b.Complete(s, m, answer) != core.ErrStale || <-received != answer {
			t.Fatal("duplicate response")
		}
	})
}

func TestInterruptedTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var b Broker
		s := core.Scope{}
		m := core.Mission{State: "running", ApplicationModel: &core.ApplicationModel{Grant: "grant"}}
		turn := ApplicationTurn{ID: "attempt"}
		if _, err := b.Invoke(t.Context(), s, m, turn); err != core.ErrIdle {
			t.Fatal("disconnected app retained a turn")
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { _, err := b.Invoke(ctx, s, m, turn); done <- err }()
		synctest.Wait()
		if b.Claim(s, m, ClaimApplicationTurn{Grant: "grant"}).Turn == nil {
			t.Fatal("missing turn")
		}
		cancel()
		if b.Complete(s, m, ApplicationResult{Grant: "grant", Turn: turn.ID, Failed: true}) != core.ErrStale || !errors.Is(<-done, context.Canceled) {
			t.Fatal("accepted an interrupted reply")
		}
	})
}
