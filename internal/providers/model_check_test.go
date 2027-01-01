package providers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
)

const openMetadata = `{"object":"model","id":"demo-open","created":1,"owned_by":"synthetic-private","shutdown_date":null}`
const claudeMetadata = `{"type":"model","id":"demo-sonnet","max_input_tokens":32000,"max_tokens":4096,"lifecycle":"active","retires_at":null,"capabilities":{"test":true}}`

func modelResponse(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json; charset=utf-8"}}, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}
}

func TestModelReview(t *testing.T) {
	ctx := t.Context()
	cfg := configs(t)
	w := &cfg.Workspaces[0]
	var calls []string
	var secrets []string
	for _, r := range w.Routes {
		secrets = append(secrets, r.Secret, r.KeyDigest, r.AccountID)
	}
	transport := roundtrip(func(req *http.Request) (*http.Response, error) {
		if req.Method != "GET" || req.Body != nil || req.Header.Get("Accept") != "application/json" || req.Header.Get("Cookie") != "" || req.Header.Get("Referer") != "" || req.URL.RawQuery != "" {
			t.Fatal("unexpected data sent")
		}
		calls = append(calls, req.URL.String())
		switch req.URL.String() {
		case "https://api.openai.com/v1/models/demo-open":
			if req.Header.Get("Authorization") != "Bearer synthetic-open" || req.Header.Get("X-Api-Key") != "" || req.Header.Get("anthropic-version") != "" {
				t.Fatal("wrong OpenAI headers")
			}
			return modelResponse(openMetadata), nil
		case "https://api.anthropic.com/v1/models/demo-sonnet":
			if req.Header.Get("Authorization") != "" || req.Header.Get("X-Api-Key") != "synthetic-claude" || req.Header.Get("anthropic-version") != "2026-10-21" {
				t.Fatal("wrong Anthropic headers")
			}
			return modelResponse(claudeMetadata), nil
		default:
			t.Fatal("wrong endpoint")
		}
		return nil, errors.New("unexpected call")
	})
	review := func(pin string) ModelReview {
		t.Helper()
		view, err := reviewModels(ctx, cfg, w.Scope, pin, transport)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(view)
		for _, s := range append(secrets, "synthetic-private", "synthetic-open", "synthetic-claude", "capabilities") {
			if strings.Contains(string(raw), s) {
				t.Fatal("private provider fields in review")
			}
		}
		return view
	}
	initial := review("")
	if initial.Mode != "offline" || len(initial.ReviewSHA256) != 64 || initial.CheckedAt != nil || len(initial.Checks) != 2 || len(calls) != 0 || !reflect.DeepEqual(review(""), initial) {
		t.Fatal("unexpected network activity or unstable plan")
	}
	for i, c := range initial.Checks {
		if c.Metadata != nil || c.Pool != i+1 || c.Concurrency != 8 || c.Requests != 100 || c.Tokens != 500000 {
			t.Fatal(c)
		}
		for _, u := range c.Uses {
			if u.MaxMicros != 104960 || u.ReceiptModel != c.Model {
				t.Fatal("wrong charge ceiling or receipt", u)
			}
		}
	}
	if len(initial.Checks[0].Uses) != 4 || len(initial.Checks[1].Uses) != 2 {
		t.Fatal("incorrect grouping")
	}
	live := review(initial.ReviewSHA256)
	if live.Mode != "metadata" || live.CheckedAt == nil || len(calls) != 2 || live.ReviewSHA256 != initial.ReviewSHA256 ||
		live.Checks[0].Metadata.ID != "demo-open" || live.Checks[1].Metadata.MaxInput != 32000 {
		t.Fatal("missing or repeated provider read")
	}
	at := live.CheckedAt.Add(time.Minute)
	for _, route := range w.Routes {
		t.Setenv(route.Secret, "")
	}
	if err := CheckModelEvidence(ctx, cfg, w.Scope, live, at); err != nil || len(calls) != 2 {
		t.Fatal("offline evidence review required a credential or changed the record", err)
	}
	for name, edit := range map[string]func(*ModelReview){
		"missing metadata":   func(r *ModelReview) { r.Checks[1].Metadata = nil },
		"expired model":      func(r *ModelReview) { r.Checks[0].Metadata.Shutdown = "2000-01-01" },
		"retired model":      func(r *ModelReview) { r.Checks[1].Metadata.Lifecycle = "retired" },
		"identity mismatch":  func(r *ModelReview) { r.Checks[0].Metadata.ID = "other-model" },
		"insufficient limit": func(r *ModelReview) { r.Checks[1].Metadata.MaxOutput = 1 },
		"unexpected alias":   func(r *ModelReview) { r.Checks[0].Metadata.ReceiptUnresolved = true },
		"missed role":        func(r *ModelReview) { r.Checks[0].Uses = r.Checks[0].Uses[:0] },
		"late":               func(r *ModelReview) { later := at.Add(time.Second); r.CheckedAt = &later },
		"offline":            func(r *ModelReview) { r.Mode = "offline" },
	} {
		t.Run(name, func(t *testing.T) {
			b, err := json.Marshal(live)
			var r ModelReview
			if err != nil || json.Unmarshal(b, &r) != nil {
				t.Fatal("clone", err)
			}
			edit(&r)
			if CheckModelEvidence(ctx, cfg, w.Scope, r, at) == nil {
				t.Fatal("accepted changed evidence")
			}
		})
	}
	for role, route := range w.Routes {
		route.AccountID = "new-pool"
		w.Routes[role] = route
	}
	if CheckModelEvidence(ctx, cfg, w.Scope, live, at) == nil || len(calls) != 2 {
		t.Fatal("accepted another routing plan")
	}
}

