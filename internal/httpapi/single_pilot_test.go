package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/testkit"
)

// Bind two independent API pools to a hosted installation. Both owners
// sign in against a local test issuer. Neither server runs a worker.
func TestSinglePilotOnTwoServers(t *testing.T) {
	ctx := t.Context()
	db := os.Getenv("ENSEMBLE_DATABASE_URL")
	if testing.Short() || db == "" || os.Getenv("ENSEMBLE_ADMIN_URL") == "" {
		t.Skip("requires isolated database")
	}
	if err := core.Migrate(ctx, os.Getenv("ENSEMBLE_ADMIN_URL")); err != nil {
		t.Fatal(err)
	}
	const base = "https://ensemble.example.org"
	idp := testkit.NewIdentity(t, base)
	w := config.Workspace{Scope: core.Scope{Tenant: core.ID("customer"), Space: "product"},
		Policy: core.Workspace{ID: "product", Name: "Studio", Budget: 5 * core.Micro, MaxWorkers: 16},
		Accounts: []config.Account{
			{Member: core.Member{ID: "alex", Name: "Alex", Role: "admin"}, Subject: "named-subject"},
			{Member: core.Member{ID: "mira", Name: "Mira", Role: "admin"}, Subject: "second-subject"},
			{Member: core.Member{ID: "sam", Name: "Sam", Role: "member"}, Subject: "unlisted"},
		}}
	cfg := &config.Config{Origin: base, OIDC: idp.Settings(), Workspaces: []config.Workspace{w}}
	open := func() *core.Store {
		t.Helper()
		store, err := core.Open(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(store.Pool.Close)
		return store
	}
	pool := open()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := pool.Configure(ctx, cfg.Installation()[0], false); err != nil {
		t.Fatal(err)
	}
	initial, err := pool.Bind(ctx, cfg.Installation())
	if err != nil {
		t.Fatal(err)
	}
	p := core.Principal{Scope: w.Scope, User: "alex"}
	source := project.Snapshot{Name: "Example", Files: map[string]string{"welcome.js": "function start(x) {\n  return x > 0;\n}\n"}}
	var snapshot string
	if err := initial.Write(ctx, p, func(tx *core.Tx) error {
		r, err := tx.Import(source)
		snapshot = r.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	id := core.ID("account")
	route := config.Route{AccountID: id, KeyDigest: core.Digest([]byte(id)), Model: "local-test", Provider: "openai", Secret: "TEST_ACCOUNT", InputRate: 1, OutputRate: 1, MaxInput: 6000, MaxOutput: 500, Requests: 100, Tokens: 100000, Concurrency: 4}
	w.Routes = map[string]config.Route{"lead": route, "builder": route, "reviewer": route}
	w.Policy.SinglePilot = true
	w.Sandbox = &config.Sandbox{Snapshot: snapshot, Module: "/operator/check.wasm", Digest: strings.Repeat("a", 64), TestProgress: true,
		Function: &config.FunctionPin{File: "/operator/suite.json", SHA256: strings.Repeat("b", 64), Review: project.ReviewHash(source, project.CheckInfo{}, nil)}}
	w.GitHub = &config.GitHub{Key: "TEST_BROKER", Snapshot: snapshot, TrustedCI: true, Files: []string{"welcome.js"}, Repository: "workspace/demo", Base: "main", Issue: 12}
	cfg.Workspaces[0] = w
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := pool.Configure(ctx, cfg.Installation()[0], true); err != nil {
		t.Fatal(err)
	}
	bound, err := pool.Bind(ctx, cfg.Installation())
	if err != nil {
		t.Fatal(err)
	}
	second, err := open().Bind(ctx, cfg.Installation())
	if err != nil {
		t.Fatal(err)
	}
	server := func(store *core.Store) http.Handler {
		t.Helper()
		h, err := (&Server{Config: cfg, Store: store}).Handler(idp.Context(ctx))
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	servers := []http.Handler{server(bound), server(second)}
	send := func(h http.Handler, c *http.Cookie, method, path, body string, headers ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, base+path, strings.NewReader(body))
		if c != nil {
			r.AddCookie(c)
		}
		if method == "POST" {
			r.Header.Set("Origin", base)
			r.Header.Set("Idempotency-Key", core.ID("request"))
			r.Header.Set("Content-Type", "application/json")
		}
		for i := 0; i < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, r)
		return rr
	}
	cookie := func(r *httptest.ResponseRecorder, name string) *http.Cookie {
		t.Helper()
		for _, c := range r.Result().Cookies() {
			if c.Name == "__Host-"+name && c.MaxAge > 0 {
				return c
			}
		}
		t.Fatal("missing hosted cookie", name, r.Code)
		return nil
	}
	login := func(mode string) *http.Cookie {
		t.Helper()
		start := send(servers[0], nil, "POST", "/auth/login", termJSON(w.Scope))
		expect(t, start, 200)
		var v struct {
			Location string `json:"location"`
		}
		if json.Unmarshal(start.Body.Bytes(), &v) != nil || v.Location == "" {
			t.Fatal("missing redirect")
		}
		complete := send(servers[1], cookie(start, "ensemble_state"), "GET", idp.Callback(t, v.Location, mode), "")
		expect(t, complete, 303)
		return cookie(complete, "ensemble_session")
	}
	admin, member := login("valid"), login("other")
	const submit = "/v1/workspaces/product/missions"
	const check = "/v1/workspaces/product/mission-preview"
	q := core.NewMission{Mode: core.Connected, Goal: "Improve onboarding", Deliverable: "change", Publish: true, Budget: core.Micro, Snapshot: snapshot}
	// No paid run, scripted practice run or unchecked publication.
	expect(t, send(servers[0], admin, "POST", submit, termJSON(q)), 400)
	expect(t, send(servers[1], admin, "POST", submit, `{"goal":"make a sample"}`), 400)
	plain := q
	plain.Publish = false
	expect(t, send(servers[1], admin, "POST", check, termJSON(plain)), 400)
	expect(t, send(servers[1], member, "POST", check, termJSON(q)), 403)
	for i, h := range servers {
		fresh := q
		fresh.PreviewID = ""
		response := send(h, admin, "POST", check, termJSON(fresh))
		expect(t, response, 200)
		var v core.LaunchPreview
		if json.Unmarshal(response.Body.Bytes(), &v) != nil || v.Pilot == nil || !v.Pilot.SinglePilot || !v.SinglePilot || v.ID == "" || i > 0 && q.PreviewID != v.ID {
			t.Fatal("different terms or missing pilot restriction", response.Body.String())
		}
		q.PreviewID = v.ID
	}
	changed := q
	changed.Budget++
	expect(t, send(servers[0], admin, "POST", submit, termJSON(changed)), 400)

	// A second administrator has the same business goal and an independently
	// checked preview. The first operator's preview cannot stand in for it.
	owners := []*http.Cookie{admin, login("listedWrong")}
	other := q
	other.PreviewID = ""
	r := send(servers[1], owners[1], "POST", check, termJSON(other))
	expect(t, r, 200)
	var theirs core.LaunchPreview
	if json.Unmarshal(r.Body.Bytes(), &theirs) != nil || theirs.ID == "" || theirs.ID == q.PreviewID {
		t.Fatal("preview not bound to each owner")
	}
	expect(t, send(servers[1], owners[1], "POST", submit, termJSON(q)), 400)
	other.PreviewID = theirs.ID
	submissions := []string{termJSON(q), termJSON(other)}
	keys := []string{"pilot-first", "pilot-second"}
	type reply struct {
		i int
		w *httptest.ResponseRecorder
	}
	start := make(chan struct{})
	done := make(chan reply, 2)
	for i, h := range servers {
		go func() {
			<-start
			done <- reply{i, send(h, owners[i], "POST", submit, submissions[i], "Idempotency-Key", keys[i])}
		}()
	}
	close(start)
	x, y := <-done, <-done
	if x.w.Code != 200 {
		x, y = y, x
	}
	winner := expect(t, x.w, 200)
	expect(t, y.w, 400)
	if winner.ID == "" || !strings.Contains(y.w.Body.String(), "already started") {
		t.Fatal("expected exactly one pilot start")
	}
	// The client lost the accepted response. Replaying that exact request on
	// the other replica still recovers the original ID, even after a stop.
	recoverID := func() {
		t.Helper()
		r := send(servers[y.i], owners[x.i], "POST", submit, submissions[x.i], "Idempotency-Key", keys[x.i])
		if got := expect(t, r, 200); got.ID != winner.ID {
			t.Fatal("lost original receipt")
		}
	}
	recoverID()
	expect(t, send(servers[x.i], owners[x.i], "POST", "/v1/missions/"+winner.ID+"/commands", `{"action":"stop"}`), 200)
	recoverID()
	q.PreviewID = ""
	expect(t, send(servers[y.i], admin, "POST", check, termJSON(q)), 400)
	expect(t, send(servers[y.i], owners[x.i], "POST", submit, submissions[x.i]), 400)
	if err := bound.View(ctx, p, func(tx *core.Tx) error {
		var n int
		for _, e := range tx.Events("", 0, 500) {
			if e.Kind == "mission.created" {
				n++
			}
		}
		if n != 1 || tx.Workspace.Spent != 0 || tx.Workspace.Held != 0 {
			t.Fatal("duplicate mission or unexpected model charge")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
