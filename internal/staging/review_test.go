package staging

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
)

func pairedInputs(t *testing.T) []StageInput {
	t.Helper()
	c, p := splitExample(t)
	d, q := example(t)
	w := &d.Workspaces[0]
	w.Tenant = "north"
	q.Tenant = w.Tenant
	d.Origin = "https://north.example.org"
	d.OIDC.ClientID = "north-client"
	q.Namespace = "north-test"
	q.Gateway.Namespace = "north-gateway"
	q.Database.Host = "north-db.example.org"
	q.Database.Addresses = []netip.Prefix{netip.MustParsePrefix("192.0.2.19/32")}
	for role, r := range w.Routes {
		r.AccountID = "north-" + r.AccountID
		r.KeyDigest = core.Digest([]byte("north-" + r.KeyDigest))
		w.Routes[role] = r
	}
	return []StageInput{{Policy: c, Plan: p}, {Policy: d, Plan: q}}
}

func TestReviewSet(t *testing.T) {
	inputs := pairedInputs(t)
	r, err := ReviewSet(inputs)
	if err != nil || len(r.Findings) > 0 || r.Workspaces != 2 || r.Requested.Replicas != 10 || r.Requested.Slots != 32 || r.Requested.Connections != 72 {
		t.Fatalf("valid set of deployments: %+v %v", r, err)
	}
	if r.Requested.CPU != int64(10000+2*inputs[0].Plan.Publisher.CPU) || r.Requested.Memory != int64(10240+2*inputs[0].Plan.Publisher.Memory) {
		t.Fatal(r.Requested)
	}
	for _, test := range []struct {
		name   string
		change func(*StageInput)
	}{
		{"workspace", func(s *StageInput) { s.Plan.Tenant = "acme"; s.Policy.Workspaces[0].Tenant = "acme" }},
		{"namespace", func(s *StageInput) { s.Plan.Namespace = inputs[0].Plan.Namespace }},
		{"gateway_selector", func(s *StageInput) { s.Plan.Gateway = inputs[0].Plan.Gateway }},
		{"gateway_in_workload_namespace", func(s *StageInput) { s.Plan.Gateway.Namespace = inputs[0].Plan.Namespace }},
		{"browser_host", func(s *StageInput) { s.Policy.Origin = inputs[0].Policy.Origin + ":8443" }},
		{"oidc_client", func(s *StageInput) { s.Policy.OIDC.ClientID = inputs[0].Policy.OIDC.ClientID }},
		{"provider_account", func(s *StageInput) {
			for name, v := range s.Policy.Workspaces[0].Routes {
				v.AccountID = inputs[0].Policy.Workspaces[0].Routes[name].AccountID
				s.Policy.Workspaces[0].Routes[name] = v
			}
		}},
		{"credential", func(s *StageInput) {
			for name, v := range s.Policy.Workspaces[0].Routes {
				v.KeyDigest = inputs[0].Policy.Workspaces[0].Routes[name].KeyDigest
				s.Policy.Workspaces[0].Routes[name] = v
			}
		}},
		{"database_host_or_range", func(s *StageInput) { s.Plan.Database.Host = inputs[0].Plan.Database.Host }},
		{"database_host_or_range", func(s *StageInput) {
			s.Plan.Database.Addresses = []netip.Prefix{netip.MustParsePrefix("192.0.2.16/29")}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			pair := pairedInputs(t)
			test.change(&pair[1])
			for turn := 0; turn < 2; turn++ {
				r, err := ReviewSet(pair)
				if err != nil || !slices.Equal(r.Findings, []Concern{{First: 1, Second: 2, Reason: test.name}}) {
					t.Fatalf("reported %+v %v", r, err)
				}
				pair[0], pair[1] = pair[1], pair[0]
			}
		})
	}
}

func TestStageReviewScope(t *testing.T) {
	pair := pairedInputs(t)
	pair[1] = pair[0]
	r, err := ReviewSet(pair)
	if err != nil {
		t.Fatal(err)
	}
	for _, reason := range []string{"github_installation", "github_repository", "workspace", "namespace", "gateway_selector", "browser_host", "provider_account", "credential", "database_host_or_range", "oidc_client"} {
		if !slices.Contains(r.Findings, Concern{First: 1, Second: 2, Reason: reason}) {
			t.Errorf("missing %s", reason)
		}
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"acme", "example.org", "192.0.", strings.Repeat("a", 12), pair[0].Policy.Workspaces[0].GitHub.Repository} {
		if strings.Contains(string(raw), s) {
			t.Fatal("echoed configuration")
		}
	}
	valid := pairedInputs(t)
	valid[1].Plan.DedicatedNodes = false
	r, err = ReviewSet(valid)
	if err != nil || len(r.Findings) != 1 || r.Findings[0] != (Concern{First: 2, Reason: "shared_nodes"}) {
		t.Fatal(r, err)
	}
	valid[1].Policy = nil
	for _, input := range [][]StageInput{nil, valid[:1], valid, make([]StageInput, MaxInputs+1)} {
		if got, err := ReviewSet(input); err == nil || got.Workspaces != 0 {
			t.Fatal("partial result for invalid inputs")
		}
	}
}

func TestBrowserHostBoundary(t *testing.T) {
	for origin, want := range map[string]string{
		"https://North.Example.ORG.:8443": "north.example.org", "https://[::ffff:192.0.2.5]": "192.0.2.5",
		"https://127.1": "", "https://0x7f000001": "", "https://0177.1": "", "https://exämple.org": "",
		"https://[fe80::2%25en0]": "", "https://K.example": "",
	} {
		if got := browserHost(origin); got != want {
			t.Errorf("%s: %q", origin, got)
		}
	}
}

func TestSeparateGatewaySelectors(t *testing.T) {
	for _, sameNS := range []bool{false, true} {
		pair := pairedInputs(t)
		peer := &pair[1].Plan.Gateway
		peer.Application = pair[0].Plan.Gateway.Application
		if sameNS {
			peer.Namespace = pair[0].Plan.Gateway.Namespace
			peer.Application = "different-application"
		}
		for _, input := range [][]StageInput{pair, {pair[1], pair[0]}} {
			report, err := ReviewSet(input)
			if err != nil || len(report.Findings) != 0 {
				t.Fatal("partially matching selector", report.Findings, err)
			}
		}
		*peer = pair[0].Plan.Gateway
		for _, input := range [][]StageInput{pair, {pair[1], pair[0]}} {
			report, err := ReviewSet(input)
			if err != nil || !slices.Equal(report.Findings, []Concern{{First: 1, Second: 2, Reason: "gateway_selector"}}) {
				t.Fatal("shared gateway", report.Findings, err)
			}
		}
	}
}