func TestModelReviewBindsAllRolesBeforeContact(t *testing.T) {
	cfg := configs(t)
	w := &cfg.Workspaces[0]
	ctx := t.Context()
	lead := w.Routes["lead"]
	r := w.Routes["reviewer"]
	r.Secret = "ENSEMBLE_TEST_OTHER_KEY"
	w.Routes["reviewer"] = r
	t.Setenv(r.Secret, "")
	contacted := false
	never := roundtrip(func(*http.Request) (*http.Response, error) {
		contacted = true
		return nil, errors.New("unexpected network")
	})
	preview, err := reviewModels(ctx, cfg, w.Scope, "", never)
	if err != nil || contacted || len(preview.Checks) != 2 {
		t.Fatal("offline review required a key", err)
	}
	pin := preview.ReviewSHA256
	reject := func(ctx context.Context, s core.Scope, pin string) {
		t.Helper()
		got, err := reviewModels(ctx, cfg, s, pin, never)
		if err == nil || contacted || !reflect.DeepEqual(got, ModelReview{}) {
			t.Fatal("unexpected contact or partial review", err)
		}
	}
	reject(ctx, w.Scope, pin)
	t.Setenv(r.Secret, "synthetic-claude")
	reject(ctx, w.Scope, strings.Repeat("a", 64))
	reject(ctx, core.Scope{Tenant: "other", Space: w.Space}, pin)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	reject(cancelled, w.Scope, pin)
	for _, change := range []func(*config.Route){
		func(r *config.Route) { r.InputRate++ }, func(r *config.Route) { r.Model = "other" }, func(r *config.Route) { r.ReceiptModel = "pinned" },
		func(r *config.Route) { r.MaxOutput++ }, func(r *config.Route) { r.Secret = "ENSEMBLE_TEST_ANOTHER_OPEN" },
		func(r *config.Route) { r.Stream = true }, func(r *config.Route) { r.Model = "../different" },
	} {
		t.Setenv("ENSEMBLE_TEST_ANOTHER_OPEN", "synthetic-open")
		edited := lead
		change(&edited)
		w.Routes["lead"] = edited
		reject(ctx, w.Scope, pin)
	}
	w.Routes["lead"] = lead
	cfg.Origin = "https://elsewhere.example.test"
	reject(ctx, w.Scope, pin)
	cfg.Demo = true
	reject(ctx, w.Scope, "")
}

func TestModelReviewRejectsResponse(t *testing.T) {
	cfg := configs(t)
	w := cfg.Workspaces[0]
	view, err := ReviewModels(t.Context(), cfg, w.Scope, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, which := range []string{"redirect", "forbidden", "body", "partial", "malformed", "oversize", "missing", "html", "id", "kind", "second", "transport", "cancelled", "duplicate", "ambiguous", "truncated"} {
		t.Run(which, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			rt := roundtrip(func(*http.Request) (*http.Response, error) {
				calls++
				bad := modelResponse("private-response")
				switch which {
				case "redirect":
					bad.StatusCode = 307
					bad.Header.Set("Location", "https://example.test/other")
				case "forbidden":
					bad.StatusCode = 403
					bad.Status = "private-response"
				case "body":
					return bad, nil
				case "partial":
					bad.StatusCode = 206
				case "malformed":
					return modelResponse(openMetadata + openMetadata), nil
				case "oversize":
					big := modelResponse(openMetadata + strings.Repeat(" ", 256<<10))
					big.ContentLength = -1
					return big, nil
				case "missing":
					return modelResponse(`{"object":"model"}`), nil
				case "html":
					bad.Header.Set("Content-Type", "text/html")
				case "id":
					return modelResponse(`{"object":"model","id":"private-response"}`), nil
				case "kind":
					return modelResponse(`{"type":"model","id":"demo-open"}`), nil
				case "second":
					if calls == 1 {
						return modelResponse(openMetadata), nil
					}
				case "transport":
					return nil, errors.New("synthetic-open private-response")
				case "cancelled":
					cancel()
					return modelResponse(openMetadata), nil
				case "duplicate":
					return modelResponse(`{"object":"model","id":"private-response","ID":"demo-open"}`), nil
				case "ambiguous":
					return modelResponse(`{"object":"model","ID":"demo-open"}`), nil
				case "truncated":
					bad = modelResponse(openMetadata)
					bad.ContentLength++
				}
				return bad, nil
			})
			got, err := reviewModels(ctx, cfg, w.Scope, view.ReviewSHA256, rt)
			expected := 1
			if which == "second" {
				expected = 2
			}
			if err == nil || !reflect.DeepEqual(got, ModelReview{}) || calls != expected || strings.Contains(err.Error(), "private-response") || strings.Contains(err.Error(), "synthetic-open") {
				t.Fatal("exposed partial or sensitive result", calls, err)
			}
		})
	}
}

