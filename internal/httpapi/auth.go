package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"golang.org/x/oauth2"
)

type login struct {
	scope           core.Scope
	verifier, nonce string
	expires         time.Time
}
type identities struct {
	config   *config.Config
	mu       sync.Mutex
	store    *core.Store
	pending  map[string]login
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
}

func newAuth(ctx context.Context, c *config.Config, store *core.Store) (*identities, error) {
	a := &identities{config: c, store: store, pending: map[string]login{}}
	if v := c.OIDC; v != nil {
		if os.Getenv(v.Secret) == "" {
			return nil, errors.New("OIDC secret unavailable")
		}
		provider, err := oidc.NewProvider(ctx, v.Issuer)
		if err != nil {
			return nil, err
		}
		a.oauth = oauth2.Config{Endpoint: provider.Endpoint(), ClientID: v.ClientID, ClientSecret: os.Getenv(v.Secret), Scopes: []string{oidc.ScopeOpenID}, RedirectURL: c.Origin + "/auth/callback"}
		a.verifier = provider.Verifier(&oidc.Config{ClientID: v.ClientID})
	}
	return a, nil
}
func (a *identities) cookie(name, token string, timeout int) *http.Cookie {
	c := &http.Cookie{Name: name, Value: token, Path: "/", MaxAge: timeout, Secure: !a.config.Demo, HttpOnly: true, SameSite: http.SameSiteStrictMode}
	if name == "isa_state" {
		c.SameSite = http.SameSiteLaxMode
	}
	return c
}

// A cookie supplies only an untrusted routing hint and an opaque token.
// Authorization is performed against the session row inside the business
// transaction. A credential cannot choose another scope by editing the hint.
type viewer struct {
	p                      core.Principal
	role, binding, session string
	fresh                  bool // authenticated demo API requests only
}

func (v viewer) check(t *core.Tx, fresh bool) error {
	if v.p.Scope != t.Scope || v.p.User != t.Actor.ID || v.role != t.Actor.Role {
		return core.ErrDenied
	}
	if v.session != "" {
		return t.CheckSession(v.session, v.binding, fresh)
	}
	if fresh && !v.fresh {
		return core.ErrStepUp
	}
	return nil
}

func (a *identities) binding(account config.Account) string {
	issuer := "demo"
	if a.config.OIDC != nil {
		issuer = a.config.OIDC.Issuer + "\x00" + a.config.OIDC.ClientID
	}
	return core.Digest([]byte(issuer + "\x00" + account.Subject + "\x00" + account.ID + "\x00" + account.Role))
}

func (a *identities) credential(r *http.Request) (viewer, bool) {
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		if len(token) < 24 || len(token) > 500 {
			return viewer{}, false
		}
		hash := core.Digest([]byte(token))
		for _, w := range a.config.Workspaces {
			for _, v := range w.Accounts {
				if v.KeyDigest != "" && !v.Disabled && subtle.ConstantTimeCompare([]byte(hash), []byte(v.KeyDigest)) == 1 {
					return viewer{p: core.Principal{Scope: w.Scope, User: v.ID}, role: v.Role, fresh: a.config.Demo && v.Role != "service"}, true
				}
			}
		}
		return viewer{}, false
	}
	c, err := r.Cookie("isa_session")
	if err != nil || len(c.Value) > 512 || r.Header.Get("Authorization") != "" {
		return viewer{}, false
	}
	fields := strings.Split(c.Value, "/")
	if len(fields) != 4 || len(fields[3]) < 40 {
		return viewer{}, false
	}
	p := core.Principal{Scope: core.Scope{Tenant: fields[0], Space: fields[1]}, User: fields[2]}
	workspace := a.config.Workspace(p.Scope)
	if workspace == nil {
		return viewer{}, false
	}
	for _, account := range workspace.Accounts {
		if account.ID == p.User && !account.Disabled && account.Role != "service" {
			return viewer{p: p, role: account.Role, binding: a.binding(account), session: core.Digest([]byte(c.Value))}, true
		}
	}
	return viewer{}, false
}

