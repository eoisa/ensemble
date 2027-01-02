// Package config separates identities, service settings and secrets.
// Only the demo initializer writes credentials, with mode 0600.
package config

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/strictjson"
	"github.com/eoisa/ensemble/internal/workset"
)

type Account struct {
	core.Member
	Subject   string `json:"subject,omitempty"`
	KeyDigest string `json:"keyDigest,omitempty"`
}
type Route struct {
	AccountID    string `json:"accountId"`
	KeyDigest    string `json:"keyDigest"`
	Stream       bool   `json:"stream,omitempty"`
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	ReceiptModel string `json:"receiptModel,omitempty"`
	Secret       string `json:"secretEnv"`
	InputRate    int64  `json:"inputMicrosPerMillion"`
	OutputRate   int64  `json:"outputMicrosPerMillion"`
	MaxOutput    int    `json:"maxOutput"`
	MaxInput     int    `json:"maxInput"`
	Requests     int    `json:"requestsPerMinute"`
	Tokens       int    `json:"tokensPerMinute"`
	Concurrency  int    `json:"concurrency"`
}
type GitHub struct {
	RepairLimit  int               `json:"repairLimit,omitempty"`
	RepairHints  map[string]string `json:"repairHints,omitempty"`
	BotID        int64             `json:"botId"`
	App          int64             `json:"appId"`
	Installation int64             `json:"installationId"`
	Key          string            `json:"keyEnv"`
	Repository   string            `json:"repository"`
	RepoID       int64             `json:"repositoryId"`
	Issue        int               `json:"issue"`
	IssueID      int64             `json:"issueId"`
	Base         string            `json:"base"`
	Files        []string          `json:"files"`
	Checks       map[string]int64  `json:"checks"`
	Snapshot     string            `json:"snapshot"`
	TrustedCI    bool              `json:"isolatedCI"`
	Private      bool              `json:"private"`
}

// HoldoutPin identifies extra owner examples on the publisher. They are
// evaluated only for the final candidate of each publication round.
type HoldoutPin struct {
	RequireEachFile bool   `json:"requireEachFile,omitempty"`
	File            string `json:"file"`
	SHA256          string `json:"sha256"`
}

// FunctionPin binds an operator's detached JS acceptance tests. The
// API sees this description but only the worker opens the private file.
type FunctionPin struct {
	Holdout        *HoldoutPin `json:"holdout,omitempty"`
	PairStatements bool        `json:"pairStatements,omitempty"`
	File           string      `json:"file"`
	SHA256         string      `json:"sha256"`
	Review         string      `json:"sourceReview"`
}
type Sandbox struct {
	Function     *FunctionPin `json:"function,omitempty"`
	TestProgress bool         `json:"testProgress,omitempty"`
	Module       string       `json:"module"`
	Digest       string       `json:"sha256"`
	Snapshot     string       `json:"snapshot"`
}

func (p Sandbox) ValidFunction() bool {
	f := p.Function
	if f == nil {
		return true
	}
	if h := f.Holdout; h != nil {
		if !filepath.IsAbs(h.File) || filepath.Clean(h.File) != h.File || h.File == f.File || h.File == p.Module ||
			!digestPattern.MatchString(h.SHA256) || h.SHA256 == f.SHA256 || h.SHA256 == p.Digest {
			return false
		}
	}
	return p.TestProgress && core.ValidID(p.Snapshot) && digestPattern.MatchString(p.Digest) &&
		filepath.IsAbs(p.Module) && filepath.Clean(p.Module) == p.Module && filepath.IsAbs(f.File) && filepath.Clean(f.File) == f.File &&
		f.File != p.Module && digestPattern.MatchString(f.SHA256) && digestPattern.MatchString(f.Review)
}

