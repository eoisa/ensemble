package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/appmodel"
	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/execution"
	"github.com/eoisa/ensemble/internal/fixture"
)

type roundtrip func(*http.Request) (*http.Response, error)

func (rt roundtrip) RoundTrip(req *http.Request) (*http.Response, error) { return rt(req) }
func configs(t *testing.T) *config.Config {
	t.Helper()
	t.Setenv("ENSEMBLE_TEST_OPENAI", "synthetic-open")
	t.Setenv("ENSEMBLE_TEST_ANTHROPIC", "synthetic-claude")
	r := config.Route{AccountID: "test-openai", KeyDigest: core.Digest([]byte("synthetic-open")), Provider: "openai", Model: "demo-open", Secret: "ENSEMBLE_TEST_OPENAI", InputRate: 2_000_000, OutputRate: 10_000_000, MaxInput: 32000, MaxOutput: 4096, Tokens: 500000, Requests: 100, Concurrency: 8}
	a := r
	a.AccountID = "test-claude"
	a.KeyDigest = core.Digest([]byte("synthetic-claude"))
	a.Provider = "anthropic"
	a.Model = "demo-sonnet"
	a.Secret = "ENSEMBLE_TEST_ANTHROPIC"
	c := &config.Config{Origin: "https://ensemble.example.test", Workspaces: []config.Workspace{{Scope: core.Scope{Tenant: core.ID("provider"), Space: "home"}, Routes: map[string]config.Route{"lead": r, "coordinator": r, "builder": a, "reviewer": a, "researcher": r, "analyst": r}}}}
	if err := Validate(c); err != nil {
		t.Fatal(err)
	}
	return c
}
func response(r string, status int) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(r)), Header: make(http.Header)}
}
func TestReceipts(t *testing.T) {
	c := configs(t)
	w := c.Workspaces[0]
	r := w.Routes["lead"]
	raw := `{"id":"resp_0001","model":"demo-open","status":"completed","usage":{"input_tokens":100,"output_tokens":40},"output":[{"type":"message","content":[{"type":"output_text","text":"{\"kind\":\"note\",\"text\":\"progress\"}"}]}]}`
	o := interpret(r, []byte(raw))
	if o.Charge != 600 || o.Action.Kind != "note" || o.Uncertain {
		t.Fatal(o)
	}
	alias := r
	alias.ReceiptModel = "pinned-resolved-name"
	if !interpret(alias, []byte(raw)).Uncertain || interpret(alias, []byte(strings.ReplaceAll(raw, "demo-open", alias.ReceiptModel))).Charge != 600 {
		t.Fatal("unapproved alias or usage")
	}
	for _, body := range []string{"{}", strings.ReplaceAll(raw, "demo-open", "other"), strings.ReplaceAll(raw, "demo-open", ""), strings.Replace(raw, `"input_tokens":`, `"input_tokens":1,"input_tokens":`, 1), strings.Replace(raw, "100", "10000000", 1), strings.Replace(raw, "input_tokens", "removed", 1)} {
		if !interpret(r, []byte(body)).Uncertain {
			t.Fatal("missing or out-of-range usage trusted")
		}
	}
	if o.Action.Text != "progress" {
		t.Fatal(o)
	}
	for _, body := range []string{strings.Replace(raw, `\"kind\":`, `\"kind\":\"fork\",\"kind\":`, 1), strings.Replace(raw, "kind", "grant", 1), strings.Replace(raw, "completed", "incomplete", 1)} {
		got := interpret(r, []byte(body))
		if got.Failure == "" || got.Charge != 600 {
			t.Fatalf("invalid result was not metered: %+v", got)
		}
	}
}
func TestApplicationRoutesAreOptInAndDesktopOnly(t *testing.T) {
	cfg := configs(t)
	w := &cfg.Workspaces[0]
	w.Applications = []config.Application{{ID: "owlfred", Full: true}}
	g := &Gateway{Config: cfg, AppModel: &appmodel.Broker{}}
	m := core.Mission{Mode: core.Connected, Binding: w.Binding(), Roles: core.ApplicationRoles("change")}
	for role, r := range w.Routes {
		if q, err := g.Price(w.Scope, m, core.Task{Role: role}); err != nil || q != r.Quote() {
			t.Fatalf("hosted %s route changed", role)
		}
	}
	m.ApplicationModel = &core.ApplicationModel{Grant: core.ID("grant"), MaxCalls: 5}
	x := core.Task{Role: "lead"}
	if _, err := g.Price(w.Scope, m, x); err != core.ErrDenied {
		t.Fatal("desktop role on a hosted server")
	}
	cfg.Desktop = true
	w.Routes = nil
	m.Binding = w.Binding()
	w.Applications[0].Full = false
	if _, err := g.Price(w.Scope, m, x); err != core.ErrDenied {
		t.Fatal("workflow-only application authorized")
	}
	w.Applications[0].Full = true
	if q, err := g.Price(w.Scope, m, x); err != nil || q.Provider != "application/lead" {
		t.Fatal("desktop owner denied")
	}
	m.ApplicationModel = nil
	if _, err := g.Price(w.Scope, m, x); err != core.ErrDenied {
		t.Fatal("desktop mission without an application grant")
	}
}

