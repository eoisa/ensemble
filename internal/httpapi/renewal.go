package httpapi

import (
	"crypto/rand"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/eoisa/ensemble/internal/core"
	"golang.org/x/oauth2"
)

// A display-only tag lets a waiting tab detect rotation. These values
// cannot authenticate a request and are never accepted as session tokens.
func (v viewer) tag() string {
	return core.Digest([]byte("browser-rotation-v1\x00" + v.session))
}

func (a *identities) authorize(w http.ResponseWriter, r *http.Request, scope core.Scope, suffix, previous string) {
	if a.verifier == nil {
		fail(w, core.ErrDenied)
		return
	}
	state := rand.Text() + rand.Text()
	verifier, nonce := oauth2.GenerateVerifier(), rand.Text()
	envelope := strings.Join([]string{scope.Tenant, scope.Space, state, verifier, nonce}, "/")
	if suffix != "" {
		envelope += "/" + suffix
	}
	if err := a.store.BeginLogin(r.Context(), scope, core.Digest([]byte(envelope))); err != nil {
		fail(w, err)
		return
	}
	http.SetCookie(w, a.cookie("ensemble_state", envelope, 300))
	location := a.oauth.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oidc.Nonce(nonce), oauth2.SetAuthURLParam("max_age", "0"))
	result := map[string]string{"location": location}
	if previous != "" {
		result["previous"] = previous
	}
	send(w, 200, result)
}

func (a *identities) confirm(w http.ResponseWriter, r *http.Request) {
	v, ok := a.credential(r)
	if !ok || v.session == "" {
		fail(w, core.ErrSignIn)
		return
	}
	if !decode(w, r, &struct{}{}) {
		return
	}
	var started time.Time
	if err := a.store.View(r.Context(), v.p, func(t *core.Tx) error {
		started = t.Now
		return v.check(t, false)
	}); err != nil {
		fail(w, err)
		return
	}
	if !a.config.Demo {
		// SameSite=Strict withholds the original cookie on an external
		// callback. Bind its digest to a one-use, issuer-independent state.
		a.authorize(w, r, v.p.Scope, "renew/"+v.session+"/"+strconv.FormatInt(started.Unix(), 10), v.tag())
		return
	}
	for _, member := range a.config.Workspace(v.p.Scope).Accounts {
		if member.ID == v.p.User && !member.Disabled && member.Role != "service" {
			if a.issue(w, r, v.p, member, time.Time{}, v.session) {
				send(w, 200, map[string]string{"previous": v.tag()})
			}
			return
		}
	}
	fail(w, core.ErrDenied)
}

func (a *identities) session(w http.ResponseWriter, r *http.Request) {
	v, ok := a.credential(r)
	if !ok || v.session == "" {
		fail(w, core.ErrSignIn)
		return
	}
	fresh := true
	err := a.store.View(r.Context(), v.p, func(t *core.Tx) error {
		err := v.check(t, true)
		if errors.Is(err, core.ErrStepUp) {
			fresh = false
			return nil
		}
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	send(w, 200, map[string]any{"principal": v.p, "fresh": fresh, "tag": v.tag()})
}