type Evaluator struct {
	AccountReadings bool                  `json:"accountReadings,omitempty"`
	Engine          string                `json:"engine,omitempty"`
	Matrix          *workset.MatrixLimits `json:"matrix,omitempty"`
	Module          string                `json:"module,omitempty"`
	Digest          string                `json:"sha256"`
}
type Workspace struct {
	Applications  []Application       `json:"applications,omitempty"`
	ProcessLogins *core.ProcessLogins `json:"processLogins,omitempty"`
	Tools         []Tool              `json:"tools,omitempty"`
	Evaluator     *Evaluator          `json:"evaluator,omitempty"`
	core.Scope
	Policy   core.Workspace   `json:"policy"`
	Accounts []Account        `json:"accounts"`
	Routes   map[string]Route `json:"routes,omitempty"`
	GitHub   *GitHub          `json:"github,omitempty"`
	Sandbox  *Sandbox         `json:"sandbox,omitempty"`
	Voice    bool             `json:"voice,omitempty"`
}
type OIDC struct {
	Issuer   string `json:"issuer"`
	ClientID string `json:"clientId"`
	Secret   string `json:"secretEnv"`
}
type Config struct {
	Desktop    bool        `json:"desktop,omitempty"`
	Demo       bool        `json:"demo"`
	Origin     string      `json:"origin"`
	Workspaces []Workspace `json:"workspaces"`
	OIDC       *OIDC       `json:"oidc,omitempty"`
}

func (c *Config) Workspace(s core.Scope) *Workspace {
	for i := range c.Workspaces {
		if c.Workspaces[i].Scope == s {
			return &c.Workspaces[i]
		}
	}
	return nil
}

// Binding pins directions of disclosure and release to the mission revision.
func (w Workspace) Binding() string {
	// The deployment digest includes exact key fingerprints. A reviewed
	// rotation on the same account revokes running workers while preserving
	// the approved mission destination. Changes to the account still fence it.
	if w.Routes != nil {
		routes := make(map[string]Route, len(w.Routes))
		for role, r := range w.Routes {
			r.KeyDigest = ""
			routes[role] = r
		}
		w.Routes = routes
	}
	parts := []any{w.Scope, w.Routes, w.GitHub, w.Sandbox}
	if w.ProcessLogins != nil {
		// Rotating physical roles retires the deployment, while preserving
		// the approved destination and the requirement for separated duties.
		parts = append(parts, "separate-publisher-v1")
	}
	if w.Evaluator != nil {
		parts = append(parts, w.Evaluator)
	}
	if len(w.Tools) > 0 {
		parts = append(parts, w.Tools)
	}
	data, _ := json.Marshal(parts)
	return core.Digest(data)
}

// MatrixLimits is opt-in in hosted deployments. Loopback exercises are
// bounded even when the device checker is enabled.
func (c *Config) MatrixLimits(scope core.Scope) workset.MatrixLimits {
	w := c.Workspace(scope)
	if w == nil {
		return workset.MatrixLimits{}
	}
	if w.Evaluator != nil && w.Evaluator.Matrix != nil {
		return *w.Evaluator.Matrix
	}
	if c.Demo {
		return workset.MatrixLimits{Cases: 2_000_000, JobSeconds: 180, WorkerSeconds: 3600}
	}
	return workset.MatrixLimits{}
}
func (w *Workspace) EvaluationEngine() string {
	if w == nil || w.Evaluator == nil {
		return ""
	}
	return w.Evaluator.Engine
}

// More slots per checker let a CPU-bound policy campaign reserve
// physical cores for the API, database and other tenants. Require an
// isolated policy deployment without paid routes or publication.
func (w Workspace) AllowsSlots(slots, threads int) bool {
	if slots < 1 || slots > w.Policy.MaxWorkers {
		return false
	}
	if slots <= core.MaxPoolSlots {
		return true
	}
	return slots <= core.MaxPolicySlots && threads == 1 &&
		w.EvaluationEngine() == workset.PolicyEngine && w.Evaluator.Matrix != nil &&
		len(w.Routes) == 0 && len(w.Tools) == 0 && w.GitHub == nil && w.Sandbox == nil
}

func (c *Config) Scopes() []core.Scope {
	var out []core.Scope
	for _, w := range c.Workspaces {
		out = append(out, w.Scope)
	}
	return out
}

