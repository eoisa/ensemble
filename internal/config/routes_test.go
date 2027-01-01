package config

import (
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/core"
)

func validModel() Route {
	return Route{Provider: "openai", AccountID: "test-project", Model: "demo-open", Secret: "MODEL_TOKEN", KeyDigest: core.Digest([]byte("test-credential")), InputRate: 2_000_000, OutputRate: 10_000_000, MaxInput: 32000, MaxOutput: 4096, Tokens: 500000, Requests: 100, Concurrency: 8}
}

func TestModelBinding(t *testing.T) {
	c := hosted()
	r := validModel()
	c.Workspaces[0].Routes = map[string]Route{"lead": r, "reviewer": r}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	version := c.Installation()[0]
	if len(version.ProviderKeys) != 1 || !r.Matches("test-credential") {
		t.Fatal("missing credential")
	}
	for _, key := range []string{"", "wrong", "test-credential\r", "test-credential ", "test-credential\n", "test-credential\x00"} {
		if r.Matches(key) {
			t.Fatal("unapproved credential passed")
		}
	}
	replacement := r
	replacement.KeyDigest = core.Digest([]byte("replacement"))
	c.Workspaces[0].Routes = map[string]Route{"lead": replacement, "reviewer": replacement}
	after := c.Installation()[0]
	if after.Digest == version.Digest || after.Binding != version.Binding || replacement.QuotaID() != r.QuotaID() || !replacement.Matches("replacement") {
		t.Fatal("secret rotation moved a quota or preserved a stale policy")
	}
	another := r
	another.Secret = "OTHER_KEY"
	c.Workspaces[0].Routes["lead"] = another
	if err := c.Validate(); err != nil {
		t.Fatal("two credentials on one quota", err)
	}
	if len(c.Installation()[0].ProviderKeys) != 2 {
		t.Fatal("lost credential binding")
	}
	another.AccountID = "new-project"
	c.Workspaces[0].Routes["lead"] = another
	if c.Installation()[0].Binding == after.Binding || another.QuotaID() == replacement.QuotaID() {
		t.Fatal("account change did not revoke the delegation")
	}
}

func TestModelConfigConflicts(t *testing.T) {
	for name, tamper := range map[string]func(*Route){
		"empty account":                      func(r *Route) { r.AccountID = "" },
		"invalid id":                         func(r *Route) { r.AccountID = "group/account" },
		"missing digest":                     func(r *Route) { r.KeyDigest = "" },
		"invalid digest":                     func(r *Route) { r.KeyDigest = strings.Repeat("0", 64) },
		"secret reuse":                       func(r *Route) { r.Secret = "ENSEMBLE_ADMIN_URL" },
		"issuer reuse":                       func(r *Route) { r.Secret = hosted().OIDC.Secret },
		"account alias":                      func(r *Route) { r.AccountID = "another" },
		"provider alias":                     func(r *Route) { r.Provider = "anthropic" },
		"service token":                      func(r *Route) { r.KeyDigest = hosted().Workspaces[0].Accounts[1].KeyDigest; r.Secret = "OTHER_KEY" },
		"different secrets at one reference": func(r *Route) { r.KeyDigest = core.Digest([]byte("conflict")) },
		"different rate":                     func(r *Route) { r.Requests++ },
		"different concurrency":              func(r *Route) { r.Concurrency++ },
		"different tokens":                   func(r *Route) { r.Tokens++ },
		"unknown provider":                   func(r *Route) { r.Provider = "other" },
		"unsafe output":                      func(r *Route) { r.MaxOutput = 1 },
	} {
		t.Run(name, func(t *testing.T) {
			c := hosted()
			r := validModel()
			tamper(&r)
			c.Workspaces[0].Routes = map[string]Route{"lead": validModel(), "analyst": r}
			if c.Validate() == nil {
				t.Fatal("unsafe policy accepted")
			}
		})
	}
	c := hosted()
	c.Workspaces[0].Routes = map[string]Route{"lead": validModel()}
	peer := hosted().Workspaces[0]
	peer.Tenant = "second"
	peer.Accounts = peer.Accounts[:1]
	r := validModel()
	r.KeyDigest = core.Digest([]byte("different"))
	r.Secret = "OTHER_KEY"
	peer.Routes = map[string]Route{"lead": r}
	c.Workspaces = append(c.Workspaces, peer)
	if c.Validate() == nil {
		t.Fatal("a provider account shared by customers")
	}
}
