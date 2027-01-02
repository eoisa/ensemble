// Package terminal defines a browser-approved terminal session. Identity is
// established by the ordinary console login. No OIDC token leaves that flow.
package terminal

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/core"
	"golang.org/x/oauth2"
)

const ApplicationPrefix = "ensemble-app-v1/"
const Prefix = "ensemble-cli-v1/"

type Request struct {
	core.Principal
	Port        int    `json:"port"`
	State       string `json:"state"`
	Challenge   string `json:"challenge"`
	Control     bool   `json:"control"`
	Application string `json:"application,omitempty"`
	Access      string `json:"access,omitempty"`
}
type Approval struct {
	Request
	Match string `json:"match"`
}
type Exchange struct {
	Request
	Verifier string `json:"verifier"`
}
type Ticket struct {
	Code string `json:"code"`
}
type Session struct {
	Access  string    `json:"access"`
	Expires time.Time `json:"expires"`
}

// Only canonical, unpadded 32-byte values are accepted. No plain PKCE.
func Secret(value string) bool {
	if len(value) != 43 {
		return false
	}
	raw, e := base64.RawURLEncoding.Strict().DecodeString(value)
	return e == nil && len(raw) == 32
}
func (r Request) Valid() bool {
	client := r.Application == "" && r.Access == "" || core.ValidID(r.Application) && !r.Control && (r.Access == "full" || r.Access == "workflows")
	return client && r.Scope.Valid() && core.ValidID(r.User) && r.Port >= 1024 && r.Port <= 65535 &&
		Secret(r.State) && Secret(r.Challenge) && r.State != r.Challenge
}

func (r Request) Digest(origin string) string {
	data, _ := json.Marshal([]any{"ensemble.terminal.v1", origin, r})
	return core.Digest(data)
}

// A comparison string helps the user identify a login. It grants no access.
func (r Request) Match(origin string) string {
	d := sha256.Sum256([]byte("display " + r.Digest(origin)))
	return strings.ToUpper(hex.EncodeToString(d[:4]))
}

func mode(control bool) string {
	if control {
		return "control"
	}
	return "read"
}
func (r Request) Fragment() string {
	scope := mode(r.Control)
	if r.Application != "" {
		scope = "app:" + r.Access + ":" + r.Application
	}
	return strings.Join([]string{"terminal", r.Tenant, r.Space, r.User, scope, strconv.Itoa(r.Port), r.State, r.Challenge}, "/")
}
func ParseApplication(token string) (core.Principal, string, string, bool) {
	raw, ok := strings.CutPrefix(token, ApplicationPrefix)
	parts := strings.Split(raw, "/")
	if !ok || len(parts) != 6 || !Secret(parts[5]) {
		return core.Principal{}, "", "", false
	}
	p := core.Principal{Scope: core.Scope{Tenant: parts[0], Space: parts[1]}, User: parts[2]}
	return p, parts[3], parts[4], p.Scope.Valid() && core.ValidID(p.User) && core.ValidID(parts[3]) && (parts[4] == "workflows" || parts[4] == "full")
}
func (r Request) Token() string {
	if r.Application != "" {
		return strings.Join([]string{ApplicationPrefix + r.Tenant, r.Space, r.User, r.Application, r.Access, oauth2.GenerateVerifier()}, "/")
	}
	return strings.Join([]string{Prefix + r.Tenant, r.Space, r.User, mode(r.Control), oauth2.GenerateVerifier()}, "/")
}
func ParseToken(token string) (core.Principal, bool, bool) {
	var p core.Principal
	s, ok := strings.CutPrefix(token, Prefix)
	if !ok {
		return p, false, false
	}
	parts := strings.Split(s, "/")
	if len(parts) != 5 || !Secret(parts[4]) || (parts[3] != "read" && parts[3] != "control") {
		return p, false, false
	}
	p.Tenant, p.Space, p.User = parts[0], parts[1], parts[2]
	return p, parts[3] == "control", p.Scope.Valid() && core.ValidID(p.User)
}

func ParseFragment(raw string) (Request, bool) {
	var r Request
	parts := strings.Split(raw, "/")
	if len(parts) != 8 || parts[0] != "terminal" {
		return r, false
	}
	r.Tenant, r.Space, r.User = parts[1], parts[2], parts[3]
	r.Control = parts[4] == "control"
	if app := strings.Split(parts[4], ":"); len(app) == 3 && app[0] == "app" {
		r.Application, r.Access = app[2], app[1]
	}
	r.Port, _ = strconv.Atoi(parts[5])
	r.State, r.Challenge = parts[6], parts[7]
	return r, r.Valid() && r.Fragment() == raw
}