var digestPattern = regexp.MustCompile("^[a-f0-9]{64}$")
var envPattern = regexp.MustCompile("^[A-Z][A-Z0-9_]{2,100}$")

func (c Config) Validate() error {
	u, err := url.Parse(c.Origin)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || c.Origin != u.Scheme+"://"+u.Host || len(c.Workspaces) == 0 {
		return errors.New("invalid origin or empty workspace list")
	}
	if c.Demo || c.Desktop {
		if c.Demo && c.Desktop {
			return errors.New("desktop and demo sign-in are mutually exclusive")
		}
		if u.Hostname() != "127.0.0.1" || u.Scheme != "http" || c.OIDC != nil {
			return errors.New("local mode requires an HTTP loopback origin")
		}
	} else if u.Scheme != "https" || c.OIDC == nil {
		return errors.New("non-demo deployments require an HTTPS origin and OIDC")
	}
	seen := map[core.Scope]bool{}
	tokens := map[string]bool{}
	for _, w := range c.Workspaces {
		if !w.Scope.Valid() || seen[w.Scope] || w.Policy.ID != w.Space || w.Policy.Budget < 1 || w.Policy.Budget > 9_007_199_254_740_991 || w.Policy.MaxWorkers < 1 || w.Policy.MaxWorkers > 35000 ||
			w.Policy.Held != 0 || w.Policy.Spent != 0 || w.Policy.Revision != 0 || w.Policy.Frozen ||
			!project.SafeText(w.Policy.Name, 160) || strings.TrimSpace(w.Policy.Name) == "" || len(w.Accounts) == 0 {
			return errors.New("invalid or duplicate workspace")
		}
		if w.Policy.SinglePilot && (c.Demo || w.GitHub == nil || !w.GitHub.TrustedCI || len(w.GitHub.Files) == 0 ||
			w.Sandbox == nil || w.Sandbox.Function == nil || w.Sandbox.Snapshot != w.GitHub.Snapshot ||
			w.Routes["lead"].Provider == "" || w.Routes["builder"].Provider == "") {
			return errors.New("singlePilot requires connected lead and builder routes, a detached function suite and its GitHub destination with isolated CI")
		}
		if w.ProcessLogins != nil && (c.Demo || len(c.Workspaces) != 1 || w.GitHub == nil || !w.ProcessLogins.Valid()) {
			return errors.New("processLogins requires a single connected workspace, GitHub and three distinct dedicated logins")
		}
		if err := w.validateApplications(c.Desktop); err != nil {
			return err
		}
		if err := w.ValidateTools(); err != nil {
			return err
		}
		seen[w.Scope] = true
		if w.Sandbox != nil && !w.Sandbox.ValidFunction() {
			return errors.New("a detached function suite requires an absolute path, source review, pinned checker and progress")
		}
		if s := w.Sandbox; s != nil && s.Function != nil && s.Function.Holdout != nil &&
			(w.GitHub == nil || w.GitHub.Snapshot != s.Snapshot) {
			return errors.New("owner acceptance checks require a GitHub destination for the reviewed source")
		}
		if p := w.Evaluator; p != nil && (!digestPattern.MatchString(p.Digest) ||
			p.Engine == "" && !filepath.IsAbs(p.Module) ||
			p.Engine != "" && (p.Engine != workset.PolicyEngine || p.Module != "" || p.Matrix == nil)) {
			return errors.New("pin the evaluator digest and either an absolute WASI module or cel-v1 with explicit matrix limits")
		}
		if w.Evaluator != nil && w.Evaluator.AccountReadings && (c.Demo || w.Routes["lead"].Provider == "" || w.Routes["reviewer"].Provider == "") {
			return errors.New("accountReadings requires a hosted workspace with lead and reviewer routes")
		}
		if w.Evaluator != nil && w.Evaluator.Matrix != nil && !w.Evaluator.Matrix.Valid() {
			return errors.New("invalid matrix case or runtime limits")
		}
		if c.Demo && (len(w.Routes) > 0 || w.GitHub != nil || w.Sandbox != nil) {
			return errors.New("demo sign-in and live integrations are mutually exclusive")
		}
		admin := false
		names, subjects := map[string]bool{}, map[string]bool{}
		for _, a := range w.Accounts {
			if !core.ValidID(a.ID) || names[a.ID] || a.ID == "ensemble-system" {
				return errors.New("invalid or duplicate member")
			}
			names[a.ID] = true
			if a.Role != "member" && a.Role != "service" && !a.Security() || a.Revision != 0 || a.Suspended ||
				!project.SafeText(a.Name, 160) || strings.TrimSpace(a.Name) == "" {
				return errors.New("invalid account role, mutable state or name")
			}
			admin = admin || (a.Admin() && !a.Disabled)
			if !c.Demo && !c.Desktop && a.Role != "service" && (a.Subject == "" || a.KeyDigest != "") {
				return errors.New("human accounts require an issuer subject and cannot have bearer tokens")
			}
			if a.Role == "service" && (a.Subject != "" || a.KeyDigest == "") {
				return errors.New("service accounts require a bearer token digest and cannot sign in interactively")
			}
			if a.KeyDigest != "" {
				if tokens[a.KeyDigest] || !digestPattern.MatchString(a.KeyDigest) {
					return errors.New("invalid or duplicate token digest")
				}
				tokens[a.KeyDigest] = true
			}
			if a.Subject != "" {
				if subjects[a.Subject] || c.OIDC == nil || !project.SafeText(a.Subject, 255) || strings.TrimSpace(a.Subject) == "" {
					return errors.New("invalid OIDC binding")
				}
				subjects[a.Subject] = true
			}
		}
		if !admin {
			return errors.New("need an enabled administrator in every workspace")
		}
	}
	if o := c.OIDC; o != nil {
		issuer, err := url.Parse(o.Issuer)
		if err != nil || issuer.Scheme != "https" || issuer.Hostname() == "" || issuer.User != nil || issuer.RawQuery != "" || issuer.ForceQuery || issuer.Fragment != "" || o.ClientID == "" || !envPattern.MatchString(o.Secret) {
			return errors.New("an HTTPS issuer, client ID and secret environment variable are required")
		}
	}
	return c.ValidateRoutes()
}
func Read(path string) (*Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var c Config
	if err = strictjson.Decode(f, &c, 4<<20); err != nil {
		return nil, err
	}
	return &c, c.Validate()
}
func TokenPath(file string) string { return filepath.Join(filepath.Dir(file), "credentials.json") }
func save(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	if err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
func InitDemo(path, origin string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	c := Config{Demo: true, Origin: origin}
	keys := map[string]string{}
	for _, team := range []struct{ id, name string }{{"northstar", "Northstar Studio"}, {"juniper", "Juniper Labs"}} {
		w := Workspace{Scope: core.Scope{Tenant: os.Getenv("ENSEMBLE_TEST_NAMESPACE") + team.id, Space: "product"}, Policy: core.Workspace{ID: "product", Name: team.name, Budget: 100 * core.Micro, MaxWorkers: 35000, AllowLarge: true}}
		for _, m := range []core.Member{{ID: "alex", Name: "Alex Morgan", Role: "admin"}, {ID: "sam", Name: "Sam Rivera", Role: "member"}, {ID: "jo", Name: "Jo Chen", Role: "security"}, {ID: "automation", Name: "Automation", Role: "service"}} {
			key := rand.Text() + rand.Text()
			keys[team.id+"/"+m.ID] = key
			w.Accounts = append(w.Accounts, Account{Member: m, KeyDigest: core.Digest([]byte(key))})
		}
		c.Workspaces = append(c.Workspaces, w)
	}
	if err := c.Validate(); err != nil {
		return err
	}
	if err := save(TokenPath(path), keys); err != nil {
		return fmt.Errorf("creating local CLI credentials: %w", err)
	}
	return save(path, c)
}
