// Package providers routes one metered agent turn at a time. Models receive
// bounded data and propose a typed action. They receive no tools or credentials.
package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/execution"
	"github.com/eoisa/isa-harness/internal/fixture"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/sandbox"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

type Gateway struct {
	Device    *Device
	Config    *config.Config
	Transport http.RoundTripper
}

var envName = regexp.MustCompile("^[A-Z][A-Z0-9_]{2,100}$")

type limits struct {
	rpm, tpm, concurrency int
	scope                 core.Scope
}

func Validate(c *config.Config) error {
	accounts := map[string]limits{}
	for _, w := range c.Workspaces {
		if w.Sandbox != nil {
			if err := sandbox.Validate(*w.Sandbox); err != nil {
				return err
			}
		}
		for role, r := range w.Routes {
			switch role {
			case "lead", "coordinator", "analyst", "researcher", "builder", "reviewer":
			default:
				return fmt.Errorf("unknown role %q", role)
			}
			if r.Provider != "openai" && r.Provider != "anthropic" || !envName.MatchString(r.Secret) || os.Getenv(r.Secret) == "" || !core.ValidID(r.Model) {
				return fmt.Errorf("invalid model or missing service credential for %s", role)
			}
			if r.InputRate < 1 || r.InputRate > 1e11 || r.OutputRate < 1 || r.OutputRate > 1e11 || r.MaxInput < 6000 || r.MaxInput > 2_000_000 || r.MaxOutput < 128 || r.MaxOutput > 200_000 || r.Requests < 1 || r.Tokens < r.MaxInput+r.MaxOutput || r.Concurrency < 1 {
				return fmt.Errorf("missing or unsafe limits for %s", role)
			}
			id := account(r)
			v := limits{r.Requests, r.Tokens, r.Concurrency, w.Scope}
			if old, ok := accounts[id]; ok && old != v {
				return errors.New("shared provider routes require one workspace and consistent account limits")
			}
			accounts[id] = v
		}
		if len(w.Routes) > 0 {
			if _, ok := w.Routes["lead"]; !ok {
				return errors.New("no lead route configured")
			}
		}
	}
	return nil
}
func account(r config.Route) string {
	return core.Digest([]byte(r.Provider + "\x00" + os.Getenv(r.Secret)))
}
func cost(r config.Route, input, output int) int64 {
	return (int64(input)*r.InputRate + int64(output)*r.OutputRate + 999999) / 1_000_000
}
func (g *Gateway) Price(scope core.Scope, m core.Mission, x core.Task) (core.Quote, error) {
	w := g.Config.Workspace(scope)
	if m.LocalModel != "" {
		if w == nil || !g.Config.Demo || g.Device == nil || g.Device.Binding() != m.Binding || m.LocalModel != core.DeviceModel || m.Mode != core.Local || m.Publish {
			return core.Quote{}, core.ErrDenied
		}
		if x.Role == "verifier" {
			if m.Snapshot != fixture.Source().ID {
				return core.Quote{}, core.ErrDenied
			}
			return core.Quote{Provider: "local/wasi-invite-checker"}, nil
		}
		return core.Quote{Provider: "local/" + m.LocalModel, Account: "local-device", Tokens: 16384, RequestsPerMinute: 96, TokensPerMinute: 96 * 16384, Concurrent: 2}, nil
	}
	if w == nil || m.Binding != w.Binding() {
		return core.Quote{}, core.ErrDenied
	}
	if x.Role == "verifier" {
		if m.Snapshot == fixture.Source().ID {
			return core.Quote{Provider: "local/sealed-js"}, nil
		}
		if w.Sandbox != nil && w.Sandbox.Snapshot == m.Snapshot {
			return core.Quote{Provider: "wasi/approved-checker"}, nil
		}
		return core.Quote{}, core.ErrDenied
	}
	r, ok := w.Routes[x.Role]
	if !ok || os.Getenv(r.Secret) == "" {
		return core.Quote{}, core.ErrDenied
	}
	return core.Quote{Provider: r.Provider + "/" + r.Model, Account: account(r), MaxCost: cost(r, r.MaxInput, r.MaxOutput), Tokens: r.MaxInput + r.MaxOutput, RequestsPerMinute: r.Requests, TokensPerMinute: r.Tokens, Concurrent: r.Concurrency}, nil
}

type block struct {
	Type string `json:"type"`
	Text string `json:"text"`
}
type usage struct {
	Input   *int `json:"input_tokens"`
	Output  *int `json:"output_tokens"`
	Cached  int  `json:"cache_read_input_tokens"`
	Created int  `json:"cache_creation_input_tokens"`
}
type reply struct {
	Model   string  `json:"model"`
	Role    string  `json:"role"`
	ID      string  `json:"id"`
	Status  string  `json:"status"`
	Stop    string  `json:"stop_reason"`
	Content []block `json:"content"`
	Output  []struct {
		Type    string  `json:"type"`
		Content []block `json:"content"`
	} `json:"output"`
	Usage *usage `json:"usage"`
}

