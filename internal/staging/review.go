package staging

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"

	"github.com/eoisa/isa-harness/internal/config"
)

// A StageInput is one independently provisioned workspace on a common cluster.
type StageInput struct {
	Policy *config.Config
	Plan   Plan
}

// Use one-based ordinals. Reports and errors must not echo any policy,
// address, environment variable, fingerprint, login or account identifier.
type Concern struct {
	First  int    `json:"first"`
	Second int    `json:"second,omitempty"`
	Reason string `json:"reason"`
}

type Footprint struct {
	Replicas    int64 `json:"replicas"`
	Slots       int64 `json:"slots"`
	Connections int64 `json:"connections"`
	CPU         int64 `json:"cpuMillis"`
	Memory      int64 `json:"memoryMiB"`
}

type Review struct {
	Workspaces int       `json:"workspaces"`
	Requested  Footprint `json:"requested"`
	Findings   []Concern `json:"findings"`
}

const MaxInputs = 32

func (f *Footprint) add(p Pool) {
	n := int64(p.Replicas)
	f.Replicas += n
	f.Slots += n * int64(p.Slots)
	f.Connections += n * int64(p.Connections)
	f.CPU += n * int64(p.CPU)
	f.Memory += n * int64(p.Memory)
}

func browserHost(origin string) string {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return ""
	}
	if strings.ContainsFunc(u.Hostname(), func(r rune) bool { return r > 127 }) {
		return ""
	}
	name := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if ip, err := netip.ParseAddr(name); err == nil {
		if ip.Zone() != "" {
			return ""
		}
		return ip.Unmap().String()
	}
	// Require a DNS name in ASCII form. Do not equate unusual numeric
	// forms with DNS names or guess a browser's IDNA normalization.
	if !hostname(name) {
		return ""
	}
	last := name[strings.LastIndexByte(name, '.')+1:]
	if strings.Trim(last, "0123456789") == "" || strings.HasPrefix(last, "0x") {
		return ""
	}
	return name
}

type inventory struct {
	host           string
	keys, accounts map[string]bool
}

func collect(c *config.Config) inventory {
	w := c.Workspaces[0]
	group := inventory{host: browserHost(c.Origin), keys: map[string]bool{}, accounts: map[string]bool{}}
	for _, a := range w.Accounts {
		if a.KeyDigest != "" {
			group.keys[a.KeyDigest] = true
		}
	}
	for _, r := range w.Routes {
		group.keys[r.KeyDigest] = true
		group.accounts[r.QuotaID()] = true
	}
	return group
}

func intersects(a, b map[string]bool) bool {
	for key := range a {
		if b[key] {
			return true
		}
	}
	return false
}

func sharedDatabase(a, b Database) bool {
	if a.Host == b.Host {
		return true
	}
	for _, x := range a.Addresses {
		for _, y := range b.Addresses {
			if x.Overlaps(y) {
				return true
			}
		}
	}
	return false
}

// ReviewSet compares complete plans for a strict separate-workspace
// rollout. It never dials a service, reads a secret or estimates throughput.
// No findings can only mean that the listed static checks did not fire.
func ReviewSet(inputs []StageInput) (Review, error) {
	if len(inputs) < 2 || len(inputs) > MaxInputs {
		return Review{}, errors.New("review 2 to 32 workspace and plan pairs")
	}
	groups := make([]inventory, len(inputs))
	report := Review{Workspaces: len(inputs), Findings: []Concern{}}
	for i, item := range inputs {
		p, c := item.Plan, item.Policy
		if len(p.Database.Addresses) > 128 || p.validate(c) != nil || c.OIDC == nil {
			return Review{}, fmt.Errorf("pair %d needs a valid connected staging plan with at most 128 database prefixes", i+1)
		}
		report.Requested.add(p.API)
		report.Requested.add(p.Workers)
		if p.Publisher != nil {
			report.Requested.add(*p.Publisher)
		}
		groups[i] = collect(c)
		if groups[i].host == "" {
			report.Findings = append(report.Findings, Concern{First: i + 1, Reason: "origin_needs_canonical_host"})
		}
		if !p.DedicatedNodes {
			report.Findings = append(report.Findings, Concern{First: i + 1, Reason: "shared_nodes"})
		}
		for j := 0; j < i; j++ {
			check := func(failed bool, reason string) {
				if failed {
					report.Findings = append(report.Findings, Concern{First: j + 1, Second: i + 1, Reason: reason})
				}
			}
			q, d := inputs[j].Plan, inputs[j].Policy
			a, b := c.Workspaces[0], d.Workspaces[0]
			check(a.Scope == b.Scope, "workspace")
			check(p.Namespace == q.Namespace, "namespace")
			// Both NetworkPolicies use this exact namespace AND label pair.
			// A gateway pod matching it could reach both customers' APIs.
			check(p.Gateway == q.Gateway, "gateway_selector")
			check(p.Gateway.Namespace == q.Namespace || q.Gateway.Namespace == p.Namespace, "gateway_in_workload_namespace")
			check(groups[i].host != "" && groups[i].host == groups[j].host, "browser_host")
			check(c.OIDC.Issuer == d.OIDC.Issuer && c.OIDC.ClientID == d.OIDC.ClientID, "oidc_client")
			check(intersects(groups[i].accounts, groups[j].accounts), "provider_account")
			check(intersects(groups[i].keys, groups[j].keys), "credential")
			if a.GitHub != nil && b.GitHub != nil {
				check(a.GitHub.Installation == b.GitHub.Installation, "github_installation")
				check(a.GitHub.RepoID == b.GitHub.RepoID || strings.EqualFold(a.GitHub.Repository, b.GitHub.Repository), "github_repository")
			}
			check(sharedDatabase(p.Database, q.Database), "database_host_or_range")
		}
	}
	return report, nil
}
