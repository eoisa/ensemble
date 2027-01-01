package config

import (
	"slices"
	"testing"

	"github.com/eoisa/ensemble/internal/core"
)

func hosted() Config {
	return Config{
		Origin: "https://ensemble.example.org",
		OIDC:   &OIDC{Issuer: "https://login.example.org/realm", ClientID: "app", Secret: "ENSEMBLE_IDENTITY_SECRET"},
		Workspaces: []Workspace{
			{Scope: core.Scope{Tenant: "one", Space: "space"}, Policy: core.Workspace{ID: "space", Name: "Studio", Budget: 5000, MaxWorkers: 16},
				Accounts: []Account{
					{Member: core.Member{ID: "admin", Name: "Admin", Role: "admin"}, Subject: "subject-1"},
					{Member: core.Member{ID: "service", Name: "Job runner", Role: "service"}, KeyDigest: core.Digest([]byte("generated test input"))},
				}},
		},
	}
}
func TestHostedBindings(t *testing.T) {
	c := hosted()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	d := c.Installation()[0]
	slices.Reverse(c.Workspaces[0].Accounts)
	if c.Installation()[0].Digest != d.Digest {
		t.Fatal("order affected digest")
	}
	c.Workspaces[0].Accounts[0].KeyDigest = core.Digest([]byte("different test input"))
	rotated := c.Installation()[0]
	if rotated.Digest == d.Digest || rotated.Principals["service"] != d.Principals["service"] {
		t.Fatal("token rotation identity")
	}
	c.OIDC.Issuer = "https://other.example.org"
	if c.Installation()[0].Principals["admin"] == d.Principals["admin"] {
		t.Fatal("issuer not bound")
	}
	for name, change := range map[string]func(*Config){
		"admin bearer":              func(c *Config) { c.Workspaces[0].Accounts[0].KeyDigest = core.Digest([]byte("bad")) },
		"service browser":           func(c *Config) { c.Workspaces[0].Accounts[1].Subject = "sid" },
		"no issuer":                 func(c *Config) { c.OIDC = nil },
		"no administrator":          func(c *Config) { c.Workspaces[0].Accounts[0].Disabled = true },
		"missing subject":           func(c *Config) { c.Workspaces[0].Accounts[0].Subject = "" },
		"issuer confusion":          func(c *Config) { c.OIDC.Issuer = "https://login.example.org/?override=1" },
		"session state":             func(c *Config) { c.Workspaces[0].Accounts[0].Revision = 1 },
		"config overwrites spend":   func(c *Config) { c.Workspaces[0].Policy.Spent = 1 },
		"limit past supported band": func(c *Config) { c.Workspaces[0].Policy.MaxWorkers = 35001 },
	} {
		t.Run(name, func(t *testing.T) {
			v := hosted()
			change(&v)
			if v.Validate() == nil {
				t.Fatal("inconsistent configuration accepted")
			}
		})
	}
}
