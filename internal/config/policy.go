package config

import (
	"cmp"
	"encoding/json"
	"slices"

	"github.com/eoisa/ensemble/internal/core"
)

// Installation builds one deployment record per configured workspace. Hash
// issuer and subject independently of display names, role and login secrets.
// Rotating a service key cannot transfer a human's account or private history.
func (c *Config) Installation() []core.Deployment {
	out := make([]core.Deployment, 0, len(c.Workspaces))
	for _, w := range c.Workspaces {
		w.Accounts = slices.Clone(w.Accounts)
		slices.SortFunc(w.Accounts, func(a, b Account) int { return cmp.Compare(a.ID, b.ID) })
		record, _ := json.Marshal([]any{"ensemble-policy-v1", c.Demo, c.Origin, c.OIDC, w})
		d := core.Deployment{ProcessLogins: w.ProcessLogins, Scope: w.Scope, Policy: w.Policy, Digest: core.Digest(record), Binding: w.Binding(), Demo: c.Demo, Principals: map[string]string{}}
		if len(w.Routes) > 0 {
			d.ProviderKeys = map[string]string{}
			d.Prices = map[string]core.Quote{}
			for role, r := range w.Routes {
				d.Prices[role] = r.Quote()
				d.ProviderKeys[core.Digest([]byte("ensemble-provider-key-v1\x00"+r.KeyDigest))] = r.QuotaID()
			}
		}
		for _, a := range w.Accounts {
			var identity []string
			switch {
			case c.Desktop:
				identity = []string{"desktop", w.Applications[0].ID, a.ID}
			case c.Demo:
				identity = []string{"demo", a.ID}
			case a.Role == "service":
				identity = []string{"service", a.ID}
			default:
				identity = []string{"oidc", c.OIDC.Issuer, a.Subject}
			}
			encoded, _ := json.Marshal(identity)
			d.Principals[a.ID] = core.Digest(encoded)
			d.Members = append(d.Members, a.Member)
		}
		out = append(out, d)
	}
	return out
}