func TestGatewayBoundaries(t *testing.T) {
	cfg := configs(t)
	w := cfg.Workspaces[0]
	m := core.Mission{Mode: core.Connected, Binding: w.Binding(), Goal: "Inspect"}
	task := core.Task{Role: "reviewer"}
	g := &Gateway{Config: cfg}
	q, err := g.Price(w.Scope, m, task)
	if err != nil {
		t.Fatal(err)
	}
	task.Provider = q.Provider
	j := core.Job{Task: task, Scope: w.Scope, Mission: m, Posts: []core.Post{{Text: "secret poll"}}, Artifacts: []core.Artifact{{Body: "other conclusion"}}, Reservation: q.MaxCost}
	reqs := 0
	g.Transport = roundtrip(func(req *http.Request) (*http.Response, error) {
		reqs++
		b, _ := io.ReadAll(req.Body)
		for _, s := range []string{"other conclusion", "secret poll", "synthetic-claude"} {
			if strings.Contains(string(b), s) {
				t.Fatal("unexpected context")
			}
		}
		res := response("", 307)
		res.Header.Set("Location", "https://example.test/")
		return res, nil
	})
	if !g.Dispatch(t.Context(), j, admitFixture).Uncertain || reqs != 1 {
		t.Fatal("ambiguous response followed or released")
	}
	cfg.Workspaces[0].Routes["lead"] = w.Routes["reviewer"]
	if g.Dispatch(t.Context(), j, admitFixture).Failure == "" || reqs != 1 {
		t.Fatal("configuration change accepted")
	}
}
func TestMixedProviderWorkflow(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%v", stream), func(t *testing.T) { exerciseMixed(t, stream) })
	}
}
func exerciseMixed(t *testing.T, stream bool) {
	if testing.Short() || os.Getenv("ENSEMBLE_DATABASE_URL") == "" {
		t.Skip("use make test")
	}
	s, err := core.Open(t.Context(), os.Getenv("ENSEMBLE_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Pool.Close()
	cfg := configs(t)
	w := cfg.Workspaces[0]
	if stream {
		for role, r := range w.Routes {
			r.Stream = true
			w.Routes[role] = r
		}
	}
	p := core.Principal{Scope: w.Scope, User: "owner"}
	if err = s.Provision(t.Context(), p.Scope, core.Workspace{ID: "home", Name: "Acme", Budget: 5_000_000, MaxWorkers: 32}, []core.Member{{ID: p.User, Name: "Owner", Role: "admin"}}); err != nil {
		t.Fatal(err)
	}
	var result core.Receipt
	err = s.Write(t.Context(), p, func(tx *core.Tx) error {
		result, err = tx.Create(core.NewMission{Goal: "Preserve valid invitations", Mode: core.Connected, Binding: w.Binding(), Budget: 1_000_000})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	g := &Gateway{Config: cfg}
	g.Transport = roundtrip(func(req *http.Request) (*http.Response, error) {
		n++
		var body map[string]any
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		var a core.Action
		switch n {
		case 1:
			a = core.Action{Kind: "fork", Team: []core.Assignment{{Role: "coordinator", Name: "Integration", Goal: "Delegate a patch"}}}
		case 2:
			a = core.Action{Kind: "fork", Team: []core.Assignment{{Role: "builder", Name: "Implement", Goal: "Restore the invitation destination"}}}
		case 3:
			a = core.Action{Kind: "read", Path: fixture.File}
		case 4:
			raw, _ := json.Marshal(body)
			if !strings.Contains(string(raw), "returnedFromSignIn") {
				t.Fatal("file read not visible")
			}
			a = core.Action{Kind: "patch", Edits: fixture.Patch(), Text: "Keep verified workspace"}
		case 5:
			a = core.Action{Kind: "report", Text: "Verified"}
		case 6:
			a = core.Action{Kind: "deliver", Text: "Regression went from six to twelve."}
		default:
			t.Fatalf("unexpected call %d", n)
		}
		action, _ := json.Marshal(a)
		reply := map[string]any{"model": body["model"], "id": fmt.Sprintf("receipt_%d", n), "usage": map[string]int{"input_tokens": 1000, "output_tokens": 100}}
		if n == 3 || n == 4 {
			if req.URL.Host != "api.anthropic.com" || req.Header.Get("x-api-key") != "synthetic-claude" || req.Header.Get("Authorization") != "" || body["system"] == nil {
				t.Fatal("invalid Anthropic request")
			}
			reply["stop_reason"] = "end_turn"
			reply["content"] = []block{{Type: "text", Text: string(action)}}
		} else {
			if req.URL.Host != "api.openai.com" || req.Header.Get("Authorization") != "Bearer synthetic-open" || req.Header.Get("x-api-key") != "" || body["store"] != false {
				t.Fatal("invalid OpenAI request")
			}
			reply["status"] = "completed"
			reply["output"] = []map[string]any{{"type": "message", "content": []block{{Type: "output_text", Text: string(action)}}}}
		}
		if stream {
			if body["stream"] != true {
				t.Fatal("missing stream option")
			}
			return scriptedStream(req.URL.Host == "api.anthropic.com", reply, string(action)), nil
		}
		b, _ := json.Marshal(reply)
		return response(string(b), 200), nil
	})
	e := execution.Engine{Store: s, Pricing: g.Price, Dispatch: g.Dispatch}
	for i := 0; i < 15; i++ {
		err = e.Step(context.Background(), p.Scope)
		if errors.Is(err, core.ErrIdle) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	err = s.View(t.Context(), p, func(tx *core.Tx) error {
		d, err := tx.Detail(result.ID)
		if err != nil {
			return err
		}
		if n != 6 || d.Mission.State != "delivered" || d.Mission.Spent != 18_000 || d.Mission.Held != 0 || len(d.Tasks) != 4 || len(d.Effects) != 0 {
			t.Fatalf("unexpected mission: %+v tasks %d requests %d", d.Mission, len(d.Tasks), n)
		}
		metrics, err := tx.Activity(d.Mission)
		if err != nil {
			return err
		}
		if stream {
			if metrics.Recorded != 6 || metrics.Summary.Peak != 1 || metrics.Summary.Population != 1 || metrics.Summary.Excluded != 4 {
				t.Fatal(metrics)
			}
		} else if metrics.Recorded != 0 || metrics.Summary.Peak != 0 {
			t.Fatal("opaque provider call credited")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWrongModelKeyAtDispatch(t *testing.T) {
	cfg := configs(t)
	w := cfg.Workspaces[0]
	g := Gateway{Config: cfg, Transport: roundtrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("sent a request with an unapproved credential")
		return nil, nil
	})}
	m := core.Mission{Mode: core.Connected, Binding: w.Binding(), Goal: "Inspect"}
	task := core.Task{Role: "lead"}
	q, err := g.Price(w.Scope, m, task)
	if err != nil {
		t.Fatal(err)
	}
	task.Provider = q.Provider
	j := core.Job{Task: task, Scope: w.Scope, Mission: m, Reservation: q.MaxCost}
	t.Setenv(w.Routes["lead"].Secret, "unauthorized-replacement")
	if Validate(cfg) == nil {
		t.Fatal("replica with mismatched key started")
	}
	if _, err = g.Price(w.Scope, m, task); !errors.Is(err, core.ErrDenied) {
		t.Fatal("changed key was admitted", err)
	}
	if actual := g.Dispatch(t.Context(), j, admitFixture); actual.Failure == "" || actual.Charge != 0 || actual.Uncertain {
		t.Fatal("missing definitive local rejection", actual)
	}
}

func admitFixture(*core.ModelRequest) error { return nil }
