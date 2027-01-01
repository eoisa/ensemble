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
	"strconv"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/terminal"
	"golang.org/x/oauth2"
)

type identities struct {
	config     *config.Config
	httpClient *http.Client
	store      *core.Store

	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
}

func newAuth(ctx context.Context, c *config.Config, store *core.Store) (*identities, error) {
	a := &identities{config: c, store: store}
	if v := c.OIDC; v != nil {
		if os.Getenv(v.Secret) == "" {
			return nil, errors.New("OIDC secret unavailable")
		}
		a.httpClient = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		if provided, ok := ctx.Value(oauth2.HTTPClient).(*http.Client); ok {
			a.httpClient.Transport = provided.Transport
		}
		ctx = oidc.ClientContext(ctx, a.httpClient)
		provider, err := oidc.NewProvider(ctx, v.Issuer)
		if err != nil {
			return nil, err
		}
		var metadata struct {
			Keys string `json:"jwks_uri"`
		}
		if err := provider.Claims(&metadata); err != nil {
			return nil, err
		}
		for _, raw := range []string{provider.Endpoint().AuthURL, provider.Endpoint().TokenURL, metadata.Keys} {
			u, err := url.Parse(raw)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
				return nil, errors.New("OIDC discovery returned an invalid endpoint")
			}
		}
		a.oauth = oauth2.Config{Endpoint: provider.Endpoint(), ClientID: v.ClientID, ClientSecret: os.Getenv(v.Secret), Scopes: []string{oidc.ScopeOpenID}, RedirectURL: c.Origin + "/auth/callback"}
		a.verifier = provider.Verifier(&oidc.Config{ClientID: v.ClientID})
	}
	return a, nil
}
func (a *identities) cookieName(name string) string {
	if a.config.Demo {
		return name
	}
	return "__Host-" + name
}
func (a *identities) cookie(name, token string, timeout int) *http.Cookie {
	c := &http.Cookie{Name: a.cookieName(name), Value: token, Path: "/", MaxAge: timeout, Secure: !a.config.Demo, HttpOnly: true, SameSite: http.SameSiteStrictMode}
	if name == "ensemble_state" {
		c.SameSite = http.SameSiteLaxMode
	}
	return c
}

// A cookie supplies only an untrusted routing hint and an opaque token.
// Authorization is performed against the session row inside the business
// transaction. A credential cannot choose another scope by editing the hint.
type viewer struct {
	p                                core.Principal
	role, binding, session, terminal string
	application, access, native      string
	control                          bool
	fresh                            bool // authenticated demo API requests only
}

