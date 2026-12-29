// Package config separates identities, service settings and secrets.
// Only the demo initializer writes credentials, with mode 0600.
package config

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/eoisa/isa-harness/internal/core"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type Account struct {
	core.Member
	Subject   string `json:"subject,omitempty"`
	KeyDigest string `json:"keyDigest,omitempty"`
}
type Route struct {
	Provider    string `json:"provider"`
	Model       string `json:"model"`
	Secret      string `json:"secretEnv"`
	InputRate   int64  `json:"inputMicrosPerMillion"`
	OutputRate  int64  `json:"outputMicrosPerMillion"`
	MaxOutput   int    `json:"maxOutput"`
	MaxInput    int    `json:"maxInput"`
	Requests    int    `json:"requestsPerMinute"`
	Tokens      int    `json:"tokensPerMinute"`
	Concurrency int    `json:"concurrency"`
}
type GitHub struct {
	BotID        int64            `json:"botId"`
	App          int64            `json:"appId"`
	Installation int64            `json:"installationId"`
	Key          string           `json:"keyEnv"`
	Repository   string           `json:"repository"`
	RepoID       int64            `json:"repositoryId"`
	Issue        int              `json:"issue"`
	IssueID      int64            `json:"issueId"`
	Base         string           `json:"base"`
	Files        []string         `json:"files"`
	Checks       map[string]int64 `json:"checks"`
	Snapshot     string           `json:"snapshot"`
	TrustedCI    bool             `json:"isolatedCI"`
	Private      bool             `json:"private"`
}
type Sandbox struct {
	Module   string `json:"module"`
	Digest   string `json:"sha256"`
	Snapshot string `json:"snapshot"`
}
type Workspace struct {
	core.Scope
	Policy      core.Workspace   `json:"policy"`
	Accounts    []Account        `json:"accounts"`
	Routes      map[string]Route `json:"routes,omitempty"`
	GitHub      *GitHub          `json:"github,omitempty"`
	Sandbox     *Sandbox         `json:"sandbox,omitempty"`
	VoiceSecret string           `json:"voiceSecretEnv,omitempty"`
}
type OIDC struct {
	Issuer   string `json:"issuer"`
	ClientID string `json:"clientId"`
	Secret   string `json:"secretEnv"`
}
type Config struct {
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
	data, _ := json.Marshal([]any{w.Scope, w.Routes, w.GitHub, w.Sandbox})
	return core.Digest(data)
}
func (c *Config) Scopes() []core.Scope {
	var out []core.Scope
	for _, w := range c.Workspaces {
		out = append(out, w.Scope)
	}
	return out
}
func (c Config) Validate() error {
	u, err := url.Parse(c.Origin)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || len(c.Workspaces) == 0 {
		return errors.New("invalid origin or empty workspace list")
	}
	if c.Demo {
		if u.Hostname() != "127.0.0.1" || u.Scheme != "http" || c.OIDC != nil {
			return errors.New("demo mode requires an HTTP loopback origin")
		}
	} else if u.Scheme != "https" {
		return errors.New("non-demo deployments require an HTTPS origin")
	}
	seen := map[core.Scope]bool{}
	tokens := map[string]bool{}
	for _, w := range c.Workspaces {
		if !w.Scope.Valid() || seen[w.Scope] || w.Policy.ID != w.Space || w.Policy.Budget < 1 || w.Policy.MaxWorkers < 1 || len(w.Accounts) == 0 {
			return errors.New("invalid or duplicate workspace")
		}
		seen[w.Scope] = true
		if c.Demo && (len(w.Routes) > 0 || w.GitHub != nil || w.Sandbox != nil || w.VoiceSecret != "") {
			return errors.New("demo sign-in and live integrations are mutually exclusive")
		}
		names, subjects := map[string]bool{}, map[string]bool{}
		for _, a := range w.Accounts {
			if !core.ValidID(a.ID) || names[a.ID] || a.ID == "isa-system" {
				return errors.New("invalid or duplicate member")
			}
			names[a.ID] = true
			if a.KeyDigest != "" {
				if tokens[a.KeyDigest] || len(a.KeyDigest) != 64 {
					return errors.New("invalid or duplicate token digest")
				}
				tokens[a.KeyDigest] = true
			}
			if a.Subject != "" {
				if subjects[a.Subject] || c.OIDC == nil {
					return errors.New("invalid OIDC binding")
				}
				subjects[a.Subject] = true
			}
		}
	}
	if c.OIDC != nil && (!strings.HasPrefix(c.OIDC.Issuer, "https://") || c.OIDC.ClientID == "" || os.Getenv(c.OIDC.Secret) == "") {
		return errors.New("OIDC issuer, client and secret are required")
	}
	return nil
}
func Read(path string) (*Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var c Config
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if err = dec.Decode(&c); err != nil {
		return nil, err
	}
	if err = dec.Decode(new(any)); err != io.EOF {
		return nil, errors.New("additional content after config")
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
		w := Workspace{Scope: core.Scope{Tenant: os.Getenv("ISA_TEST_NAMESPACE") + team.id, Space: "product"}, Policy: core.Workspace{ID: "product", Name: team.name, Budget: 100 * core.Micro, MaxWorkers: 35000, AllowLarge: true}}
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
