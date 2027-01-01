package staging

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/strictjson"
)

// Test listeners are owned by the operator. They need no application
// protocol and must be reachable on 443 from their corresponding role.
// No address or network rule is added to the allowlist by this feature.
type StartupCheck struct {
	Identity    netip.Addr  `json:"identity"`
	Providers   netip.Addr  `json:"providers"`
	Publication *netip.Addr `json:"publication,omitempty"`
}

const StartupEnvironment = "ENSEMBLE_STARTUP_CHECK"

type startupTargets struct {
	Role string `json:"role"`
	StartupCheck
}

func (s StartupCheck) addresses() []netip.Addr {
	list := []netip.Addr{s.Identity, s.Providers}
	if s.Publication != nil {
		list = append(list, *s.Publication)
	}
	return list
}

func (s StartupCheck) valid() bool {
	seen := map[netip.Addr]bool{}
	for _, ip := range s.addresses() {
		if !ip.Is4() || !ip.IsPrivate() || seen[ip] {
			return false
		}
		seen[ip] = true
	}
	return true
}

func containsIP(networks []netip.Prefix, ip netip.Addr) bool {
	for _, prefix := range networks {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}

func (p Plan) startupValid() bool {
	s := p.Startup
	if s == nil {
		return true
	}
	if !s.valid() || (s.Publication != nil) != (p.Publisher != nil) {
		return false
	}
	for i, ip := range s.addresses() {
		for j, networks := range [][]netip.Prefix{p.Identity, p.Providers, p.Publication} {
			if containsIP(networks, ip) != (i == j) {
				return false
			}
		}
		if p.Database.Port == 443 && containsIP(p.Database.Addresses, ip) {
			return false
		}
	}
	return true
}

func (p Plan) initCheck(kind string, resources object) object {
	data, _ := json.Marshal(startupTargets{Role: kind, StartupCheck: *p.Startup})
	return object{
		"name": "check-isolation", "image": p.Image, "imagePullPolicy": "IfNotPresent",
		"command": []string{"/ensemble"}, "args": []string{"check-isolation"},
		"env": []object{{"name": StartupEnvironment, "value": string(data)}},
		"securityContext": object{"allowPrivilegeEscalation": false, "readOnlyRootFilesystem": true,
			"capabilities": object{"drop": []string{"ALL"}}},
		"resources": resources,
	}
}

type reachability byte

const (
	unknownPath reachability = iota
	connected
	timedOut
)

func observeTCP(ctx context.Context, ip netip.Addr) reachability {
	addr := netip.AddrPortFrom(ip, 443).String()
	d := net.Dialer{Timeout: 1800 * time.Millisecond}
	conn, err := d.DialContext(ctx, "tcp4", addr)
	if conn != nil {
		_ = conn.Close()
	}
	var op *net.OpError
	switch {
	case ctx.Err() != nil:
		return unknownPath
	case err == nil && conn != nil:
		return connected
	case errors.As(err, &op) && op.Timeout() && op.Op == "dial" && op.Addr != nil && op.Addr.String() == addr:
		return timedOut
	default:
		return unknownPath
	}
}

type checkTCP func(context.Context, netip.Addr) reachability

func runStartupCheck(ctx context.Context, raw string, observe checkTCP, pause time.Duration) error {
	var test startupTargets
	if len(raw) > 512 || strictjson.Decode(strings.NewReader(raw), &test, 512) != nil || !test.valid() {
		return errors.New("invalid isolation test configuration")
	}
	var allowed netip.Addr
	switch test.Role {
	case api:
		allowed = test.Identity
	case worker:
		allowed = test.Providers
	case publisher:
		if test.Publication != nil {
			allowed = *test.Publication
		}
	}
	if !allowed.IsValid() {
		return errors.New("invalid isolation test role")
	}
	for round := 0; round < 2; round++ {
		if round > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(pause):
			}
		}
		// A positive contact to a forbidden listener fails this attempt. Even
		// a refused connection is inconclusive. Keep the error free of IPs.
		for _, other := range test.addresses() {
			if err := ctx.Err(); err != nil {
				return err
			}
			if other != allowed && observe(ctx, other) != timedOut {
				return errors.New("startup blocked: required isolation was not observed")
			}
		}
		if ctx.Err() != nil || observe(ctx, allowed) != connected {
			return errors.New("startup blocked: positive network control unavailable")
		}
	}
	return ctx.Err()
}

// CheckIsolation runs inside the credential-free init container only. A
// failed attempt terminates immediately. A restart must repeat both rounds.
func CheckIsolation(ctx context.Context, raw string) error {
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	return runStartupCheck(ctx, raw, observeTCP, 250*time.Millisecond)
}
