package staging

import (
	"context"
	"encoding/json"
	"io"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func checkPlan(p *Plan) {
	a, b, c := netip.MustParseAddr("10.47.21.15"), netip.MustParseAddr("10.47.22.15"), netip.MustParseAddr("10.47.23.15")
	p.Identity = []netip.Prefix{netip.PrefixFrom(a, 32)}
	p.Providers = []netip.Prefix{netip.PrefixFrom(b, 32)}
	p.Startup = &StartupCheck{Identity: a, Providers: b}
	if p.Publisher != nil {
		p.Publication = []netip.Prefix{netip.PrefixFrom(c, 32)}
		p.Startup.Publication = &c
	}
}

func TestStartupChecksInRenderedPods(t *testing.T) {
	for _, split := range []bool{false, true} {
		c, p := example(t)
		kinds := []string{api, worker}
		if split {
			c, p = splitExample(t)
			kinds = append(kinds, publisher)
		}
		checkPlan(&p)
		checked := manifest(t, c, p)
		ordinary := p
		ordinary.Startup = nil
		before := manifest(t, c, ordinary)
		for i, kind := range kinds {
			name := "Deployment/ensemble-" + kind
			pod := at(checked[name], "spec", "template", "spec")
			if len(pod["initContainers"].([]any)) != 1 {
				t.Fatal("unexpected other init containers")
			}
			init := row(pod, "initContainers")
			proc := row(pod, "containers")
			if len(init) != 8 || len(init["env"].([]any)) != 1 || init["volumeMounts"] != nil || init["envFrom"] != nil ||
				!reflect.DeepEqual(init["resources"], proc["resources"]) || !reflect.DeepEqual(init["securityContext"], proc["securityContext"]) {
				t.Fatalf("unexpected access or resources in %s", kind)
			}
			expect(t, init, "image", p.Image, "name", "check-isolation")
			if !reflect.DeepEqual(init["command"], []any{"/ensemble"}) || !reflect.DeepEqual(init["args"], []any{"check-isolation"}) {
				t.Fatal("unexpected command")
			}
			env := row(init, "env")
			if env["name"] != StartupEnvironment {
				t.Fatal("wrong targets")
			}
			raw := env["value"].(string)
			test := startupTargets{}
			if json.Unmarshal([]byte(raw), &test) != nil || test.Role != kind || !reflect.DeepEqual(test.StartupCheck, *p.Startup) {
				t.Fatal("wrong binding")
			}
			addresses := p.Startup.addresses()
			allowed := addresses[i]
			order := slices.Delete(slices.Clone(addresses), i, i+1)
			order = append(order, allowed)
			var actual []netip.Addr
			err := runStartupCheck(t.Context(), raw, func(_ context.Context, ip netip.Addr) reachability {
				actual = append(actual, ip)
				if ip == allowed {
					return connected
				}
				return timedOut
			}, 0)
			if err != nil || !slices.Equal(actual, slices.Repeat(order, 2)) {
				t.Fatalf("check %s: %v %v", kind, actual, err)
			}
			// Check the whole deployment. A mistaken relaxation of the network
			// policy to make a positive test succeed must be detected.
			delete(pod, "initContainers")
		}
		if !reflect.DeepEqual(before, checked) {
			t.Fatal("startup changed permissions or another object")
		}
	}
}

func TestStartupRejectsInconclusiveResults(t *testing.T) {
	_, p := splitExample(t)
	checkPlan(&p)
	raw, _ := json.Marshal(startupTargets{api, *p.Startup})
	for index := range 6 {
		for _, bad := range []reachability{connected, timedOut, unknownPath} {
			if (index%3 == 2 && bad == connected) || (index%3 != 2 && bad == timedOut) {
				continue
			}
			calls := 0
			err := runStartupCheck(t.Context(), string(raw), func(_ context.Context, ip netip.Addr) reachability {
				calls++
				if calls == index+1 {
					return bad
				}
				if ip == p.Startup.Identity {
					return connected
				}
				return timedOut
			}, 0)
			if err == nil || calls != index+1 || strings.Contains(err.Error(), "10.47.") {
				t.Fatal("inconclusive startup admitted or leaked")
			}
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if runStartupCheck(ctx, string(raw), nil, 0) == nil {
		t.Fatal("started after cancellation")
	}
}

func TestStartupTargets(t *testing.T) {
	for _, alter := range []func(*Plan){
		func(p *Plan) { p.Startup.Publication = nil },
		func(p *Plan) { p.Startup.Providers = p.Startup.Identity },
		func(p *Plan) { p.Startup.Identity = netip.MustParseAddr("203.0.113.1") },
		func(p *Plan) { p.Startup.Providers = netip.MustParseAddr("10.47.21.77") },
		func(p *Plan) { p.Providers = append(p.Providers, p.Identity[0]) },
		func(p *Plan) { p.Database.Port = 443; p.Database.Addresses = p.Providers },
	} {
		c, p := splitExample(t)
		checkPlan(&p)
		alter(&p)
		if Render(io.Discard, c, p) == nil {
			t.Fatal("unreviewed or overlapping destination")
		}
	}
	_, p := example(t)
	checkPlan(&p)
	raw, _ := json.Marshal(startupTargets{api, *p.Startup})
	invalid := []string{"", string(raw[:len(raw)-1]) + `,"extra":2}`, string(raw[:len(raw)-1]) + `,"role":"api"}`, strings.Replace(string(raw), `"api"`, `"publisher"`, 1), strings.Replace(string(raw), `"api"`, `"unknown"`, 1)}
	for _, v := range []string{"127.0.0.1", "169.254.1.1", "::1", "fc00::1", "192.0.2.1", "localhost", "10.47.22.15", "10.47.21.15:8080"} {
		invalid = append(invalid, strings.Replace(string(raw), "10.47.21.15", v, 1))
	}
	for _, v := range invalid {
		if runStartupCheck(t.Context(), v, nil, 0) == nil {
			t.Fatal("unexpected address accepted")
		}
	}
}
