package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/fixture"
	"github.com/eoisa/isa-harness/internal/observed"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/sandbox"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

// Device is an optional inference endpoint for the loopback demo. No TCP,
// environment proxy, credentials, redirects, provider tools, or cloud fallback.
type Device struct {
	checker config.Sandbox
	client  *http.Client
	slots   chan struct{}
}

func checkSocket(path string) error {
	bad := errors.New("the device socket needs a private directory owned by the current user")
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || !strings.HasSuffix(path, ".sock") {
		return bad
	}
	for _, p := range []string{filepath.Dir(path), path} {
		info, err := os.Lstat(p)
		if err != nil {
			return bad
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || int(st.Uid) != os.Getuid() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
			return bad
		}
		if p == path && info.Mode()&os.ModeSocket == 0 || p != path && !info.IsDir() {
			return bad
		}
	}
	return nil
}
func (d *Device) Binding() string {
	if d == nil {
		return ""
	}
	return core.DeviceBinding(d.checker.Digest)
}

func OpenDevice(ctx context.Context, socket, module string) (*Device, error) {
	if !filepath.IsAbs(module) {
		return nil, errors.New("set ISA_DEVICE_CHECKER to the compiled WASI checker")
	}
	f, err := os.Open(module)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 32<<20+1))
	if err != nil || len(b) > 32<<20 || !bytes.HasPrefix(b, []byte("\x00asm")) {
		return nil, errors.New("invalid WASI checker")
	}
	checker := config.Sandbox{TestProgress: true, Module: module, Snapshot: fixture.Source().ID, Digest: core.Digest(b)}
	if err := sandbox.Validate(checker); err != nil {
		return nil, err
	}
	if err := checkSocket(socket); err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 120 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			if err := checkSocket(socket); err != nil {
				return nil, err
			}
			return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "unix", socket)
		}, MaxConnsPerHost: 2, MaxIdleConnsPerHost: 2, DisableCompression: true}}
	d := &Device{checker: checker, client: client, slots: make(chan struct{}, 2)}
	deadline, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	var models struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := d.request(deadline, "/v1/models", nil, &models); err != nil || len(models.Data) != 1 || models.Data[0].ID != core.DeviceModel {
		d.Close()
		return nil, errors.New("the pinned local inference service is unavailable")
	}
	return d, nil
}

func (d *Device) Close() { d.client.CloseIdleConnections() }

func (d *Device) request(ctx context.Context, path string, body []byte, v any) error {
	method := "GET"
	if body != nil {
		method = "POST"
	}
	r, err := http.NewRequestWithContext(ctx, method, "http://localhost"+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/json")
	if body != nil {
		r.Header.Set("Accept", "text/event-stream")
	}
	res, err := d.client.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("local model status %d", res.StatusCode)
	}
	if stream, ok := v.(*deviceReply); ok {
		if !isStream(res.Header) {
			return errStream
		}
		return deviceStream(res.Body, stream)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 256<<10+1))
	if err != nil || len(raw) > 256<<10 || strictjson.Object(raw) != nil {
		return errors.New("invalid local model record")
	}
	return json.Unmarshal(raw, v)
}

type deviceChoice struct {
	Reason  string `json:"finish_reason"`
	Message struct {
		Content string `json:"content"`
	} `json:"message"`
}
type deviceUsage struct {
	Input  int `json:"prompt_tokens"`
	Output int `json:"completion_tokens"`
	Total  int `json:"total_tokens"`
}
type deviceReply struct {
	ID       string         `json:"id"`
	Model    string         `json:"model"`
	Choices  []deviceChoice `json:"choices"`
	Usage    deviceUsage    `json:"usage"`
	progress observed.Capture
}

