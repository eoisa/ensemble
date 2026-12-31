package publication

import (
	"encoding/json"
	"maps"
	"time"

	"github.com/eoisa/isa-harness/internal/strictjson"
)

// A fresh installation grant is requested for each individual effect.
// GitHub supplies the selected repositories and permissions with the token.
type grantRequest struct {
	Repositories [1]int64          `json:"repository_ids"`
	Permissions  map[string]string `json:"permissions"`
}

func (c *client) requestedGrant() grantRequest {
	permission := map[string]string{"contents": "read", "pull_requests": "read", "checks": "read", "issues": "read"}
	if !c.dispatch.Reconcile {
		switch c.dispatch.Effect.Target {
		case "1-branch":
			permission["contents"] = "write"
		case "2-pull-request":
			if c.dispatch.Effect.Round == 0 {
				permission["pull_requests"] = "write"
			}
		case "4-issue":
			permission["issues"] = "write"
		}
	}
	return grantRequest{Repositories: [1]int64{c.cfg.RepoID}, Permissions: permission}
}

func (c *client) approvedGrant(body any) bool {
	got, ok := body.(grantRequest)
	want := c.requestedGrant()
	return ok && got.Repositories == want.Repositories && maps.Equal(got.Permissions, want.Permissions)
}

type installationGrant struct {
	Token        string            `json:"token"`
	Expires      time.Time         `json:"expires_at"`
	Selection    string            `json:"repository_selection"`
	Permissions  map[string]string `json:"permissions"`
	Repositories []struct {
		ID       int64  `json:"id"`
		FullName string `json:"full_name"`
		Private  *bool  `json:"private"`
	} `json:"repositories"`
}

func (g *installationGrant) UnmarshalJSON(b []byte) error {
	if strictjson.Object(b) != nil {
		return invalid
	}
	// GitHub can add descriptive fields. Reject duplicate keys, including
	// case aliases, without depending on every field in a full repo object.
	type wire installationGrant
	return json.Unmarshal(b, (*wire)(g))
}

func (c *client) acceptsGrant(g installationGrant, issued, now time.Time) bool {
	if g.Token == "" || len(g.Token) > 8192 || g.Selection != "selected" || len(g.Repositories) != 1 ||
		!g.Expires.After(now) || g.Expires.After(issued.Add(time.Hour+2*time.Minute)) {
		return false
	}
	for i := 0; i < len(g.Token); i++ {
		if g.Token[i] < 0x21 || g.Token[i] > 0x7e {
			return false
		}
	}
	r := g.Repositories[0]
	if r.ID != c.cfg.RepoID || r.FullName != c.cfg.Repository || r.Private == nil || *r.Private != c.cfg.Private {
		return false
	}
	want := c.requestedGrant().Permissions
	// The only extra field this broker accepts is read-only metadata.
	if g.Permissions["metadata"] == "read" {
		want["metadata"] = "read"
	}
	return maps.Equal(g.Permissions, want)
}
