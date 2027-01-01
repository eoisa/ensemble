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
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/appmodel"
	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/execution"
	"github.com/eoisa/ensemble/internal/fixture"
	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/sandbox"
	"github.com/eoisa/ensemble/internal/strictjson"
	"github.com/eoisa/ensemble/internal/workset"
)

type Gateway struct {
	AppModel   *appmodel.Broker
	Evaluators map[core.Scope]*sandbox.Evaluator
	Verifiers  map[core.Scope]*sandbox.Evaluator
	// A separated device lead validates the operator's policy digest.
	// These identities alone can never price or execute checker work.
	ChoiceProfiles map[core.Scope]string
	Device         *Device
	Config         *config.Config
	Transport      http.RoundTripper
}

func Validate(c *config.Config) error {
	if err := c.ValidateRoutes(); err != nil {
		return err
	}
	for _, w := range c.Workspaces {
		if err := w.ValidateTools(); err != nil {
			return err
		}
		for _, tool := range w.Tools {
			if err := sandbox.ValidateTool(tool); err != nil {
				return errors.New("missing or changed analysis tool")
			}
		}
		if w.Evaluator != nil {
			if err := sandbox.ValidateEvaluator(*w.Evaluator); err != nil {
				return err
			}
		}
		if w.Sandbox != nil {
			check := sandbox.Validate
			if w.ProcessLogins != nil {
				check = sandbox.ValidateTaskChecker
			}
			if err := check(*w.Sandbox); err != nil {
				return err
			}
		}
		for role, r := range w.Routes {
			if !r.Matches(os.Getenv(r.Secret)) {
				return fmt.Errorf("missing or unrecognized model credential for %s", role)
			}
		}
	}
	return nil
}