func (v viewer) check(t *core.Tx, fresh bool) error {
	if v.p.Scope != t.Scope || v.p.User != t.Actor.ID || v.role != t.Actor.Role {
		return core.ErrDenied
	}
	if v.native != "" {
		return t.CheckApplication(v.native, v.binding, v.application, v.access, fresh)
	}
	if v.terminal != "" {
		if err := t.CheckTerminal(v.terminal, v.binding, v.control); err != nil {
			return err
		}
		if fresh {
			return core.ErrStepUp
		}
		return nil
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
		if strings.HasPrefix(token, terminal.ApplicationPrefix) {
			p, app, access, ok := terminal.ParseApplication(token)
			if !ok || len(r.Header.Values("Authorization")) != 1 || r.Header.Get("Cookie") != "" || !a.config.Workspace(p.Scope).Allows(app, access) {
				return viewer{}, false
			}
			v, ok := a.account(p)
			if !ok {
				return viewer{}, false
			}
			v.native, v.application, v.access = hash, app, access
			return v, true
		}
		if strings.HasPrefix(token, terminal.Prefix) {
			p, control, valid := terminal.ParseToken(token)
			if !valid || len(r.Header.Values("Authorization")) != 1 || r.Header.Get("Cookie") != "" {
				return viewer{}, false
			}
			v, ok := a.account(p)
			if !ok {
				return viewer{}, false
			}
			v.terminal, v.control = hash, control
			return v, true
		}
		for _, w := range a.config.Workspaces {
			for _, v := range w.Accounts {
				if v.KeyDigest != "" && !v.Disabled && subtle.ConstantTimeCompare([]byte(hash), []byte(v.KeyDigest)) == 1 {
					identity := viewer{p: core.Principal{Scope: w.Scope, User: v.ID}, role: v.Role, fresh: a.config.Demo && v.Role != "service"}
					if a.config.Desktop {
						if len(r.Header.Values("Authorization")) != 1 || r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" {
							return viewer{}, false
						}
						identity.application = w.Applications[0].ID
						identity.access = "workflows"
						if w.Applications[0].Full {
							identity.access = "full"
							identity.fresh = true
						}
					}
					return identity, true
				}
			}
		}
		return viewer{}, false
	}
	if a.config.Desktop {
		return viewer{}, false
	}
	c, err := r.Cookie(a.cookieName("ensemble_session"))
	if err != nil || len(c.Value) > 512 || r.Header.Get("Authorization") != "" {
		return viewer{}, false
	}
	fields := strings.Split(c.Value, "/")
	if len(fields) != 4 || len(fields[3]) < 40 {
		return viewer{}, false
	}
	p := core.Principal{Scope: core.Scope{Tenant: fields[0], Space: fields[1]}, User: fields[2]}
	v, ok := a.account(p)
	if !ok {
		return viewer{}, false
	}
	v.session = core.Digest([]byte(c.Value))
	return v, true
}

