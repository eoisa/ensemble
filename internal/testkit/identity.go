// Package testkit provides loopback fixtures for integration tests.
// The application and its command line must never import it.
package testkit

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/eoisa/ensemble/internal/config"
	"github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"
)

type authorization struct{ mode, challenge, nonce string }

type Identity struct {
	server    *httptest.Server
	origin    string
	settings  *config.OIDC
	codes     sync.Map
	Exchanges atomic.Int32
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func NewIdentity(t *testing.T, origin string) *Identity {
	t.Helper()
	return StartIdentity(t, origin, httptest.NewUnstartedServer(nil))
}

// StartIdentity lets a disposable in-cluster fixture supply its own listener
// and private TLS certificate before discovery. It never uses production keys.
func StartIdentity(t *testing.T, origin string, provider *httptest.Server) *Identity {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	provider.Config.Handler = mux
	provider.StartTLS()
	t.Cleanup(provider.Close)
	issuer := provider.URL

	const client = "test-client"
	secret := rand.Text()
	t.Setenv("ENSEMBLE_OIDC_FIXTURE", secret)

	id := &Identity{server: provider, origin: origin, settings: &config.OIDC{Issuer: issuer, ClientID: client, Secret: "ENSEMBLE_OIDC_FIXTURE"}}
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		send(w, 200, map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, r *http.Request) {
		send(w, 200, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "fixture", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		id.Exchanges.Add(1)
		user, password, ok := r.BasicAuth()
		v, issued := id.codes.LoadAndDelete(r.FormValue("code"))
		if !issued || !ok || user != client || password != secret || r.FormValue("redirect_uri") != origin+"/auth/callback" || r.FormValue("grant_type") != "authorization_code" {
			send(w, 400, map[string]string{"error": "invalid_request"})
			return
		}
		a := v.(authorization)
		proof := r.FormValue("code_verifier")
		if len(proof) < 43 || oauth2.S256ChallengeFromVerifier(proof) != a.challenge {
			t.Error("PKCE verification failed")
			w.WriteHeader(400)
			return
		}
		now := time.Now()
		claims := jwt.MapClaims{"sub": "named-subject", "iss": issuer, "aud": client, "azp": client, "exp": now.Add(time.Hour).Unix(), "iat": now.Unix(), "auth_time": now.Unix(), "nonce": a.nonce}
		switch a.mode {
		case "listedWrong":
			claims["sub"] = "second-subject"
		case "recentButPrior":
			claims["auth_time"] = now.Add(-3 * time.Minute).Unix()
		case "other":
			claims["sub"] = "unlisted"
		case "nonce":
			claims["nonce"] = rand.Text()
		case "old":
			claims["auth_time"] = now.Add(-time.Hour).Unix()
		case "wrongAudience":
			claims["aud"] = "other"
		case "additionalAudience":
			claims["aud"] = []string{client, "other"}
		case "wrongClient":
			claims["azp"] = "other"
		case "issuer":
			claims["iss"] = "https://example.invalid"
		case "expired":
			claims["exp"] = now.Add(-time.Hour).Unix()
		}
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		token.Header["kid"] = "fixture"
		assertion, err := token.SignedString(key)
		if err != nil {
			t.Error(err)
			w.WriteHeader(500)
			return
		}
		send(w, 200, map[string]any{"access_token": rand.Text(), "token_type": "Bearer", "expires_in": 300, "id_token": assertion})
	})

	return id
}

func (id *Identity) Settings() *config.OIDC {
	cfg := *id.settings
	return &cfg
}

func (id *Identity) Context(ctx context.Context) context.Context {
	return oidc.ClientContext(ctx, id.server.Client())
}

// Callback supplies the test person's answer to an authorization request.
// Token exchange, signature verification, nonce, PKCE and session binding
// still use the real endpoints. Codes are one-use even with a bad verifier.
func (id *Identity) Callback(t *testing.T, location, mode string) string {
	t.Helper()
	auth, err := url.Parse(location)
	if err != nil {
		t.Fatal(err)
	}
	q := auth.Query()
	if auth.Scheme+"://"+auth.Host != id.settings.Issuer || auth.Path != "/authorize" || q.Get("client_id") != id.settings.ClientID || q.Get("redirect_uri") != id.origin+"/auth/callback" || q.Get("max_age") != "0" || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || len(q.Get("code_challenge")) != 43 || len(q.Get("state")) < 40 || q.Get("nonce") == "" || q.Has("code_verifier") {
		t.Fatal("incomplete login request")
	}
	code := rand.Text()
	id.codes.Store(code, authorization{mode, q.Get("code_challenge"), q.Get("nonce")})
	return "/auth/callback?state=" + url.QueryEscape(q.Get("state")) + "&code=" + code + "&iss=" + url.QueryEscape(id.settings.Issuer)
}