func (a *identities) issue(w http.ResponseWriter, r *http.Request, p core.Principal, account config.Account) bool {
	key := strings.Join([]string{p.Tenant, p.Space, p.User, rand.Text() + rand.Text()}, "/")
	err := a.store.Write(r.Context(), p, func(t *core.Tx) error {
		return t.StartSession(core.Digest([]byte(key)), a.binding(account), account.Role)
	})
	if err != nil {
		fail(w, err)
		return false
	}
	http.SetCookie(w, a.cookie("isa_session", key, 28800))
	return true
}
func (a *identities) options(w http.ResponseWriter, r *http.Request) {
	var people []map[string]string
	if a.config.Demo {
		for _, ws := range a.config.Workspaces {
			for _, v := range ws.Accounts {
				if !v.Disabled && v.Role != "service" {
					people = append(people, map[string]string{"tenant": ws.Tenant, "workspace": ws.Policy.Name, "space": ws.Space, "user": v.ID, "name": v.Name, "role": v.Role})
				}
			}
		}
	}
	send(w, 200, map[string]any{"demo": a.config.Demo, "accounts": people, "oidc": a.verifier != nil})
}
func (a *identities) signin(w http.ResponseWriter, r *http.Request) {
	var p core.Principal
	if !decode(w, r, &p) {
		return
	}
	ws := a.config.Workspace(p.Scope)
	if ws == nil {
		fail(w, core.ErrDenied)
		return
	}
	if !a.config.Demo {
		if a.verifier == nil {
			fail(w, core.ErrDenied)
			return
		}
		state := rand.Text() + rand.Text()
		flow := login{p.Scope, oauth2.GenerateVerifier(), rand.Text(), time.Now().Add(5 * time.Minute)}
		a.mu.Lock()
		for k, v := range a.pending {
			if time.Now().After(v.expires) {
				delete(a.pending, k)
			}
		}
		if len(a.pending) >= 256 {
			a.mu.Unlock()
			fail(w, core.ErrLimit)
			return
		}
		a.pending[state] = flow
		a.mu.Unlock()
		http.SetCookie(w, a.cookie("isa_state", state, 300))
		send(w, 200, map[string]string{"location": a.oauth.AuthCodeURL(state, oauth2.S256ChallengeOption(flow.verifier), oidc.Nonce(flow.nonce), oauth2.SetAuthURLParam("max_age", "0"))})
		return
	}
	for _, v := range ws.Accounts {
		if !v.Disabled && v.ID == p.User && v.Role != "service" {
			if !a.issue(w, r, p, v) {
				return
			}
			send(w, 200, p)
			return
		}
	}
	fail(w, core.ErrDenied)
}
func (a *identities) callback(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	cookie, err := r.Cookie("isa_state")
	if a.verifier == nil || err != nil || state == "" || cookie.Value != state {
		fail(w, core.ErrDenied)
		return
	}
	a.mu.Lock()
	flow, ok := a.pending[state]
	delete(a.pending, state)
	a.mu.Unlock()
	http.SetCookie(w, a.cookie("isa_state", "", -1))
	if !ok || time.Now().After(flow.expires) {
		fail(w, core.ErrDenied)
		return
	}
	tok, err := a.oauth.Exchange(r.Context(), r.URL.Query().Get("code"), oauth2.VerifierOption(flow.verifier))
	if err != nil {
		fail(w, core.ErrDenied)
		return
	}
	raw, _ := tok.Extra("id_token").(string)
	id, err := a.verifier.Verify(r.Context(), raw)
	if err != nil || id.Nonce != flow.nonce || id.Subject == "" {
		fail(w, core.ErrDenied)
		return
	}
	var claims struct {
		AuthTime int64 `json:"auth_time"`
	}
	if id.Claims(&claims) != nil || claims.AuthTime < time.Now().Add(-5*time.Minute).Unix() || claims.AuthTime > time.Now().Add(time.Minute).Unix() {
		fail(w, core.ErrDenied)
		return
	}
	for _, v := range a.config.Workspace(flow.scope).Accounts {
		if v.Subject == id.Subject && !v.Disabled && v.Role != "service" {
			if !a.issue(w, r, core.Principal{Scope: flow.scope, User: v.ID}, v) {
				return
			}
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
	}
	fail(w, core.ErrDenied)
}
func (a *identities) logout(w http.ResponseWriter, r *http.Request) {
	if v, ok := a.credential(r); ok && v.session != "" {
		err := a.store.Write(r.Context(), v.p, func(t *core.Tx) error { return t.EndSession(v.session) })
		if err != nil && !errors.Is(err, core.ErrDenied) {
			fail(w, err)
			return
		}
	}
	http.SetCookie(w, a.cookie("isa_session", "", -1))
	send(w, 200, map[string]bool{"ok": true})
}

// Dev login is never allowed through a reverse proxy or a non-loopback peer.
func (a *identities) boundary(w http.ResponseWriter, r *http.Request) bool {
	u, _ := url.Parse(a.config.Origin)
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !strings.EqualFold(r.Host, u.Host) || a.config.Demo && (!net.ParseIP(host).IsLoopback() || r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("Forwarded") != "") {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != a.config.Origin {
		return false
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		if r.Header.Get("Origin") != a.config.Origin && !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			return false
		}
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			return false
		}
	}
	return true
}
