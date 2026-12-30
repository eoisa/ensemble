package httpapi

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/terminal"
	"github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"
)

// Use HTTPS discovery, a real key set, a signed assertion and separate
// database pools. No external identity provider or user credentials needed.
func TestHostedSignInAcrossInstances(t *testing.T) { hostedTrial(t, false) }
func TestFollowUpConsent(t *testing.T)             { hostedTrial(t, true) }
func hostedTrial(t *testing.T, corrections bool) {
	t.Helper()
	database := os.Getenv("ISA_DATABASE_URL")
	if testing.Short() || database == "" || os.Getenv("ISA_ADMIN_URL") == "" {
		t.Skip("requires isolated database")
	}
	ctx := t.Context()
	if err := core.Migrate(ctx, os.Getenv("ISA_ADMIN_URL")); err != nil {
		t.Fatal(err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	provider := httptest.NewTLSServer(mux)
	defer provider.Close()
	issuer := provider.URL
	const origin = "https://harness.example.org"
	const client = "test-client"
	secret := rand.Text()
	t.Setenv("ISA_OIDC_FIXTURE", secret)
	var exchanges atomic.Int32
	type authorization struct{ mode, challenge, nonce string }
	var codes sync.Map
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		send(w, 200, map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, r *http.Request) {
		send(w, 200, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "fixture", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		exchanges.Add(1)
		user, password, ok := r.BasicAuth()
		v, issued := codes.Load(r.FormValue("code"))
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
	cfg := &config.Config{Origin: origin, OIDC: &config.OIDC{Issuer: issuer, ClientID: client, Secret: "ISA_OIDC_FIXTURE"},
		Workspaces: []config.Workspace{{Scope: core.Scope{Tenant: core.ID("customer"), Space: "product"},
			Policy:   core.Workspace{ID: "product", Name: "Studio", Budget: 5000, MaxWorkers: 16},
			Accounts: []config.Account{{Member: core.Member{ID: "operator", Name: "Operator", Role: "admin"}, Subject: "named-subject"}}}}}
	cfg.Workspaces[0].Accounts = append(cfg.Workspaces[0].Accounts, config.Account{Member: core.Member{ID: "second", Name: "Another administrator", Role: "admin"}, Subject: "second-subject"})
	if corrections {
		w := &cfg.Workspaces[0]
		w.Accounts[1].Role = "member"
		id := core.ID("account")
		route := config.Route{AccountID: id, KeyDigest: core.Digest([]byte(id)), Model: "local-test", Provider: "openai", Secret: "TEST_ACCOUNT", InputRate: 1, OutputRate: 1, MaxInput: 6000, MaxOutput: 500, Requests: 100, Tokens: 100000, Concurrency: 4}
		w.Routes = map[string]config.Route{"lead": route, "reviewer": route, "builder": route}
		w.Sandbox = &config.Sandbox{Snapshot: "studio-demo"}
		w.GitHub = &config.GitHub{Key: "TEST_BROKER", RepairLimit: 1, Snapshot: "studio-demo", Repository: "fiction/product", Issue: 7, Base: "main", Files: []string{"welcome.json"}, TrustedCI: true, Checks: map[string]int64{"test": 53}, RepairHints: map[string]string{"test": "internal guidance"}}
	}
	if err = cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	workspace := cfg.Workspaces[0]
	var api [2]http.Handler
	for i := range api {
		pool, err := core.Open(ctx, database)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Pool.Close)
		if err = pool.Configure(ctx, cfg.Installation()[0], false); err != nil {
			t.Fatal(err)
		}
		bound, err := pool.Bind(ctx, cfg.Installation())
		if err != nil {
			t.Fatal(err)
		}
		api[i], err = (&Server{Config: cfg, Store: bound}).Handler(oidc.ClientContext(ctx, provider.Client()))
		if err != nil {
			t.Fatal(err)
		}
	}
	perform := func(server int, method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		if c != nil {
			req.AddCookie(c)
		}
		if method == "POST" {
			req.Header.Set("Origin", origin)
			if corrections {
				req.Header.Set("Idempotency-Key", core.ID("request"))
			}
			req.Header.Set("Content-Type", "application/json")
		}
		response := httptest.NewRecorder()
		api[server].ServeHTTP(response, req)
		return response
	}
	cookie := func(response *httptest.ResponseRecorder, name string, mode http.SameSite) *http.Cookie {
		t.Helper()
		for _, cookie := range response.Result().Cookies() {
			if cookie.Name == "__Host-"+name && cookie.HttpOnly && cookie.Secure && cookie.Path == "/" && cookie.Domain == "" && cookie.SameSite == mode && cookie.MaxAge > 0 {
				return cookie
			}
		}
		t.Fatal("missing protected cookie", name, response.Code)
		return nil
	}
	for _, bad := range []string{"https://unrelated.example", "../other", "mission_a/b", "mission_x#other", "mission_foo?x=3"} {
		payload, _ := json.Marshal(map[string]string{"tenant": workspace.Tenant, "space": workspace.Space, "mission": bad})
		expect(t, perform(0, "POST", "/auth/login", string(payload), nil), 400)
	}
	target := core.ID("mission")
	challenge := func(mode string, sessions ...*http.Cookie) (string, *http.Cookie) {
		t.Helper()
		payload, _ := json.Marshal(map[string]string{"tenant": workspace.Tenant, "space": workspace.Space, "mission": target})
		var r *httptest.ResponseRecorder
		if len(sessions) == 0 {
			r = perform(0, "POST", "/auth/login", string(payload), nil)
		} else {
			r = perform(0, "POST", "/auth/confirm", "{}", sessions[0])
			if strings.Contains(r.Body.String(), sessions[0].Value) || strings.Contains(r.Body.String(), core.Digest([]byte(sessions[0].Value))) {
				t.Fatal("credential material escaped")
			}
		}
		expect(t, r, 200)
		var location struct {
			Location string `json:"location"`
		}
		if json.Unmarshal(r.Body.Bytes(), &location) != nil {
			t.Fatal("no redirect")
		}
		if strings.Contains(location.Location, target) {
			t.Fatal("mission ID leaked to the identity provider")
		}
		auth, err := url.Parse(location.Location)
		if err != nil {
			t.Fatal(err)
		}
		q := auth.Query()
		if auth.Scheme+"://"+auth.Host != issuer || q.Get("redirect_uri") != origin+"/auth/callback" || q.Get("max_age") != "0" || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || len(q.Get("state")) < 40 || q.Get("nonce") == "" || q.Has("code_verifier") {
			t.Fatal("incomplete login request")
		}
		code := rand.Text()
		codes.Store(code, authorization{mode, q.Get("code_challenge"), q.Get("nonce")})
		callback := "/auth/callback?state=" + q.Get("state") + "&code=" + code + "&iss=" + url.QueryEscape(issuer)
		return callback, cookie(r, "isa_state", http.SameSiteLaxMode)
	}
	if corrections {
		login := func(mode string) *http.Cookie {
			path, state := challenge(mode)
			first := perform(1, "GET", path, "", state)
			expect(t, first, 303)
			return cookie(first, "isa_session", http.SameSiteStrictMode)
		}
		checkConsent(t, workspace, login("valid"), login("listedWrong"), func(c *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
			return perform(0, method, path, body, c)
		})
		return
	}
	for _, mode := range []string{"nonce", "old", "wrongAudience", "additionalAudience", "wrongClient", "issuer", "expired", "other"} {
		path, state := challenge(mode)
		expect(t, perform(1, "GET", path, "", state), 403)
	}
	path, state := challenge("valid")
	before := exchanges.Load()
	expect(t, perform(1, "GET", path, "", nil), 403)
	expect(t, perform(1, "GET", path+"&state=other", "", state), 403)
	expect(t, perform(1, "GET", path+"&code=other", "", state), 403)
	expect(t, perform(1, "GET", strings.Split(path, "&iss=")[0]+"&iss=wrong", "", state), 403)
	changed := *state
	changed.Value += "extra"
	expect(t, perform(1, "GET", path, "", &changed), 403)
	if exchanges.Load() != before {
		t.Fatal("invalid challenge reached identity provider")
	}
	// Race two replicas on the same callback. The fixture accepts repeated
	// redemptions to ensure local one-use handling is actually tested.
	results := make(chan *httptest.ResponseRecorder, 2)
	for i := range 2 {
		go func() { results <- perform(i, "GET", path, "", state) }()
	}
	first, second := <-results, <-results
	if second.Code == 303 {
		first, second = second, first
	}
	expect(t, first, 303)
	if first.Header().Get("Location") != "/#mission/"+target {
		t.Fatal("lost validated return path", first.Header().Get("Location"))
	}
	expect(t, second, 403)
	if exchanges.Load() != before+1 {
		t.Fatal("callback exchanged more than once")
	}
	session := cookie(first, "isa_session", http.SameSiteStrictMode)
	expect(t, perform(0, "GET", "/v1/overview", "", session), 200)
	for _, tc := range []struct {
		mode string
		code int
	}{{"recentButPrior", 403}, {"other", 403}, {"listedWrong", 401}, {"nonce", 403}} {
		path, state := challenge(tc.mode, session)
		expect(t, perform(1, "GET", path, "", state), tc.code)
		expect(t, perform(0, "GET", "/auth/session", "", session), 200)
	}
	// Two independently issued challenges name the same prior session.
	// Exactly one can replace it, even with separate authorization codes.
	firstPath, firstState := challenge("valid", session)
	secondPath, secondState := challenge("valid", session)
	go func() { results <- perform(0, "GET", firstPath, "", firstState) }()
	go func() { results <- perform(1, "GET", secondPath, "", secondState) }()
	won, lost := <-results, <-results
	if lost.Code == 303 {
		won, lost = lost, won
	}
	expect(t, won, 303)
	expect(t, lost, 401)
	if won.Header().Get("Location") != "/#confirmed" {
		t.Fatal("unexpected confirmation destination")
	}
	renewed := cookie(won, "isa_session", http.SameSiteStrictMode)
	if renewed.Value == session.Value {
		t.Fatal("no session rotation")
	}
	expect(t, perform(1, "GET", "/v1/overview", "", session), 401)
	expect(t, perform(1, "GET", "/auth/session", "", renewed), 200)
	pending, proof := challenge("valid", renewed)
	expect(t, perform(1, "POST", "/auth/logout", "{}", renewed), 200)
	expect(t, perform(0, "GET", pending, "", proof), 401)
	expect(t, perform(0, "GET", "/v1/overview", "", renewed), 401)

	// A terminal request returns only through the browser's one-use state. Its
	// challenge and target never go to the issuer or an unrelated identity.
	for _, user := range []string{"second", "operator"} {
		in := link(testAPI{workspace: workspace}, true)
		in.User = user
		payload := map[string]any{"tenant": workspace.Tenant, "space": workspace.Space, "terminal": in.Request}
		response := perform(0, "POST", "/auth/login", termJSON(payload), nil)
		expect(t, response, 200)
		proof := cookie(response, "isa_state", http.SameSiteLaxMode)
		var loc struct {
			Location string `json:"location"`
		}
		if json.Unmarshal(response.Body.Bytes(), &loc) != nil || strings.Contains(loc.Location, in.Challenge) || strings.Contains(loc.Location, in.State) || strings.Contains(loc.Location, workspace.Tenant) {
			t.Fatal("terminal sent to issuer")
		}
		parsed, err := url.Parse(loc.Location)
		if err != nil {
			t.Fatal(err)
		}
		q := parsed.Query()
		code := rand.Text()
		codes.Store(code, authorization{"valid", q.Get("code_challenge"), q.Get("nonce")})
		callback := "/auth/callback?state=" + q.Get("state") + "&code=" + code + "&iss=" + url.QueryEscape(issuer)
		forged := *proof
		forged.Value = strings.Replace(forged.Value, in.Challenge, oauth2.GenerateVerifier(), 1)
		expect(t, perform(1, "GET", callback, "", &forged), 403)
		response = perform(1, "GET", callback, "", proof)
		if user != "operator" {
			expect(t, response, 403)
			continue
		}
		expect(t, response, 303)
		if response.Header().Get("Location") != "/#"+in.Fragment() {
			t.Fatal("lost native request")
		}
		owner := cookie(response, "isa_session", http.SameSiteStrictMode)
		approve := perform(0, "POST", "/auth/terminal/approve", termJSON(terminal.Approval{Request: in.Request, Match: in.Match(origin)}), owner)
		expect(t, approve, 200)
		var ticket terminal.Ticket
		if json.Unmarshal(approve.Body.Bytes(), &ticket) != nil {
			t.Fatal("missing ticket")
		}
		native := func(server int, verb, path, body, token string) *httptest.ResponseRecorder {
			req := httptest.NewRequest(verb, origin+path, strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			api[server].ServeHTTP(w, req)
			return w
		}
		r := native(1, "POST", "/auth/terminal/exchange", termJSON(in), ticket.Code)
		access := parseSession(t, r, in.Request).Access
		expect(t, native(0, "GET", "/v1/overview", "", access), 200)
		expect(t, native(0, "POST", "/v1/decisions/id/responses", "{}", access), 403)
		expect(t, perform(1, "POST", "/auth/logout", "{}", owner), 200)
		expect(t, native(0, "GET", "/v1/overview", "", access), 401)
	}
}

func checkConsent(t *testing.T, w config.Workspace, admin, member *http.Cookie, call func(*http.Cookie, string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	for _, user := range []*http.Cookie{admin, member} {
		v := call(user, "GET", "/v1/overview", "")
		expect(t, v, 200)
		if strings.Contains(v.Body.String(), "internal guidance") || strings.Contains(v.Body.String(), `"repairLimit":1`) != (user == admin) {
			t.Fatal("destination disclosure")
		}
	}
	const path = "/v1/workspaces/product/missions"
	const proposal = `{"mode":"connected","goal":"Improve onboarding","budget":4000,"publish":true,"repairLimit":1}`
	expect(t, call(member, "POST", path, proposal), 403)
	for _, alt := range []string{"2", "-1", "3"} {
		expect(t, call(admin, "POST", path, strings.Replace(proposal, `"repairLimit":1`, `"repairLimit":`+alt, 1)), 403)
	}
	expect(t, call(admin, "POST", path, strings.Replace(proposal, "true", "false", 1)), 403)
	expect(t, call(admin, "POST", path, strings.Replace(proposal, `"repairLimit":1`, `"repairLimit":1,"repairHints":{}`, 1)), 400)
	for i, body := range []string{strings.Replace(proposal, `,"repairLimit":1`, "", 1), proposal} {
		r := expect(t, call(admin, "POST", path, body), 200)
		q := call(admin, "GET", "/v1/missions/"+r.ID, "")
		expect(t, q, 200)
		var d core.Detail
		if json.Unmarshal(q.Body.Bytes(), &d) != nil || d.Mission.RepairLimit != i || d.Mission.Binding != w.Binding() || d.Mission.Repairing || !d.Mission.Publish {
			t.Fatal("follow-up consent changed at admission")
		}
	}
}
