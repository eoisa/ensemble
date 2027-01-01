// Package publication is a single-purpose GitHub App broker. No URL,
// repository, branch, issue, title or credential comes from a model response.
package publication

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/sandbox"
	"github.com/eoisa/isa-harness/internal/strictjson"
	"github.com/golang-jwt/jwt/v5"
)

var (
	repoName     = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9][A-Za-z0-9._-]*$")
	branchName   = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]{0,80}$")
	sha          = regexp.MustCompile("^[a-f0-9]{40}$")
	missing      = errors.New("no match in complete listing")
	absentBranch = errors.New("mission ref not found")
	invalid      = errors.New("GitHub state differs from the authorized target")
	ambiguous    = errors.New("unconfirmed GitHub response")
)

type Publisher struct {
	Config    *config.Config
	Authorize func(context.Context, core.Dispatch) error
	Transport http.RoundTripper
}

func Validate(c *config.Config) error {
	if err := ValidateDestinations(c); err != nil {
		return err
	}
	for _, w := range c.Workspaces {
		if w.ProcessLogins != nil && w.Sandbox != nil && w.Sandbox.Function != nil && w.Sandbox.Function.Holdout != nil {
			if err := sandbox.Validate(*w.Sandbox); err != nil {
				return err
			}
		}
		if g := w.GitHub; g != nil {
			if _, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(os.Getenv(g.Key))); err != nil {
				return errors.New("missing or invalid GitHub App key")
			}
		}
	}
	return nil
}

// ValidateDestinations checks publication policy without reading worker secrets.
func ValidateDestinations(c *config.Config) error {
	repos := map[int64]bool{}
	for _, w := range c.Workspaces {
		g := w.GitHub
		if g == nil {
			continue
		}
		if !g.TrustedCI || !repoName.MatchString(g.Repository) || !branchName.MatchString(g.Base) || g.App <= 0 || g.Installation <= 0 || g.Issue <= 0 || g.IssueID <= 0 || g.BotID <= 0 || g.RepoID <= 0 || repos[g.RepoID] || len(g.Checks) == 0 || len(g.Files) == 0 || w.Sandbox == nil || w.Sandbox.Snapshot != g.Snapshot {
			return errors.New("publication requires a unique approved repository, protected checker, safe CI, stable numeric IDs, paths and required checks")
		}
		if err := w.ValidateCorrections(); err != nil {
			return err
		}
		repos[g.RepoID] = true
		for _, p := range g.Files {
			if !project.Modifiable(p) {
				return errors.New("unapproved publication path")
			}
		}
		for name, id := range g.Checks {
			if name == "" || id <= 0 {
				return errors.New("CI checks require a name and a trusted App ID")
			}
		}
	}
	return nil
}

type client struct {
	checkpoint          checkpoint
	ctx                 context.Context
	cfg                 config.GitHub
	token               string
	expires             time.Time
	dispatch            core.Dispatch
	prefix, branch, url string
	authorize           func(context.Context, core.Dispatch) error
	http                http.Client
	wrote               bool
}

