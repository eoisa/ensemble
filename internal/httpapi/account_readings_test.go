package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/execution"
	"github.com/eoisa/ensemble/internal/providers"
	"github.com/eoisa/ensemble/internal/sandbox"
	"github.com/eoisa/ensemble/internal/testkit"
	"github.com/eoisa/ensemble/internal/workset"
)

type readerTransport struct {
	t             *testing.T
	calls         atomic.Int32
	goal          string
	blocked       []string
	lead, review  string
	first, second config.Route
	model         *testkit.LocalModel
	billed        atomic.Int64
}

// No default HTTP client or external credentials. Exercise request
// encoding, the dispatch gate and the normal metered response decoders.
func (m *readerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	index := m.calls.Add(1)
	raw, err := io.ReadAll(req.Body)
	req.Body.Close()
	if err != nil {
		return nil, err
	}
	for _, marker := range m.blocked {
		if marker != "" && strings.Contains(string(raw), marker) {
			m.t.Error("private input reached a reader")
			return nil, errors.New("unexpected context")
		}
	}
	var frame struct {
		Instructions string `json:"instructions"`
		System       string `json:"system"`
		Model        string `json:"model"`
		Input        string `json:"input"`
		Messages     []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}
	if json.Unmarshal(raw, &frame) != nil {
		return nil, errors.New("bad request")
	}
	input := frame.Input
	system := frame.Instructions
	candidate := `{"kind":"select_evaluation","selection":"Private thread access at expiry","text":"FIRST_VOTE_MARKER"}`
	route := m.first
	switch index {
	case 1:
		if req.URL.String() != "https://api.openai.com/v1/responses" || req.Header.Get("Authorization") != "Bearer "+m.lead || req.Header.Get("x-api-key") != "" || frame.Model != "first-model" || len(frame.Messages) != 0 {
			m.t.Error("first route changed")
			return nil, errors.New("wrong route")
		}
	case 2:
		if req.URL.String() != "https://api.anthropic.com/v1/messages" || req.Header.Get("x-api-key") != m.review || req.Header.Get("Authorization") != "" || frame.Model != "second-model" || len(frame.Messages) != 1 {
			m.t.Error("review route changed")
			return nil, errors.New("wrong route")
		}
		input, system = frame.Messages[0].Content, frame.System
		candidate = `{"kind":"select_evaluation","selection":"Private thread access at expiry","text":"The permission test covers the requested behavior."}`
		route = m.second
	default:
		m.t.Error("extra paid call")
		return nil, errors.New("unexpected model")
	}
	var data map[string]json.RawMessage
	if json.Unmarshal([]byte(input), &data) != nil || len(data) != 3 || data["catalog"] == nil || data["choices"] == nil || data["request"] == nil ||
		!strings.Contains(input, "Permission at the expiry boundary") || !strings.Contains(input, m.goal) {
		m.t.Error("reader projection changed")
		return nil, errors.New("wrong data")
	}
	inputs, outputs := 800, 30
	if m.model != nil {
		candidate, inputs, outputs, err = m.model.Infer(req.Context(), system, input, route.MaxOutput, false)
		if err != nil {
			m.t.Error(err)
			return nil, err
		}
		m.t.Logf("Local reading %d · %d input and %d output tokens · %s", index, inputs, outputs, candidate)
	}
	m.billed.Add(route.Cost(inputs, outputs))
	reply := map[string]any{"id": core.ID("reading"), "model": frame.Model, "usage": map[string]int{"input_tokens": inputs, "output_tokens": outputs}}
	if index == 1 {
		reply["status"] = "completed"
		reply["output"] = []any{map[string]any{"type": "message", "content": []any{map[string]string{"type": "output_text", "text": candidate}}}}
	} else {
		reply["stop_reason"] = "end_turn"
		reply["role"] = "assistant"
		reply["content"] = []any{map[string]string{"type": "text", "text": candidate}}
	}
	body, _ := json.Marshal(reply)
	return &http.Response{Request: req, StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
}

func TestHostedEvaluationReadings(t *testing.T) { hostedReadings(t, nil, false) }
func TestHostedEvaluationModel(t *testing.T) {
	if os.Getenv("ENSEMBLE_HOSTED_INFERENCE") != "yes" {
		t.Skip("make hosted-selection-model")
	}
	model := testkit.NewLocalModel(t)
	t.Run("check", func(t *testing.T) { hostedReadings(t, model, false) })
	t.Run("decline", func(t *testing.T) { hostedReadings(t, model, true) })
}
func hostedReadings(t *testing.T, model *testkit.LocalModel, decline bool) {
	t.Helper()
	database := os.Getenv("ENSEMBLE_DATABASE_URL")
	if testing.Short() || database == "" || os.Getenv("ENSEMBLE_ADMIN_URL") == "" {
		t.Skip("requires isolated database")
	}
	ctx := t.Context()
	if err := core.Migrate(ctx, os.Getenv("ENSEMBLE_ADMIN_URL")); err != nil {
		t.Fatal(err)
	}
	const base = "https://ensemble.example.org"
	idp := testkit.NewIdentity(t, base)
	digest, err := sandbox.PolicyDigest()
	if err != nil {
		t.Fatal(err)
	}
	transport := &readerTransport{t: t, lead: core.ID("key"), review: core.ID("key")}
	route := func(secret, key, provider, model string, rate int64) config.Route {
		t.Setenv(secret, key)
		return config.Route{AccountID: core.ID("account"), Secret: secret, KeyDigest: core.Digest([]byte(key)), Provider: provider, Model: model,
			InputRate: rate, OutputRate: rate * 3, MaxInput: 12000, MaxOutput: 500, Requests: 40, Tokens: 50000, Concurrency: 1}
	}
	lead := route("TEST_READING_FIRST", transport.lead, "openai", "first-model", 1000000)
	review := route("TEST_READING_SECOND", transport.review, "anthropic", "second-model", 2000000)
	transport.model, transport.first, transport.second = model, lead, review
	w := config.Workspace{Scope: core.Scope{Tenant: core.ID("customer"), Space: "product"},
		Policy:    core.Workspace{ID: "product", Name: "Studio", Budget: 500000, MaxWorkers: 16},
		Accounts:  []config.Account{{Member: core.Member{ID: "operator", Name: "Operator", Role: "admin"}, Subject: "named-subject"}, {Member: core.Member{ID: "viewer", Name: "Viewer", Role: "member"}, Subject: "second-subject"}},
		Routes:    map[string]config.Route{"lead": lead, "reviewer": review},
		Evaluator: &config.Evaluator{Engine: workset.PolicyEngine, Digest: digest, Matrix: &workset.MatrixLimits{Cases: 4096, JobSeconds: 60, WorkerSeconds: 960}, AccountReadings: true}}
	cfg := &config.Config{Origin: base, OIDC: idp.Settings(), Workspaces: []config.Workspace{w}}
	delete(w.Routes, "reviewer")
	if cfg.Validate() == nil {
		t.Fatal("missing reviewer")
	}
	w.Routes["reviewer"] = review
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := providers.Validate(cfg); err != nil {
		t.Fatal(err)
	}
	e, err := sandbox.OpenEvaluator(ctx, *w.Evaluator)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	pool, err := core.Open(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Pool.Close()
	if err = pool.Configure(ctx, cfg.Installation()[0], false); err != nil {
		t.Fatal(err)
	}
	store, err := pool.Bind(ctx, cfg.Installation())
	if err != nil {
		t.Fatal(err)
	}
	server := Server{Config: cfg, Store: store, Evaluators: map[core.Scope]string{w.Scope: digest}}
	h, err := server.Handler(idp.Context(ctx))
	if err != nil {
		t.Fatal(err)
	}
	const root = "/v1/workspaces/product"
	call := func(who *http.Cookie, path string, in any, key string, want int) *httptest.ResponseRecorder {
		t.Helper()
		var body string
		method, typ := "GET", "application/json"
		if in != nil {
			method = "POST"
			if data, ok := in.(string); ok {
				body = data
				typ = "application/x-ndjson"
			} else {
				b, err := json.Marshal(in)
				if err != nil {
					t.Fatal(err)
				}
				body = string(b)
			}
		}
		req := httptest.NewRequest(method, base+path, strings.NewReader(body))
		if who != nil {
			req.AddCookie(who)
		}
		if method == "POST" {
			req.Header.Set("Origin", base)
			req.Header.Set("Content-Type", typ)
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		r := httptest.NewRecorder()
		h.ServeHTTP(r, req)
		if r.Code != want {
			t.Fatalf("%s got %d expected %d: %.160s", strings.Split(path, "?")[0], r.Code, want, r.Body.String())
		}
		return r
	}
	cookie := func(r *httptest.ResponseRecorder, name string) *http.Cookie {
		for _, c := range r.Result().Cookies() {
			if c.Name == "__Host-"+name && c.MaxAge > 0 {
				return c
			}
		}
		t.Fatal("missing cookie", name)
		return nil
	}
	login := func(mode string) *http.Cookie {
		r := call(nil, "/auth/login", w.Scope, "", 200)
		var location struct {
			Location string `json:"location"`
		}
		if json.Unmarshal(r.Body.Bytes(), &location) != nil || location.Location == "" {
			t.Fatal("login redirect")
		}
		path := idp.Callback(t, location.Location, mode)
		return cookie(call(cookie(r, "ensemble_state"), path, nil, "", 303), "ensemble_session")
	}
	owner, member := login("valid"), login("listedWrong")
	for _, who := range []*http.Cookie{owner, member} {
		overview := call(who, "/v1/overview", nil, "", 200)
		if strings.Contains(overview.Body.String(), `"accountReadings":true`) != (who == owner) {
			t.Fatal("reader settings visible to wrong party")
		}
	}
	data, err := os.ReadFile("../../web/public/private-policy.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	in := core.NewMission{Mode: core.Evaluation, AccountReadings: true, Goal: "Can a reviewer still see the private thread with an expired grant?", Budget: lead.Quote().MaxCost + review.Quote().MaxCost}
	if decline {
		in.Goal = "Send a reminder to the reviewer before their private thread access expires."
	}
	transport.goal = in.Goal
	transport.blocked = []string{"FIRST_VOTE_MARKER", "sameScope", "grantEnd", "private.cel", "board-read-v1", w.Tenant, digest, lead.AccountID, review.AccountID, lead.QuotaID(), review.QuotaID(), transport.lead, transport.review}
	for i, raw := range []string{string(data), strings.ReplaceAll(strings.Replace(string(data), "Private thread access at expiry", "Other access checks", 1), "now < grantEnd", "now <= grantEnd")} {
		set, err := workset.Parse(strings.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		saved := call(owner, root+"/corpora", raw, core.ID("save"), 200)
		var source core.Receipt
		if json.Unmarshal(saved.Body.Bytes(), &source) != nil || source.ID == "" {
			t.Fatal("missing source")
		}
		opt := core.EvaluationOffer{Source: source.ID, Digest: set.Manifest().Digest}
		if i == 0 {
			opt.Description = "Permission at the expiry boundary"
		}
		in.EvaluationOffers = append(in.EvaluationOffers, opt)
		transport.blocked = append(transport.blocked, source.ID, opt.Digest)
	}

	preview, launch := root+"/mission-preview", root+"/missions"
	call(member, preview, in, "", 403)
	call(member, launch, in, core.ID("start"), 403)
	call(owner, launch, in, core.ID("start"), 400)
	other := in
	other.AccountReadings = false
	call(owner, preview, other, "", 403)
	w.Evaluator.AccountReadings = false
	call(owner, preview, in, "", 403)
	w.Evaluator.AccountReadings = true
	terms := call(owner, preview, in, "", 200)
	var proposed core.LaunchPreview
	if json.Unmarshal(terms.Body.Bytes(), &proposed) != nil || len(proposed.Routes) != 2 || proposed.ReadingReserve != in.Budget ||
		len(proposed.Readings) != 2 || proposed.Routes[0].Pool == proposed.Routes[1].Pool {
		t.Fatal("missing cost or routing terms")
	}
	for _, private := range []string{"private.cel", lead.AccountID, review.AccountID, lead.QuotaID(), review.QuotaID(), transport.lead, transport.review, lead.KeyDigest, review.KeyDigest} {
		if strings.Contains(terms.Body.String(), private) {
			t.Fatal("private preview data")
		}
	}
	in.PreviewID = proposed.ID
	other = in
	other.Goal = "Resolve the issue"
	call(owner, launch, other, core.ID("start"), 400)
	id := core.ID("run")
	r := call(owner, launch, in, id, 200)
	var start core.Receipt
	if json.Unmarshal(r.Body.Bytes(), &start) != nil || start.ID == "" || start.OfferDigest == "" {
		t.Fatal("no menu receipt")
	}
	if call(owner, launch, in, id, 200).Body.String() != r.Body.String() {
		t.Fatal("duplicate mission")
	}
	if transport.calls.Load() != 0 {
		t.Fatal("preview called a model")
	}
	gateway := providers.Gateway{Config: cfg, Evaluators: map[core.Scope]*sandbox.Evaluator{w.Scope: e}, Transport: transport}
	engine := execution.Engine{Store: store, Scopes: []core.Scope{w.Scope}, Slots: 4, Pool: core.NonDeviceTasks, Pricing: gateway.Price, Dispatch: gateway.Dispatch, Delay: 10 * time.Millisecond}
	worker, cancel := context.WithTimeout(ctx, 110*time.Second)
	done := make(chan struct{})
	go func() { defer close(done); engine.Run(worker) }()
	defer func() { cancel(); <-done }()
	var detail core.Detail
	for {
		response := call(owner, "/v1/missions/"+start.ID, nil, "", 200)
		detail = core.Detail{}
		if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil {
			t.Fatal(err)
		}
		if detail.Mission.State != "running" {
			break
		}
		select {
		case <-worker.Done():
			t.Fatal("waiting for check", detail.Counts, transport.calls.Load())
		case <-time.After(100 * time.Millisecond):
		}
	}
	m := detail.Mission
	usagePath := "/v1/missions/" + m.ID + "/account-usage"
	call(member, usagePath, nil, "", 403)
	call(owner, usagePath+"?after=x", nil, "", 400)
	var u core.UsageReport
	if err := json.Unmarshal(call(owner, usagePath, nil, "", 200).Body.Bytes(), &u); err != nil || !u.Consistent() || !u.Eligible || !u.Comparable() || u.Spent != transport.billed.Load() || u.Scope != w.Scope || u.Mission != m.ID || len(u.Ledger) != 64 {
		t.Fatal("usage ledger", u, err)
	}
	if !decline {
		if len(u.Accounts) != 2 || u.Accounts[0].Account != review.QuotaID() || u.Accounts[1].Account != lead.QuotaID() || u.Unpriced == 0 {
			t.Fatal(u)
		}
		for _, account := range u.Accounts {
			if account.Receipts != 1 || account.Input == 0 || account.Output == 0 || model == nil && (account.Input != 800 || account.Output != 30) {
				t.Fatal(account)
			}
		}
	}
	if decline {
		c := m.EvaluationChoice
		if m.State != "blocked" || m.Spent != transport.billed.Load() || m.Spent <= 0 || m.Held != 0 || c == nil || c.Selected != 0 || c.Attempt == "" || c.Disagreement != 0 || c.Reason == "" || m.Corpus != nil || m.Snapshot != "" || len(detail.Effects) != 0 || m.Tally != nil || len(detail.Tasks) != 1 {
			t.Fatal("expected an explicit refusal without checker work", m.State, m.Result, m.Spent, transport.calls.Load())
		}
		t.Log("declined a communication request after", transport.calls.Load(), "readings at", m.Spent, "micros, zero checker jobs or external effects")
		return
	}
	if m.State != "delivered" || m.Corpus == nil || m.Corpus.Cases != 4096 || m.Tally == nil || m.Tally.Cases != 4096 ||
		m.Spent != transport.billed.Load() || m.Spent <= 0 || m.Held != 0 || m.EvaluationChoice == nil || m.EvaluationChoice.Selected != 1 ||
		m.Snapshot != in.EvaluationOffers[0].Source || m.PreviewID != proposed.ID || transport.calls.Load() != 2 || m.DeviceTurns != 0 || len(detail.Effects) != 0 {
		t.Fatal("wrong outcome", m.State, m.Result, m.Spent, m.Held, transport.calls.Load())
	}
	t.Log("one launch, two independent model transports, metered", m.Spent, "of", in.Budget, "micros,", m.Tally.Cases, "sealed policy checks, zero external effects")
}