func (a *identities) issue(w http.ResponseWriter, r *http.Request, p core.Principal, account config.Account, signedAt time.Time, prior string) bool {
	key := strings.Join([]string{p.Tenant, p.Space, p.User, rand.Text() + rand.Text()}, "/")
	err := a.store.Write(r.Context(), p, func(t *core.Tx) error {
		if signedAt.IsZero() && a.config.Demo {
			signedAt = t.Now
		}
		return t.StartAuthenticatedSession(core.Digest([]byte(key)), a.binding(account), account.Role, signedAt, prior)
	})
	if err != nil {
		fail(w, err)
		return false
	}
	http.SetCookie(w, a.cookie("ensemble_session", key, 28800))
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
	var in struct {
		core.Principal
		Mission  string            `json:"mission,omitempty"`
		Terminal *terminal.Request `json:"terminal,omitempty"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Mission != "" && (!strings.HasPrefix(in.Mission, "mission_") || !core.ValidID(in.Mission)) {
		fail(w, core.ErrInvalid)
		return
	}
	p := in.Principal
	ws := a.config.Workspace(p.Scope)
	if ws == nil {
		fail(w, core.ErrDenied)
		return
	}
	if !a.config.Demo {
		suffix := in.Mission
		if in.Terminal != nil {
			if suffix != "" || !in.Terminal.Valid() || in.Terminal.Scope != p.Scope || p.User != "" && p.User != in.Terminal.User {
				fail(w, core.ErrInvalid)
				return
			}
			suffix = in.Terminal.Fragment()
		}
		a.authorize(w, r, p.Scope, suffix, "")
		return
	}
	for _, v := range ws.Accounts {
		if !v.Disabled && v.ID == p.User && v.Role != "service" {
			if !a.issue(w, r, p, v, time.Time{}, "") {
				return
			}
			send(w, 200, p)
			return
		}
	}
	fail(w, core.ErrDenied)
}
func (a *identities) callback(w http.ResponseWriter, r *http.Request) {
	query, parseErr := url.ParseQuery(r.URL.RawQuery)
	cookie, err := r.Cookie(a.cookieName("ensemble_state"))
	if a.verifier == nil || err != nil || parseErr != nil || len(cookie.Value) > 1024 || len(query["state"]) != 1 || len(query["code"]) != 1 ||
		query.Get("code") == "" || query.Has("error") ||
		query.Has("iss") && (len(query["iss"]) != 1 || query.Get("iss") != a.config.OIDC.Issuer) {
		fail(w, core.ErrDenied)
		return
	}
	fields := strings.Split(cookie.Value, "/")
	destination := "/"
	var prior, requestedUser string
	var started int64
	if len(fields) == 13 && fields[5] == "terminal" {
		req, ok := terminal.ParseFragment(strings.Join(fields[5:], "/"))
		if !ok || req.Tenant != fields[0] || req.Space != fields[1] {
			fail(w, core.ErrDenied)
			return
		}
		destination = "/#" + req.Fragment()
		requestedUser = req.User
		fields = fields[:5]
	}
	if len(fields) == 8 && fields[5] == "renew" && len(fields[6]) == 64 {
		stamp, err := strconv.ParseInt(fields[7], 10, 64)
		if err != nil || stamp < 1 {
			fail(w, core.ErrDenied)
			return
		}
		prior, started = fields[6], stamp
		destination = "/#confirmed"
		fields = fields[:5]
	}
	if len(fields) == 6 && strings.HasPrefix(fields[5], "mission_") && core.ValidID(fields[5]) {
		destination += "#mission/" + fields[5]
		fields = fields[:5]
	}
	if len(fields) != 5 || len(fields[2]) < 40 || fields[2] != query.Get("state") {
		fail(w, core.ErrDenied)
		return
	}
	scope := core.Scope{Tenant: fields[0], Space: fields[1]}
	ws := a.config.Workspace(scope)
	if ws == nil || a.store.ConsumeLogin(r.Context(), scope, core.Digest([]byte(cookie.Value))) != nil {
		fail(w, core.ErrDenied)
		return
	}
	http.SetCookie(w, a.cookie("ensemble_state", "", -1))
	ctx := oidc.ClientContext(r.Context(), a.httpClient)
	tok, err := a.oauth.Exchange(ctx, query.Get("code"), oauth2.VerifierOption(fields[3]))
	if err != nil {
		fail(w, core.ErrDenied)
		return
	}
	raw, _ := tok.Extra("id_token").(string)
	id, err := a.verifier.Verify(ctx, raw)
	if err != nil || id.Nonce != fields[4] || id.Subject == "" || len(id.Audience) != 1 || id.Audience[0] != a.oauth.ClientID || id.IssuedAt.IsZero() || id.IssuedAt.After(time.Now().Add(time.Minute)) {
		fail(w, core.ErrDenied)
		return
	}
	var claims struct {
		AuthTime        int64  `json:"auth_time"`
		AuthorizedParty string `json:"azp"`
	}
	if id.Claims(&claims) != nil || prior != "" && claims.AuthTime < started-60 || (claims.AuthorizedParty != "" && claims.AuthorizedParty != a.oauth.ClientID) || claims.AuthTime < time.Now().Add(-5*time.Minute).Unix() || claims.AuthTime > time.Now().Add(time.Minute).Unix() {
		fail(w, core.ErrDenied)
		return
	}
	for _, v := range ws.Accounts {
		if v.Subject == id.Subject && !v.Disabled && v.Role != "service" && (requestedUser == "" || requestedUser == v.ID) {
			if !a.issue(w, r, core.Principal{Scope: scope, User: v.ID}, v, time.Unix(claims.AuthTime, 0), prior) {
				return
			}
			http.Redirect(w, r, destination, http.StatusSeeOther)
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
	http.SetCookie(w, a.cookie("ensemble_session", "", -1))
	send(w, 200, map[string]bool{"ok": true})
}

// Dev login is never allowed through a reverse proxy or a non-loopback peer.
func (a *identities) boundary(w http.ResponseWriter, r *http.Request) bool {
	u, _ := url.Parse(a.config.Origin)
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !strings.EqualFold(r.Host, u.Host) || a.config.Demo && (!net.ParseIP(host).IsLoopback() || r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("Forwarded") != "") {
		return false
	}
	if a.config.Desktop && (r.Header.Get("Origin") != "" || r.Header.Get("Forwarded") != "" || r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("Sec-Fetch-Site") != "") {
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