func (g *Gateway) Price(scope core.Scope, m core.Mission, x core.Task) (core.Quote, error) {
	w := g.Config.Workspace(scope)
	if m.Mode == core.Evaluation {
		e := g.Evaluators[scope]
		if m.ChoosingEvaluation() {
			c := m.EvaluationChoice
			if w == nil || m.Binding != w.Binding() {
				return core.Quote{}, core.ErrDenied
			}
			if m.ChoosingOnAccount() {
				if g.Config.Demo || w.Evaluator == nil || !w.Evaluator.AccountReadings || g.ChoiceProfiles != nil {
					return core.Quote{}, core.ErrDenied
				}
			} else if !g.Config.Demo || g.Device == nil || c.Binding != g.Device.Binding() {
				return core.Quote{}, core.ErrDenied
			}
			for _, p := range c.Options {
				match := e.Matches(p.Profile)
				if g.ChoiceProfiles != nil {
					id := g.ChoiceProfiles[scope]
					match = e == nil && id != "" && w.Evaluator != nil && w.Evaluator.Engine == workset.PolicyEngine && w.Evaluator.Digest == id && p.Profile.Checker == id
				}
				if w.EvaluationEngine() != p.Profile.Engine || !match || !g.Config.MatrixLimits(scope).Permits(p.Profile.Manifest) {
					return core.Quote{}, core.ErrDenied
				}
			}
			if m.ChoosingOnAccount() {
				reader, ok := m.AccountReader(x)
				if !ok {
					return core.Quote{}, core.ErrDenied
				}
				// Avoid spending on the first reader when its required
				// reviewer has already lost its approved credential.
				for _, expected := range c.Readers {
					r, exists := w.Routes[expected.Role]
					if !exists || !r.Matches(os.Getenv(r.Secret)) {
						return core.Quote{}, core.ErrDenied
					}
				}
				r := w.Routes[reader.Role]
				if !m.AcceptReaderQuote(x, r.Quote()) {
					return core.Quote{}, core.ErrDenied
				}
				return r.Quote(), nil
			}
			return m.CorpusQuote(x)
		}
		if w == nil || m.Binding != w.Binding() || m.Corpus == nil || w.EvaluationEngine() != m.Corpus.Engine || !e.Matches(*m.Corpus) || !g.Config.MatrixLimits(scope).Permits(m.Corpus.Manifest) {
			return core.Quote{}, core.ErrDenied
		}
		return m.CorpusQuote(x)
	}
	if x.Role == "tool" {
		if w == nil {
			return core.Quote{}, core.ErrDenied
		}
		if m.Mode == core.Connected {
			if g.Config.Demo || m.Binding != w.Binding() || m.LocalModel != "" {
				return core.Quote{}, core.ErrDenied
			}
		} else if m.Mode != core.Local || !g.Config.Demo || g.Device == nil || g.Device.Binding() != m.Binding || m.LocalModel != core.DeviceModel || m.Publish {
			return core.Quote{}, core.ErrDenied
		}
		if _, ok := w.Tool(x.Tool); !ok {
			return core.Quote{}, core.ErrDenied
		}
		return m.ToolQuote(x)
	}
	if m.LocalModel != "" {
		if w == nil || !g.Config.Demo || g.Device == nil || g.Device.Binding() != m.Binding || m.LocalModel != core.DeviceModel || m.Mode != core.Local || m.Publish {
			return core.Quote{}, core.ErrDenied
		}
		if x.Role == "verifier" {
			name := m.DeviceChecker()
			if name == "" {
				return core.Quote{}, core.ErrDenied
			}
			return core.Quote{Provider: name}, nil
		}
		return core.DeviceQuote(), nil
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
	if m.ApplicationModel != nil {
		if !g.Config.Desktop || g.AppModel == nil || len(w.Applications) != 1 || !w.Applications[0].Full {
			return core.Quote{}, core.ErrDenied
		}
		return m.ApplicationQuote(x.Role)
	}
	r, ok := w.Routes[x.Role]
	if !ok || !r.Matches(os.Getenv(r.Secret)) {
		return core.Quote{}, core.ErrDenied
	}
	return r.Quote(), nil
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

func (g *Gateway) Dispatch(ctx context.Context, j core.Job, approve core.DispatchGate) core.Outcome {
	if approve == nil {
		return core.Outcome{Failure: "Dispatch authorization is required"}
	}
	w := g.Config.Workspace(j.Scope)
	quote, err := g.Price(j.Scope, j.Mission, j.Task)
	if err != nil || (j.Mission.Mode != core.Connected && j.Mission.Mode != core.Evaluation && j.Mission.LocalModel == "") || quote.Provider != j.Task.Provider || quote.MaxCost != j.Reservation {
		return core.Outcome{Failure: "Route or price changed"}
	}
	if j.Mission.ChoosingEvaluation() {
		if j.Mission.ChoosingOnAccount() {
			reader, ok := j.Mission.AccountReader(j.Task)
			if !ok {
				return core.Outcome{Failure: "The reader route changed"}
			}
			r := w.Routes[reader.Role]
			body, err := accountReading(j, r)
			if err != nil {
				return core.Outcome{Failure: "The evaluation menu exceeds the approved input envelope or changed."}
			}
			return readerResult(j, g.request(ctx, j, r, body, nil, approve))
		}
		return g.Device.perform(ctx, j, approve)
	}
	if j.Mission.Mode == core.Evaluation {
		return g.Evaluators[j.Scope].Run(ctx, j, approve)
	}
	if j.Task.Role == "tool" {
		program, ok := w.Tool(j.Task.Tool)
		if !ok {
			return core.Outcome{Failure: "Analysis program is no longer approved"}
		}
		return sandbox.Analyze(ctx, program, j, approve)
	}
	if j.Task.Role == "verifier" {
		if approve(nil) != nil {
			return core.Outcome{Failure: "Checker dispatch declined"}
		}
		if j.Mission.LocalModel != "" {
			profile := g.Device.checker
			if j.Mission.Checks != nil {
				profile.Snapshot = j.Mission.Snapshot
			}
			return g.Evaluators[j.Scope].Verify(ctx, profile, j)
		}
		if j.Snapshot.ID == fixture.Source().ID {
			return execution.VerifyFixture(j)
		}
		return g.Verifiers[j.Scope].Verify(ctx, *w.Sandbox, j)
	}
	if j.Mission.LocalModel != "" {
		return g.Device.perform(ctx, j, approve)
	}
	r := w.Routes[j.Task.Role]
	if j.Mission.ApplicationModel != nil {
		r = config.Route{Provider: "application", Model: j.Task.Role, MaxInput: 65536, MaxOutput: 4096}
	}
	var choices []statement
	var offered core.Action
	b, err := connectedWithPlan(j, w, r, &choices, &offered)
	if err != nil {
		return core.Outcome{Failure: "The objective and required inputs exceed the approved input envelope. Split the work or narrow the request."}
	}
	if j.Mission.ApplicationModel != nil {
		return resolveAssignment(g.applicationRequest(ctx, j, b, choices, approve), offered)
	}
	return resolveAssignment(g.request(ctx, j, r, b, choices, approve), offered)
}

func (g *Gateway) applicationRequest(ctx context.Context, j core.Job, body []byte, choices []statement, approve core.DispatchGate) core.Outcome {
	var frame struct {
		System    string `json:"instructions"`
		Input     string `json:"input"`
		MaxTokens int    `json:"max_output_tokens"`
	}
	if json.Unmarshal(body, &frame) != nil || frame.System == "" || frame.Input == "" || !approveBody(j, body, approve) {
		return core.Outcome{Failure: "Application model dispatch declined"}
	}
	turn := appmodel.ApplicationTurn{ID: j.Task.Attempt, Role: j.Task.Role, System: frame.System, Input: frame.Input, MaxTokens: frame.MaxTokens}
	result, err := g.AppModel.Invoke(ctx, j.Scope, j.Mission, turn)
	if err != nil {
		return core.Outcome{Failure: "The desktop application disconnected or timed out. Check the application before resuming."}
	}
	if result.Failed {
		return core.Outcome{Failure: "The application could not run the " + turn.Role + " model. Check the account and role settings."}
	}
	return interpretAction(core.Outcome{Reference: turn.ID}, result.Text, choices)
}

func (g *Gateway) request(ctx context.Context, j core.Job, r config.Route, b []byte, choices []statement, approve core.DispatchGate) core.Outcome {
	key := os.Getenv(r.Secret)
	if !r.Matches(key) {
		return core.Outcome{Failure: "The configured model credential changed"}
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
	setModelHeaders(req, r.Provider, key)
	cl := &http.Client{Transport: g.Transport, Timeout: 140 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if !approveBody(j, b, approve) {
		return core.Outcome{Failure: "Model dispatch declined"}
	}
	res, err := cl.Do(req)
	if err != nil {
		return core.Outcome{Uncertain: true}
	}
	defer res.Body.Close()
	if res.StatusCode == 429 {
		return limitResponse(r.Provider, res)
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
		return streamed(r, res.Body, choices...)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, (4<<20)+1))
	if err != nil || len(raw) > 4<<20 {
		return core.Outcome{Uncertain: true}
	}
	return interpret(r, raw, choices...)
}
func interpret(r config.Route, body []byte, choices ...statement) core.Outcome {
	var v reply
	if strictjson.Object(body) != nil || json.Unmarshal(body, &v) != nil {
		return core.Outcome{Uncertain: true}
	}
	return interpretReply(r, v, choices)
}
func interpretReply(r config.Route, v reply, choices []statement) core.Outcome {
	// Usage from a different model cannot be priced under this rate card.
	// An approved alias can name its exact expected receipt separately.
	if v.Model == "" || v.Model != expectedModel(r) || v.Usage == nil || v.Usage.Input == nil || v.Usage.Output == nil || !core.ValidID(v.ID) {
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
	o := core.Outcome{Reference: v.ID, Input: input, Output: output, Charge: r.Cost(input, output)}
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
	return interpretAction(o, text.String(), choices)
}

func interpretAction(o core.Outcome, text string, choices []statement) core.Outcome {
	if project.SafeText(text, 128<<10) {
		if a, ok := replaceStatement(text, choices); ok {
			o.Action = a
			return o
		}
		if strictjson.Decode(strings.NewReader(text), &o.Action, 128<<10) == nil && o.Action.Kind != "" {
			return o
		}
	}
	o.Failure = "Provider did not produce one valid action"
	o.Retryable = true
	return o
}

func expectedModel(r config.Route) string {
	if r.ReceiptModel != "" {
		return r.ReceiptModel
	}
	return r.Model
}

// Use the same credential type and API version for inference and the
// operator's optional model catalogue check.
func setModelHeaders(req *http.Request, provider, key string) {
	switch provider {
	case "openai":
		req.Header.Set("Authorization", "Bearer "+key)
	case "anthropic":
		req.Header.Set("x-api-key", key)
		req.Header.Set("anthropic-version", "2026-10-21")
	}
}
