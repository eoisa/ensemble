package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
)

const origin = "http://127.0.0.1:7310"

type testAPI struct {
	first, second         http.Handler
	admin, user, reviewer *http.Cookie
	workspace             config.Workspace
	store                 *core.Store
	service               string
}

func request(h http.Handler, c *http.Cookie, method, path, body string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:9999"
	if c != nil {
		r.AddCookie(c)
	}
	r.Header.Set("Origin", origin)
	r.Header.Set("Idempotency-Key", core.ID("request"))
	r.Header.Set("Content-Type", "application/json")
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func expect(t *testing.T, w *httptest.ResponseRecorder, code int) core.Receipt {
	t.Helper()
	if w.Code != code {
		t.Fatalf("status %d expected %d, response %s", w.Code, code, w.Body.String()[:min(120, w.Body.Len())])
	}
	var receipt core.Receipt
	_ = json.Unmarshal(w.Body.Bytes(), &receipt)
	return receipt
}
func setup(t *testing.T) testAPI {
	t.Helper()
	url := os.Getenv("ENSEMBLE_DATABASE_URL")
	if testing.Short() || url == "" || os.Getenv("ENSEMBLE_ADMIN_URL") == "" {
		t.Skip("requires isolated database")
	}
	if err := core.Migrate(t.Context(), os.Getenv("ENSEMBLE_ADMIN_URL")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENSEMBLE_TEST_NAMESPACE", core.ID("api")+"-")
	f := filepath.Join(t.TempDir(), "config.json")
	if err := config.InitDemo(f, origin); err != nil {
		t.Fatal(err)
	}
	c, err := config.Read(f)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(config.TokenPath(f))
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]string
	if err = json.Unmarshal(data, &keys); err != nil {
		t.Fatal(err)
	}
	var api testAPI
	api.workspace = c.Workspaces[0]
	api.service = keys["northstar/automation"]
	for i := 0; i < 2; i++ {
		store, err := core.Open(t.Context(), url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(store.Pool.Close)
		h, err := (&Server{Config: c, Store: store}).Handler(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			api.first = h
			api.store = store
			for _, w := range c.Workspaces {
				var members []core.Member
				for _, a := range w.Accounts {
					members = append(members, a.Member)
				}
				if err := store.Provision(t.Context(), w.Scope, w.Policy, members); err != nil {
					t.Fatal(err)
				}
			}
		} else {
			api.second = h
		}
	}
	api.admin = api.login(t, "alex", 200)
	api.user = api.login(t, "sam", 200)
	api.reviewer = api.login(t, "jo", 200)
	return api
}
func (a testAPI) login(t *testing.T, id string, status int) *http.Cookie {
	t.Helper()
	body, _ := json.Marshal(core.Principal{Scope: a.workspace.Scope, User: id})
	w := request(a.first, nil, "POST", "/auth/login", string(body))
	expect(t, w, status)
	if status != 200 {
		return nil
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("missing session protections")
	}
	return cookies[0]
}

func TestSessionAcrossInstances(t *testing.T) {
	a := setup(t)
	const path = "/v1/overview"
	expect(t, request(a.second, a.user, "GET", path, ""), 200)
	for _, tamper := range [][2]string{{"/sam/", "/alex/"}, {"northstar/", "juniper/"}, {"/product/", "/other/"}} {
		edited := *a.user
		edited.Value = strings.Replace(edited.Value, tamper[0], tamper[1], 1)
		expect(t, request(a.second, &edited, "GET", path, ""), 401)
	}
	expect(t, request(a.second, a.user, "POST", "/auth/logout", "{}"), 200)
	expect(t, request(a.first, a.user, "GET", path, ""), 401)
	expect(t, request(a.first, a.admin, "GET", path, ""), 200)
	a.login(t, "automation", 403)
	p := core.Principal{Scope: a.workspace.Scope, User: "alex"}
	err := a.store.View(t.Context(), p, func(tx *core.Tx) error {
		digest := core.Digest([]byte(a.admin.Value))
		binding := (&identities{config: &config.Config{Demo: true}}).binding(a.workspace.Accounts[0])
		if err := tx.CheckSession(digest, binding, true); err != nil {
			return err
		}
		tx.Now = tx.Now.Add(11 * time.Minute)
		if tx.CheckSession(digest, binding, true) != core.ErrStepUp || tx.CheckSession(digest, binding, false) != nil {
			t.Fatal("step-up window")
		}
		tx.Now = tx.Now.Add(8 * time.Hour)
		if tx.CheckSession(digest, binding, false) != core.ErrSignIn {
			t.Fatal("session expiration")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
func TestHTTPBoundaryAndReplays(t *testing.T) {
	a := setup(t)
	const path = "/v1/workspaces/product/missions"
	const goal = `{"goal":"Make onboarding better"}`
	expect(t, request(a.first, nil, "POST", path, goal), 401)
	for _, h := range [][2]string{{"Origin", ""}, {"Origin", "https://unrelated.example.test"}, {"X-Forwarded-For", "127.0.0.1"}, {"Sec-Fetch-Site", "cross-site"}} {
		expect(t, request(a.first, a.admin, "POST", path, goal, h[0], h[1]), 403)
	}
	expect(t, request(a.first, a.admin, "POST", "/v1/workspaces/other/missions", goal), 404)
	for _, b := range []string{`null`, `{"goal":"foo","GOAL":"bar"}`, `{"goal":"ok","tenant":"other"}`, goal + "{}", `{"goal":""}`} {
		expect(t, request(a.first, a.admin, "POST", path, b), 400)
	}
	r := expect(t, request(a.first, a.admin, "POST", path, goal, "Idempotency-Key", "one"), 200)
	if r.ID == "" {
		t.Fatal("empty receipt")
	}
	again := expect(t, request(a.second, a.admin, "POST", path, goal, "Idempotency-Key", "one"), 200)
	if again != r {
		t.Fatal("retry created a second mission")
	}
	expect(t, request(a.first, a.admin, "POST", path, `{"goal":"different"}`, "Idempotency-Key", "one"), 409)
	expect(t, request(a.first, a.admin, "POST", "/v1/voice", `{}`), 403)
	expect(t, request(a.first, nil, "POST", "/v1/workspaces/product/reopen", `{"action":"reopen","reason":"reviewed"}`, "Authorization", "Bearer "+a.service), 403)
}
func TestSuspensionDiscardsLeasesAndSessions(t *testing.T) {
	a := setup(t)
	const change = "/v1/members/sam/access"
	const suspend = `{"action":"suspend","reason":"credential replacement","revision":0}`
	r := expect(t, request(a.first, a.user, "POST", "/v1/workspaces/product/missions", `{"goal":"Inspect onboarding"}`), 200)
	j, err := a.store.Claim(t.Context(), a.workspace.Scope, func(core.Scope, core.Mission, core.Task) (core.Quote, error) {
		return core.Quote{Provider: "local/test"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	expect(t, request(a.first, a.reviewer, "POST", change, suspend), 403)
	expect(t, request(a.first, a.admin, "POST", change, suspend), 200)
	expect(t, request(a.second, a.user, "GET", "/v1/overview", ""), 403)
	a.login(t, "sam", 403)
	if err = a.store.Renew(t.Context(), j); err != core.ErrStale {
		t.Fatal("running task was not fenced", err)
	}
	expect(t, request(a.second, a.admin, "POST", change, `{"action":"restore","reason":"verified","revision":0}`), 409)
	expect(t, request(a.second, a.admin, "POST", change, `{"action":"restore","reason":"verified","revision":1}`), 200)
	expect(t, request(a.second, a.user, "GET", "/v1/overview", ""), 401)
	restored := a.login(t, "sam", 200)
	status := request(a.second, restored, "GET", "/v1/missions/"+r.ID, "")
	expect(t, status, 200)
	var d core.Detail
	if err = json.Unmarshal(status.Body.Bytes(), &d); err != nil || d.Mission.State != "paused" || d.Mission.Held != 0 {
		t.Fatal(err, d.Mission.State)
	}
}
func TestEmergencyFreeze(t *testing.T) {
	a := setup(t)
	const root = "/v1/workspaces/product/"
	const freeze = `{"action":"freeze","reason":"incident triage"}`
	const reopen = `{"action":"reopen","reason":"cleared","revision":1}`
	expect(t, request(a.first, a.user, "POST", root+"freeze", freeze), 403)
	expect(t, request(a.first, a.reviewer, "POST", root+"freeze", freeze), 200)
	expect(t, request(a.second, a.admin, "POST", root+"missions", `{"goal":"new work"}`), 403)
	expect(t, request(a.second, a.reviewer, "POST", root+"reopen", reopen), 403)
	expect(t, request(a.second, a.admin, "POST", root+"freeze", reopen), 400)
	expect(t, request(a.second, a.admin, "POST", root+"reopen", reopen), 200)
	expect(t, request(a.first, a.user, "POST", root+"missions", `{"goal":"after clearance"}`), 200)
}

func TestDeviceAvailableOnlyToAuthorizedDemoAdmin(t *testing.T) {
	a := setup(t)
	path := "/v1/workspaces/product/missions"
	input := `{"localModel":"ensemble-qwen3-4b","goal":"Analyze activation"}`
	expect(t, request(a.first, a.admin, "POST", path, input), 403)
	cfg := &config.Config{Demo: true, Origin: origin, Workspaces: []config.Workspace{a.workspace}}
	h, err := (&Server{Config: cfg, Store: a.store, DeviceBinding: "checked-module"}).Handler(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, actor := range []*http.Cookie{a.user, a.reviewer} {
		expect(t, request(h, actor, "POST", path, input), 403)
		expect(t, request(h, actor, "POST", path, input, "X-Ensemble-Device", "checked-module"), 403)
		if strings.Contains(request(h, actor, "GET", "/v1/overview", "").Body.String(), "checked-module") {
			t.Fatal("device approval offered to unauthorized account")
		}
	}
	expect(t, request(h, a.admin, "POST", path, strings.Replace(input, "{", `{"binding":"untrusted",`, 1)), 400)
	expect(t, request(h, a.admin, "POST", "/v1/workspaces/other/missions", input), 404)
	if !strings.Contains(request(h, a.admin, "GET", "/v1/overview", "").Body.String(), "checked-module") {
		t.Fatal("no local profile binding")
	}
	expect(t, request(h, a.admin, "POST", path, input, "X-Ensemble-Device", "stale", "Idempotency-Key", "device_trial"), 409)
	r := expect(t, request(h, a.admin, "POST", path, input, "X-Ensemble-Device", "checked-module", "Idempotency-Key", "device_trial"), 200)
	expect(t, request(h, a.admin, "POST", path, input, "X-Ensemble-Device", "stale", "Idempotency-Key", "device_trial"), 409)
	same := expect(t, request(h, a.admin, "POST", path, input, "X-Ensemble-Device", "checked-module", "Idempotency-Key", "device_trial"), 200)
	if same != r {
		t.Fatal("duplicate device mission")
	}
	d := request(h, a.admin, "GET", "/v1/missions/"+r.ID, "")
	expect(t, d, 200)
	var detail core.Detail
	if err := json.Unmarshal(d.Body.Bytes(), &detail); err != nil || detail.Mission.Binding != "checked-module" || detail.Mission.Deliverable != "report" {
		t.Fatal("unexpected permission binding", err)
	}
	expect(t, request(a.first, a.admin, "POST", "/auth/logout", "{}"), 200)
	expect(t, request(h, a.admin, "POST", path, input), 401)
}

func TestForecastVisibility(t *testing.T) {
	a := setup(t)
	id := expect(t, request(a.first, a.admin, "POST", "/v1/workspaces/product/missions", `{"goal":"Inspect onboarding"}`), 200).ID
	path := "/v1/missions/" + id
	expect(t, request(a.second, a.admin, "POST", path+"/commands", `{"action":"scale","revision":1,"generation":1,"proposed":100,"text":"Compare improvements"}`), 200)
	for _, c := range []*http.Cookie{a.admin, a.reviewer, a.user} {
		code := 200
		if c == a.user {
			code = 403
		}
		w := request(a.first, c, "GET", path+"/forecast", "")
		expect(t, w, code)
		if code == 200 && (!strings.Contains(w.Body.String(), `"fits":1`) || !strings.Contains(w.Body.String(), `"slots":16`)) {
			t.Fatal(w.Body.String())
		}
		w = request(a.second, c, "GET", path, "")
		expect(t, w, 200)
		if strings.Contains(w.Body.String(), `"forecast":`) != (code == 200) {
			t.Fatal("decision forecast visibility", code)
		}
	}
}

func TestForumLookup(t *testing.T) {
	a := setup(t)
	const path = "/v1/workspaces/product/forum"
	const q = `{"search":"restricted-marker"}`
	th := expect(t, request(a.first, a.user, "POST", "/v1/workspaces/product/threads", `{"title":"test","private":true}`), 200)
	expect(t, request(a.first, a.user, "POST", "/v1/threads/"+th.ID+"/posts", `{"text":"restricted-marker","intent":"finding"}`), 200)
	for _, tc := range []struct {
		cookie *http.Cookie
		input  string
		code   int
		see    bool
	}{
		{nil, q, 401, false}, {a.admin, q, 200, false}, {a.reviewer, q, 200, false}, {a.user, q, 200, true},
		{a.admin, `{"search":"restricted-marker","purpose":"case-11"}`, 200, true},
		{a.reviewer, `{"search":"restricted-marker","purpose":"case-11"}`, 200, false},
		{a.user, `{"search":"test","search":"other"}`, 400, false}, {a.user, `{"before":"alone"}`, 400, false},
	} {
		w := request(a.second, tc.cookie, "POST", path, tc.input)
		expect(t, w, tc.code)
		if strings.Contains(w.Body.String(), "restricted-marker") != tc.see {
			t.Fatal(tc.code, tc.see)
		}
	}
	expect(t, request(a.first, a.user, "POST", path, q, "Origin", "https://other.invalid"), 403)
	expect(t, request(a.first, a.user, "POST", "/v1/workspaces/other/forum", q), 404)
}

func TestDemoSessionConfirmation(t *testing.T) {
	a := setup(t)
	expect(t, request(a.first, nil, "POST", "/auth/confirm", "{}"), 401)
	expect(t, request(a.first, nil, "POST", "/auth/confirm", "{}", "Authorization", "Bearer "+a.service), 401)
	expect(t, request(a.first, a.admin, "POST", "/auth/confirm", `{"user":"sam"}`), 400)
	expect(t, request(a.first, a.admin, "POST", "/auth/confirm", "{}", "Origin", "https://other.invalid"), 403)
	before := request(a.first, a.admin, "GET", "/auth/session", "")
	expect(t, before, 200)
	var v struct {
		Tag       string         `json:"tag"`
		Fresh     bool           `json:"fresh"`
		Principal core.Principal `json:"principal"`
	}
	if json.Unmarshal(before.Body.Bytes(), &v) != nil || v.Tag == "" || !v.Fresh || v.Principal.User != "alex" {
		t.Fatal("bad session projection")
	}
	r := request(a.second, a.admin, "POST", "/auth/confirm", "{}")
	expect(t, r, 200)
	if !strings.Contains(r.Body.String(), v.Tag) || strings.Contains(r.Body.String(), a.admin.Value) || strings.Contains(r.Body.String(), core.Digest([]byte(a.admin.Value))) {
		t.Fatal("invalid confirmation response")
	}
	replaced := r.Result().Cookies()
	if len(replaced) != 1 || replaced[0].Value == a.admin.Value || !replaced[0].HttpOnly || replaced[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("unprotected rotation")
	}
	expect(t, request(a.first, a.admin, "GET", "/auth/session", ""), 401)
	next := request(a.first, replaced[0], "GET", "/auth/session", "")
	expect(t, next, 200)
	if strings.Contains(next.Body.String(), v.Tag) {
		t.Fatal("tag did not change")
	}
}
