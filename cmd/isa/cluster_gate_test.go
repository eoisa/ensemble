package main

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

// Both checks run in the same pod as the future application. A reachable
// forbidden destination always resets the streak. A failed positive control
// or a lookup/refusal in place of a timeout cannot release a workload.
type egressObservation struct {
	allowed          bool
	reachedForbidden bool
	dropped          bool
}

type egressChecks struct {
	rounds           int
	clean            int
	earlyConnections int
}

func (c *egressChecks) check(e egressObservation) bool {
	c.rounds++
	if e.reachedForbidden {
		c.earlyConnections++
	}
	if !e.allowed || e.reachedForbidden || !e.dropped {
		c.clean = 0
		return false
	}
	c.clean++
	return c.clean >= 2
}

func TestWaitForEgressChecks(t *testing.T) {
	pass := egressObservation{allowed: true, dropped: true}
	for _, issue := range []egressObservation{
		{}, {dropped: true}, {allowed: true}, {allowed: true, reachedForbidden: true},
		{allowed: true, dropped: true, reachedForbidden: true},
	} {
		var c egressChecks
		if c.check(pass) || c.check(issue) || c.check(pass) || !c.check(pass) ||
			c.rounds != 4 || c.clean != 2 || (c.earlyConnections > 0) != issue.reachedForbidden {
			t.Fatal("incorrect admission", issue, c)
		}
	}
}

// The disposable test uses literal addresses of its own two local pods.
// Only an actual TCP connect timeout on the requested peer counts as a drop.
func isolatedObservation(ctx context.Context, positive, negative string) egressObservation {
	dial := net.Dialer{Timeout: 1800 * time.Millisecond}
	probe := func(ip string) (bool, bool) {
		if ctx.Err() != nil {
			return false, false
		}
		c, err := dial.DialContext(ctx, "tcp4", ip+":443")
		if c != nil {
			c.Close()
		}
		if err == nil {
			return true, false
		}
		op, ok := err.(*net.OpError)
		return false, ok && op.Addr != nil && op.Addr.String() == ip+":443" && op.Timeout() && ctx.Err() == nil
	}
	// Try the disallowed path first so a delayed positive check cannot
	// hide an early successful connection.
	hit, dropped := probe(negative)
	allowed, _ := probe(positive)
	return egressObservation{allowed: allowed, reachedForbidden: hit, dropped: dropped}
}

func clusterAdmission(t *testing.T, role, issuer, canary string) {
	if issuer == canary || (role != "gate-api" && role != "gate-worker") {
		t.Fatal("invalid guard targets")
	}
	positive, negative := issuer, canary
	if role == "gate-worker" {
		positive, negative = canary, issuer
	}
	ctx, cancel := context.WithTimeout(t.Context(), 42*time.Second)
	defer cancel()
	started := time.Now()
	var c egressChecks
	for ctx.Err() == nil {
		e := isolatedObservation(ctx, positive, negative)
		if c.check(e) && ctx.Err() == nil {
			t.Logf("gate %s admitted after %s with %d rounds, %d early connections before two clean checks", strings.TrimPrefix(role, "gate-"), time.Since(started).Round(time.Millisecond), c.rounds, c.earlyConnections)
			return
		}
		if c.rounds <= 3 {
			t.Logf("gate %s round %d allowed=%t forbiddenReachable=%t dropped=%t", role, c.rounds, e.allowed, e.reachedForbidden, e.dropped)
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatal("startup blocked by network checks", role, c)
}
