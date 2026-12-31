package publication

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Simulate an issuance response that does not honor the requested scope.
// No GET, retry or mutation may carry the returned credential.
func TestInstallationGrantBeforeRepositoryAccess(t *testing.T) {
	p, f, d := fixtureBroker(t)
	d.Effect.Target = "1-branch"
	for _, test := range []struct {
		name string
		edit func(obj)
	}{
		{"selection missing", func(g obj) { delete(g, "repository_selection") }},
		{"all repositories", func(g obj) { g["repository_selection"] = "all" }},
		{"no repositories", func(g obj) { delete(g, "repositories") }},
		{"more than one", func(g obj) { g["repositories"] = append(g["repositories"].([]obj), obj{"id": 6}) }},
		{"different repository", func(g obj) { g["repositories"].([]obj)[0]["id"] = 6 }},
		{"renamed repository", func(g obj) { g["repositories"].([]obj)[0]["full_name"] = "other/repo" }},
		{"visibility missing", func(g obj) { delete(g["repositories"].([]obj)[0], "private") }},
		{"visibility changed", func(g obj) { g["repositories"].([]obj)[0]["private"] = false }},
		{"missing permissions", func(g obj) { delete(g, "permissions") }},
		{"extra read", func(g obj) { g["permissions"].(map[string]string)["members"] = "read" }},
		{"extra write", func(g obj) { g["permissions"].(map[string]string)["issues"] = "write" }},
		{"metadata write", func(g obj) { g["permissions"].(map[string]string)["metadata"] = "write" }},
		{"missing check", func(g obj) { delete(g["permissions"].(map[string]string), "checks") }},
		{"wrong level", func(g obj) { g["permissions"].(map[string]string)["contents"] = "read" }},
		{"no token", func(g obj) { delete(g, "token") }},
		{"invalid token", func(g obj) { g["token"] = "issuer-test-token\r\nX-Test: denied" }},
		{"too large", func(g obj) { g["token"] = strings.Repeat("x", 8193) }},
		{"expired", func(g obj) { g["expires_at"] = time.Now().UTC().Add(-time.Minute) }},
		{"too long", func(g obj) { g["expires_at"] = time.Now().UTC().Add(2 * time.Hour) }},
		{"indefinite", func(g obj) { delete(g, "expires_at") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			f.editGrant = test.edit
			n := f.calls
			r := p.Publish(t.Context(), d)
			if !r.Failed || r.Unknown || r.Reference != "" || f.posts != 0 || f.calls != n+1 || f.gates != f.calls || strings.Contains(r.Detail, "issuer-test-token") {
				t.Fatal("mismatched grant was used or disclosed", f.calls-n, f.posts)
			}
		})
	}
	// A check of a possibly completed effect must not acquire write scope.
	n := f.calls
	d.Reconcile = true
	f.editGrant = func(g obj) { g["permissions"].(map[string]string)["contents"] = "write" }
	r := p.Publish(t.Context(), d)
	if !r.Unknown || r.Failed || f.calls != n+1 || f.posts != 0 {
		t.Fatal("reconciliation lost its uncertainty or used a write grant")
	}
	d.Reconcile = false
	f.editGrant = func(g obj) { g["permissions"].(map[string]string)["metadata"] = "read" }
	r = p.Publish(t.Context(), d)
	if r.Failed || r.Unknown || r.Reference == "" || f.posts != 3 {
		t.Fatal("valid token with read-only metadata was refused")
	}
}

func TestInstallationGrantAmbiguousKeys(t *testing.T) {
	for _, body := range []string{
		`{"token":"a","token":"b"}`,
		`{"permissions":{"checks":"write","Checks":"read"}}`,
		`{"repositories":[{"id":6,"ID":5}]}`,
		`{"repository_selection":"all","repository_selec\u0074ion":"selected"}`,
	} {
		var g installationGrant
		if json.Unmarshal([]byte(body), &g) == nil {
			t.Fatal("ambiguous response accepted")
		}
	}
}

func TestInstallationGrantRequestIsSpecific(t *testing.T) {
	p, _, d := fixtureBroker(t)
	d.Effect.Target = "3-checks"
	c := client{cfg: *p.Config.Workspaces[0].GitHub, dispatch: d}
	const path = "/app/installations/12/access_tokens"
	want := c.requestedGrant()
	if !c.approvedWrite(path, want) || c.approvedWrite(path, obj{}) || c.approvedWrite("/app/installations/13/access_tokens", want) {
		t.Fatal("invalid grant request boundary")
	}
	want.Repositories[0]++
	if c.approvedWrite(path, want) {
		t.Fatal("another repository accepted")
	}
	want = c.requestedGrant()
	want.Permissions["issues"] = "write"
	if c.approvedWrite(path, want) {
		t.Fatal("check was allowed to write")
	}
}

func TestCredentialAudienceAndExpiry(t *testing.T) {
	p, f, d := fixtureBroker(t)
	c := client{ctx: t.Context(), cfg: *p.Config.Workspaces[0].GitHub, dispatch: d, authorize: p.Authorize, prefix: "/repos/fiction/sample", token: "app-only"}
	c.http.Transport = f
	if c.get("", &obj{}) != invalid {
		t.Fatal("app JWT usable as a repository grant")
	}
	c.expires = time.Now().Add(time.Hour)
	if c.request("POST", "/app/installations/12/access_tokens", c.requestedGrant(), &obj{}) != invalid ||
		c.request("GET", "/repos/fiction/sample2", nil, &obj{}) != invalid {
		t.Fatal("installation grant escaped its audience")
	}
	c.expires = time.Now().Add(-time.Second)
	if c.get("", &obj{}) != invalid || f.calls != 0 {
		t.Fatal("expired credential reached transport")
	}
}