func (c *client) request(method, path string, data, dest any) error {
	if c.authorize == nil || c.authorize(c.ctx, c.dispatch) != nil {
		c.checkpoint = dispatchAuthority
		return core.ErrStale
	}
	if method != "GET" && (method != "POST" || !c.approvedWrite(path, data)) {
		return invalid
	}
	issue := path == fmt.Sprintf("/app/installations/%d/access_tokens", c.cfg.Installation)
	if c.token == "" || issue && (method != "POST" || !c.expires.IsZero()) ||
		!issue && (!time.Now().Before(c.expires) || (path != "/graphql" && path != c.prefix && !strings.HasPrefix(path, c.prefix+"/"))) {
		return invalid
	}
	var body io.Reader
	if data != nil {
		b, err := json.Marshal(data)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(c.ctx, method, "https://api.github.com"+path, body)
	if err != nil {
		return invalid
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "isa-harness")
	if method == "POST" && !strings.HasPrefix(path, "/app/") {
		c.wrote = true
	}
	res, err := c.http.Do(req)
	if err != nil {
		return ambiguous
	}
	defer res.Body.Close()
	// Require a complete response. Never follow URLs supplied by a remote
	// service or infer absence from a partial view of a collection.
	if len(res.Header.Values("Content-Range")) != 0 || len(res.Header.Values("Link")) != 0 {
		return invalid
	}
	// A 404 can also mean access was denied. Only allow the create-only
	// mission ref operation to consider it, never a PR or comment search.
	if method == http.MethodGet && res.StatusCode == http.StatusNotFound && path == c.prefix+"/git/ref/heads/"+c.branch {
		return absentBranch
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || issue && res.StatusCode != http.StatusCreated ||
		method == http.MethodGet && res.StatusCode != http.StatusOK {
		return ambiguous
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil || len(b) >= 16<<20 || strictjson.Document(b) != nil || json.Unmarshal(b, dest) != nil {
		return ambiguous
	}
	return nil
}
func (c *client) get(path string, dest any) error { return c.request("GET", c.prefix+path, nil, dest) }
func (c *client) post(path string, body, dest any) error {
	return c.request("POST", c.prefix+path, body, dest)
}
func (c *client) login() error {
	now := time.Now()
	key, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(os.Getenv(c.cfg.Key)))
	if err != nil {
		return invalid
	}
	c.expires = time.Time{}
	c.token, err = jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.RegisteredClaims{
		IssuedAt: jwt.NewNumericDate(now.Add(-time.Minute)), ExpiresAt: jwt.NewNumericDate(now.Add(4 * time.Minute)), Issuer: strconv.FormatInt(c.cfg.App, 10),
	}).SignedString(key)
	if err != nil {
		return invalid
	}
	var res installationGrant
	err = c.request("POST", fmt.Sprintf("/app/installations/%d/access_tokens", c.cfg.Installation), c.requestedGrant(), &res)
	c.token = ""
	if err != nil {
		return err
	}
	if !c.acceptsGrant(res, now, time.Now()) {
		return invalid
	}
	c.token, c.expires = res.Token, res.Expires
	return nil
}

type object struct {
	SHA string `json:"sha"`
}

func (p *Publisher) Publish(ctx context.Context, d core.Dispatch) core.Result {
	w := p.Config.Workspace(d.Scope)
	if w == nil || w.GitHub == nil || !w.GitHub.TrustedCI || w.Binding() != d.Mission.Binding || d.Mission.Mode != core.Connected || !d.Mission.Publish || d.Snapshot.ID != w.GitHub.Snapshot || !d.Verdict.Passed || d.Verdict.Verifies != d.Candidate.ID || d.Verdict.Hash != d.Candidate.Hash || !core.ValidID(d.Mission.ID) {
		return core.Result{Failed: true, Detail: "Publication grant or target changed"}
	}
	g := *w.GitHub
	if !authorizedRound(d, g) {
		return core.Result{Failed: true, Detail: "Follow-up publication authority or prior receipts changed"}
	}
	required := w.Sandbox != nil && w.Sandbox.Function != nil && w.Sandbox.Function.Holdout != nil
	each := required && w.Sandbox.Function.Holdout.RequireEachFile
	if required != d.Mission.RequireHoldout || each != d.Mission.RequireEachFile {
		return core.Result{Failed: true, Detail: "Owner acceptance policy changed"}
	}
	if d.CheckingHoldout() {
		return sandbox.CheckRelease(ctx, *w.Sandbox, d)
	}
	if !d.ReleasePassed() {
		return core.Result{Failed: true, Detail: "The selected change lacks owner acceptance"}
	}
	c := client{ctx: ctx, cfg: g, prefix: "/repos/" + g.Repository, branch: "isa/" + d.Mission.ID, url: "https://github.com/" + g.Repository, authorize: p.Authorize, dispatch: d, http: http.Client{Timeout: 12 * time.Second, Transport: p.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	var result core.Result
	err := c.login()
	if err == nil {
		err = c.preflight()
	}
	if err == nil {
		result, err = c.perform()
	}
	if err == nil {
		return result
	}
	if c.wrote || d.Reconcile {
		return core.Result{Unknown: true, Detail: "The original write remains unconfirmed and will not be repeated. " + c.checkpoint.detail()}
	}
	return core.Result{Failed: true, Detail: c.checkpoint.detail()}
}
