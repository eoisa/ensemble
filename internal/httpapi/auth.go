package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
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

type session struct {
	actor   core.Principal
	expires time.Time
	fresh   time.Time
}
type login struct {
	scope           core.Scope
	verifier, nonce string
	expires         time.Time
}
type identities struct {
	config   *config.Config
	mu       sync.Mutex
	sessions map[string]session
	pending  map[string]login
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
}

func newAuth(ctx context.Context, c *config.Config) (*identities, error) {
	a := &identities{config: c, sessions: map[string]session{}, pending: map[string]login{}}
	if v := c.OIDC; v != nil {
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
func (a *identities) authenticate(r *http.Request) (core.Principal, bool, bool) {
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		if len(token) < 24 || len(token) > 500 {
			return core.Principal{}, false, false
		}
		hash := core.Digest([]byte(token))
		for _, w := range a.config.Workspaces {
			for _, v := range w.Accounts {
				if v.KeyDigest != "" && !v.Disabled && subtle.ConstantTimeCompare([]byte(hash), []byte(v.KeyDigest)) == 1 {
					return core.Principal{Scope: w.Scope, User: v.ID}, true, a.config.Demo
				}
			}
		}
		return core.Principal{}, false, false
	}
	c, err := r.Cookie("isa_session")
	if err != nil {
		return core.Principal{}, false, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.sessions[core.Digest([]byte(c.Value))]
	return s.actor, ok && time.Now().Before(s.expires), time.Now().Before(s.fresh)
}
func (a *identities) issue(w http.ResponseWriter, p core.Principal) {
	key := rand.Text() + rand.Text()
	a.mu.Lock()
	now := time.Now()
	for k, s := range a.sessions {
		if now.After(s.expires) {
			delete(a.sessions, k)
		}
	}
	a.sessions[core.Digest([]byte(key))] = session{p, now.Add(8 * time.Hour), now.Add(10 * time.Minute)}
	a.mu.Unlock()
	http.SetCookie(w, a.cookie("isa_session", key, 28800))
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
			a.issue(w, p)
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
			a.issue(w, core.Principal{Scope: flow.scope, User: v.ID})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
	}
	fail(w, core.ErrDenied)
}
func (a *identities) logout(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie("isa_session")
	if err == nil {
		a.mu.Lock()
		delete(a.sessions, core.Digest([]byte(c.Value)))
		a.mu.Unlock()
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