func (g *Gateway) Perform(ctx context.Context, j core.Job) core.Outcome {
	w := g.Config.Workspace(j.Scope)
	quote, err := g.Price(j.Scope, j.Mission, j.Task)
	if err != nil || (j.Mission.Mode != core.Connected && j.Mission.LocalModel == "") || quote.Provider != j.Task.Provider || quote.MaxCost != j.Reservation {
		return core.Outcome{Failure: "Route or price changed"}
	}
	if j.Task.Role == "verifier" {
		if j.Mission.LocalModel != "" {
			return sandbox.Verify(ctx, g.Device.checker, j)
		}
		if j.Snapshot.ID == fixture.Source().ID {
			return execution.VerifyFixture(j)
		}
		return sandbox.Verify(ctx, *w.Sandbox, j)
	}
	if j.Mission.LocalModel != "" {
		return g.Device.perform(ctx, j)
	}
	r := w.Routes[j.Task.Role]
	b, err := connectedRequest(j, w, r)
	if err != nil {
		return core.Outcome{Failure: "The objective and required inputs exceed the approved input envelope. Split the work or narrow the request."}
	}
	url := "https://api.openai.com/v1/responses"
	if r.Provider == "anthropic" {
		url = "https://api.anthropic.com/v1/messages"
	}
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(b))
	if err != nil {
		return core.Outcome{Failure: "Invalid provider route"}
	}
	req.Header.Set("Content-Type", "application/json")
	if r.Stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	if r.Provider == "openai" {
		req.Header.Set("Authorization", "Bearer "+os.Getenv(r.Secret))
	} else {
		req.Header.Set("x-api-key", os.Getenv(r.Secret))
		req.Header.Set("anthropic-version", "2026-10-21")
	}
	cl := &http.Client{Transport: g.Transport, Timeout: 140 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := cl.Do(req)
	if err != nil {
		return core.Outcome{Uncertain: true}
	}
	defer res.Body.Close()
	if res.StatusCode == 429 {
		return core.Outcome{Failure: "Provider rate limit reached", Retryable: true}
	}
	if res.StatusCode == 400 || res.StatusCode == 401 || res.StatusCode == 403 || res.StatusCode == 404 || res.StatusCode == 413 || res.StatusCode == 422 {
		return core.Outcome{Failure: fmt.Sprintf("Provider rejected request (HTTP %d). Check route and account limits.", res.StatusCode)}
	}
	if res.StatusCode != 200 {
		return core.Outcome{Uncertain: true}
	}
	if r.Stream {
		if !isStream(res.Header) {
			return core.Outcome{Uncertain: true}
		}
		return streamed(r, res.Body)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, (4<<20)+1))
	if err != nil || len(raw) > 4<<20 {
		return core.Outcome{Uncertain: true}
	}
	return interpret(r, raw)
}
func interpret(r config.Route, body []byte) core.Outcome {
	var v reply
	if strictjson.Object(body) != nil || json.Unmarshal(body, &v) != nil {
		return core.Outcome{Uncertain: true}
	}
	return interpretReply(r, v)
}
func interpretReply(r config.Route, v reply) core.Outcome {
	if v.Usage == nil || v.Usage.Input == nil || v.Usage.Output == nil || !core.ValidID(v.ID) {
		return core.Outcome{Uncertain: true}
	}
	u := v.Usage
	input, output := *u.Input, *u.Output
	if input < 0 || output < 0 || u.Created < 0 || u.Cached < 0 || u.Created > r.MaxInput || u.Cached > r.MaxInput || input > r.MaxInput || output > r.MaxOutput {
		return core.Outcome{Uncertain: true}
	}
	// No cache writes are requested. Unknown premium billing is not released.
	if u.Created > 0 {
		return core.Outcome{Uncertain: true}
	}
	if r.Provider == "anthropic" {
		input += u.Cached
	}
	if input > r.MaxInput || input == 0 {
		return core.Outcome{Uncertain: true}
	}
	o := core.Outcome{Reference: v.ID, Input: input, Output: output, Charge: cost(r, input, output)}
	invalid := func() core.Outcome {
		o.Failure = "Provider did not produce one valid action"
		o.Retryable = true
		return o
	}
	var text strings.Builder
	if r.Provider == "openai" {
		if v.Status != "completed" {
			return invalid()
		}
		for _, msg := range v.Output {
			if msg.Type == "message" {
				for _, part := range msg.Content {
					if part.Type == "output_text" {
						text.WriteString(part.Text)
					}
				}
			}
		}
	} else {
		if v.Stop != "end_turn" {
			return invalid()
		}
		for _, part := range v.Content {
			if part.Type == "text" {
				text.WriteString(part.Text)
			}
		}
	}
	if !project.SafeText(text.String(), 128<<10) {
		return invalid()
	}
	if strictjson.Decode(strings.NewReader(text.String()), &o.Action, 128<<10) != nil || o.Action.Kind == "" {
		return invalid()
	}
	return o
}