func TestModelReviewLifecycle(t *testing.T) {
	now := time.Date(2030, 1, 1, 3, 2, 1, 0, time.UTC)
	claude := ModelCheck{Provider: "anthropic", Model: "latest", Uses: []modelUse{{Role: "lead", ReceiptModel: "demo-sonnet", MaxInput: 32000, MaxOutput: 4096}}}
	open := ModelCheck{Provider: "openai", Model: "demo-open", Uses: []modelUse{{Role: "lead", ReceiptModel: "pinned-version"}}}
	for _, tc := range []struct {
		c             ModelCheck
		src, from, to string
		ok            bool
	}{
		{claude, claudeMetadata, "active", "retired", false},
		{claude, claudeMetadata, "active", "unknown", false},
		{claude, claudeMetadata, "demo-sonnet", "latest", false},
		{claude, claudeMetadata, "max_tokens", "other", false},
		{claude, claudeMetadata, "4096", "4095", false},
		{claude, claudeMetadata, "32000", "31999", false},
		{claude, claudeMetadata, "null", `"bad-date"`, false},
		{claude, claudeMetadata, "32000", "null", false},
		{claude, claudeMetadata, "demo-sonnet", "demo-sonnet", true},
		{open, openMetadata, "null", `"2029-12-31"`, false},
		{open, openMetadata, "shutdown_date", "SHUTDOWN_DATE", false},
		{claude, claudeMetadata, "retires_at", "Retires_at", false},
		{open, openMetadata, "null", `"2030-01-01"`, false},
		{open, openMetadata, "null", `"2030-02-01"`, true},
		{open, openMetadata, "null", `"not-a-date"`, false},
		{open, openMetadata, "demo-open", "pinned-version", true},
	} {
		raw := strings.Replace(tc.src, tc.from, tc.to, 1)
		got, err := parseModelMetadata(tc.c, []byte(raw), now)
		if (err == nil) != tc.ok {
			t.Fatal("lifecycle mismatch", raw, err)
		}
		if tc.ok && got.ReceiptUnresolved != (got.ID == "demo-open") {
			t.Fatal("alias resolution")
		}
	}
	overdue := strings.NewReplacer("active", "deprecated", "null", `"2029-12-31T02:23:44Z"`).Replace(claudeMetadata)
	m, err := parseModelMetadata(claude, []byte(overdue), now)
	if err != nil || m.RetiresAt == nil || m.Lifecycle != "deprecated" {
		t.Fatal("lost deprecation warning", err)
	}
}

func TestModelReviewSeparatesWorkspaceAndKey(t *testing.T) {
	cfg := configs(t)
	w := &cfg.Workspaces[0]
	selected := w.Scope
	// A second key on the same account needs separate verification,
	// but does not entitle the team to a second rate allowance.
	r := w.Routes["lead"]
	r.Secret = "ENSEMBLE_TEST_SECOND_OPEN"
	t.Setenv(r.Secret, "another-open")
	r.KeyDigest = core.Digest([]byte("another-open"))
	w.Routes["lead"] = r
	peer := config.Workspace{Scope: core.Scope{Tenant: "peer", Space: w.Space}, Routes: map[string]config.Route{}}
	r.Secret = "ENSEMBLE_TEST_INACCESSIBLE_PEER"
	r.AccountID = "peer-account"
	r.KeyDigest = core.Digest([]byte("other-secret"))
	peer.Routes["lead"] = r
	cfg.Workspaces = append(cfg.Workspaces, peer)
	view, err := ReviewModels(t.Context(), cfg, selected, "")
	if err != nil || len(view.Checks) != 3 || view.Checks[0].Pool != view.Checks[2].Pool {
		t.Fatal("incorrect account or key grouping", err)
	}
	seen := map[string]int{}
	rt := roundtrip(func(req *http.Request) (*http.Response, error) {
		auth := req.Header.Get("Authorization")
		seen[auth]++
		if auth == "" {
			return modelResponse(claudeMetadata), nil
		}
		return modelResponse(openMetadata), nil
	})
	if _, err = reviewModels(t.Context(), cfg, peer.Scope, view.ReviewSHA256, rt); err == nil || len(seen) > 0 {
		t.Fatal("wrong workspace allowed")
	}
	if _, err = reviewModels(t.Context(), cfg, selected, view.ReviewSHA256, rt); err != nil || len(seen) != 3 || seen["Bearer another-open"] != 1 || seen["Bearer synthetic-open"] != 1 || seen[""] != 1 {
		t.Fatal("missing or repeated lookup", err)
	}
}