func deviceStream(r io.Reader, result *deviceReply) error {
	var choice deviceChoice
	var text strings.Builder
	done, closed, receipt := false, false, false
	err := events(r, func(f frameEvent) error {
		if done || f.name != "" {
			return errStream
		}
		if string(f.data) == "[DONE]" {
			if !closed || !receipt {
				return errStream
			}
			done = true
			return nil
		}
		var part struct {
			Model   string `json:"model"`
			ID      string `json:"id"`
			Object  string `json:"object"`
			Choices []struct {
				Index  *int   `json:"index"`
				Finish string `json:"finish_reason"`
				Delta  struct {
					Role    string          `json:"role"`
					Content string          `json:"content"`
					Calls   json.RawMessage `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *deviceUsage `json:"usage"`
		}
		if strictjson.Object(f.data) != nil || json.Unmarshal(f.data, &part) != nil || part.Object != "chat.completion.chunk" || part.Model != core.DeviceModel ||
			!core.ValidID(part.ID) || result.ID != "" && result.ID != part.ID || receipt {
			return errStream
		}
		result.ID, result.Model = part.ID, part.Model
		if closed {
			if len(part.Choices) != 0 || part.Usage == nil || part.Usage.Total != part.Usage.Input+part.Usage.Output {
				return errStream
			}
			result.Usage = *part.Usage
			receipt = true
			return nil
		}
		if len(part.Choices) != 1 || part.Usage != nil {
			return errStream
		}
		c := part.Choices[0]
		if c.Index == nil || *c.Index != 0 || c.Delta.Role != "" && c.Delta.Role != "assistant" || c.Delta.Calls != nil || text.Len()+len(c.Delta.Content) > 32768 {
			return errStream
		}
		if c.Delta.Content != "" {
			result.progress.Output(f.at)
			text.WriteString(c.Delta.Content)
		}
		if c.Finish != "" {
			choice.Reason = c.Finish
			closed = true
		}
		return nil
	})
	if err != nil || !done {
		return errStream
	}
	choice.Message.Content = text.String()
	result.Choices = []deviceChoice{choice}
	return nil
}

func (d *Device) perform(ctx context.Context, j core.Job, approve core.DispatchGate) core.Outcome {
	if j.Mission.ChoosingEvaluation() && j.Mission.EvaluationChoice.Binding != d.Binding() {
		return core.Outcome{Failure: "Local evaluation lead changed"}
	}
	if !j.Mission.ChoosingEvaluation() && (j.Mission.Mode != core.Local || j.Mission.LocalModel != core.DeviceModel) || j.Mission.Publish ||
		j.Task.Provider != "local/"+core.DeviceModel || j.Reservation != 0 {
		return core.Outcome{Failure: "Local route was not authorized"}
	}
	select {
	case d.slots <- struct{}{}:
		defer func() { <-d.slots }()
	case <-ctx.Done():
		return core.Outcome{Failure: "Local inference interrupted"}
	}
	body, options, err := devicePrompt(j)
	if err != nil {
		return core.Outcome{Failure: "The on-device input is too large. Narrow the supplied snapshot."}
	}
	if !approveBody(j, body, approve) {
		return core.Outcome{Failure: "Local model dispatch declined"}
	}
	var result deviceReply
	if err = d.request(ctx, "/v1/chat/completions", body, &result); err != nil {
		return core.Outcome{Failure: "Local inference failed. Check the on-device runner.", Retryable: ctx.Err() == nil}
	}
	out := deviceResult(j, result, options)
	if out.Failure == "" {
		out.Stream = result.progress
		if j.Mission.Checks != nil && out.Action.Kind == "read" && j.Task.Role == "builder" {
			profile := d.checker
			profile.Snapshot = j.Mission.Snapshot
			out.Observation = sandbox.SampleFunction(ctx, profile, j, out.Action.Path)
		}
	}
	return out
}

type proposal struct {
	core.Action
	Measure     string `json:"measure,omitempty"`
	Option      int    `json:"option"`
	Line        int    `json:"line"`
	Replacement string `json:"replacement"`
}

func deviceResult(j core.Job, v deviceReply, options []schema) core.Outcome {
	if v.Model != core.DeviceModel || !core.ValidID(v.ID) || v.Usage.Input <= 0 || v.Usage.Input > 16384 ||
		v.Usage.Output <= 0 || v.Usage.Output > 1024 || v.Usage.Input+v.Usage.Output > 16384 {
		return core.Outcome{Failure: "Invalid local model receipt"}
	}
	out := core.Outcome{Input: v.Usage.Input, Output: v.Usage.Output, Reference: v.ID}
	invalid := func(reason string) core.Outcome {
		out.Failure = "The on-device model returned an invalid action. " + reason
		out.Retryable = true
		return out
	}
	if len(v.Choices) != 1 || v.Choices[0].Reason != "stop" {
		return invalid("Expected one complete response.")
	}
	text := v.Choices[0].Message.Content
	var p proposal
	if !project.SafeText(text, 32768) || strictjson.Decode(strings.NewReader(text), &p, 32768) != nil {
		return invalid("Expected one JSON action.")
	}
	if !allowedAction(options, text) {
		return invalid("The selected fields or values were outside the offered choices.")
	}
	if j.Mission.ChoosingEvaluation() {
		action, err := evaluationDecision(j, p)
		if err != nil {
			return invalid("Select one evaluation or decline.")
		}
		out.Action = action
		return out
	}
	if p.Measure != "" && p.Kind == "" && j.Task.Role == "lead" && j.Mission.Deliverable == "report" && j.Snapshot.ID == fixture.Source().ID {
		if p.Measure == "stop" {
			p.Action = core.Action{Kind: "block", Text: "The lead declined to recommend a check from the available observations."}
			p.Measure = ""
		} else {
			p.Kind = "deliver"
		}
	}
	if p.Measure != "" {
		if p.Kind != "deliver" || j.Task.Role != "lead" || j.Mission.Deliverable != "report" {
			return invalid("Only a report can recommend a check.")
		}
		out.Measure = p.Measure
		// The adapter and the transaction independently resolve the key.
		for _, option := range core.CheckOptions(j.Mission, j.Artifacts) {
			if option.Key == p.Measure {
				p.Action.Text = option.Title
				break
			}
		}
		if p.Action.Text == "" {
			return invalid("Unknown measurement.")
		}
	}
	if p.Kind == "post" && j.Task.FirstObservation(j.Mission) && (p.Intent != "finding" || len(j.Task.Reads) == 0) {
		return invalid("Inspect a source before sharing a finding.")
	}
	if p.Kind == "coordinate" {
		action, ok := handoffAction(j, p.Option, p.Text)
		if !ok {
			return invalid("Expected an offered team handoff.")
		}
		p.Action = action
	}
	var valid bool
	j, valid = builderView(j)
	if !valid {
		return invalid("No assigned file.")
	}
	if p.Kind == "try" {
		alternatives := repairOptions(j)
		if p.Option < 1 || p.Option > len(alternatives) {
			return invalid("Expected an offered repair.")
		}
		op := alternatives[p.Option-1]
		p.Kind, p.Path, p.Line, p.Replacement = "patch", j.Mission.Checks.Path, op.Line, op.Replacement
	}
	if p.Kind == "patch" {
		if !j.Task.Grant.Edit || p.Line < 1 || !project.Modifiable(p.Path) || !hasRead(j.Task, p.Path) {
			return invalid("The change requested an unread or protected file.")
		}
		lines := strings.SplitAfter(j.Snapshot.Files[p.Path], "\n")
		p.Replacement = strings.TrimRight(p.Replacement, "\r\n")
		if p.Line > len(lines) || strings.TrimSpace(lines[p.Line-1]) == "" || strings.ContainsAny(p.Replacement, "\r\n\u2028\u2029") {
			return invalid("Expected a single statement on an eligible line.")
		}
		before := lines[p.Line-1]
		after := p.Replacement
		if j.Mission.Checks != nil {
			after = styleFunctionLine(before, after)
		} else if after != "" && strings.HasSuffix(before, "\n") {
			after += "\n"
		}
		p.Action.Edits = []project.Edit{{Path: p.Path, Before: before, After: after}}
		p.Action.Path = ""
	}
	if p.Kind == "read" && j.Snapshot.ID == fixture.Source().ID {
		out.Observation = fixture.Observe(j.Snapshot, p.Path)
	}
	out.Action = p.Action
	return out
}

// Preserve the input's indentation and end of line before computing the
// candidate digest. Only restore quotes on an identical, simple return value.
// The checker always runs on exactly the bytes available for export.
var returnLiteral = regexp.MustCompile(`\breturn ("[A-Za-z0-9 ._-]+"|'[A-Za-z0-9 ._-]+');$`)

func styleFunctionLine(before, replacement string) string {
	text := strings.Trim(replacement, " \t")
	if text == "" {
		return ""
	}
	if !strings.Contains(text, ";") && project.LocalStatement(text+";") {
		text += ";"
	}
	left := returnLiteral.FindStringSubmatch(strings.TrimSpace(before))
	right := returnLiteral.FindStringSubmatch(text)
	if len(left) > 1 && len(right) > 1 && left[1][1:len(left[1])-1] == right[1][1:len(right[1])-1] {
		text = text[:len(text)-len(right[0])] + left[0]
	}
	indent := before[:len(before)-len(strings.TrimLeft(before, " \t"))]
	eol := ""
	if strings.HasSuffix(before, "\r\n") {
		eol = "\r\n"
	} else if strings.HasSuffix(before, "\n") {
		eol = "\n"
	}
	return indent + text + eol
}
