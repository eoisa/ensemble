package providers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
)

const responsesStream = `event: response.created
data: {"type":"response.created","sequence_number":0,"response":{"id":"resp_123","model":"demo-open","status":"in_progress"}}

event: response.output_text.delta
data: {"type":"response.output_text.delta","sequence_number":1,"delta":"{\"kind\":\"note\","}

event: response.output_text.delta
data: {"type":"response.output_text.delta","sequence_number":2,"delta":"\"text\":\"progress\"}"}

event: response.output_text.done
data: {"type":"response.output_text.done","sequence_number":3,"text":"{\"kind\":\"note\",\"text\":\"progress\"}"}

event: response.completed
data: {"type":"response.completed","sequence_number":4,"response":{"id":"resp_123","model":"demo-open","status":"completed","usage":{"input_tokens":100,"output_tokens":40},"output":[{"type":"message","content":[{"type":"output_text","text":"{\"kind\":\"note\",\"text\":\"progress\"}"}]}]}}

`

const messagesStream = `event: message_start
data: {"type":"message_start","message":{"id":"msg_abc","type":"message","role":"assistant","model":"demo-sonnet","stop_reason":null,"content":[],"usage":{"input_tokens":90,"cache_read_input_tokens":10,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: ping
data: {"type":"ping"}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"{\"kind\":\"note\","}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"\"text\":\"progress\"}"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":40}}

event: message_stop
data: {"type":"message_stop"}

`

func TestHostedStreams(t *testing.T) {
	for _, test := range []struct{ role, raw string }{{"lead", responsesStream}, {"reviewer", messagesStream}} {
		t.Run(test.role, func(t *testing.T) {
			cfg := configs(t)
			w := cfg.Workspaces[0]
			route := w.Routes[test.role]
			before := w.Binding()
			route.Stream = true
			w.Routes[test.role] = route
			if before == w.Binding() {
				t.Fatal("unbound routing option")
			}
			task := core.Task{Role: test.role}
			m := core.Mission{Mode: core.Connected, Binding: w.Binding(), Goal: "Inspect"}
			g := Gateway{Config: cfg}
			quote, err := g.Price(w.Scope, m, task)
			if err != nil {
				t.Fatal(err)
			}
			task.Provider = quote.Provider
			j := core.Job{Scope: w.Scope, Mission: m, Task: task, Reservation: quote.MaxCost}
			media := "text/event-stream; charset=utf-8"
			calls := 0
			g.Transport = roundtrip(func(req *http.Request) (*http.Response, error) {
				calls++
				raw, err := io.ReadAll(req.Body)
				var body map[string]any
				if err != nil || json.Unmarshal(raw, &body) != nil || body["stream"] != true || len(raw)+framingAllowance > route.MaxInput || req.Header.Get("Accept") != "text/event-stream" {
					t.Fatal("bad provider request", err)
				}
				res := response(test.raw, 200)
				res.Header.Set("Content-Type", media)
				return res, nil
			})
			o := g.Dispatch(t.Context(), j, admitFixture)
			if o.Uncertain || o.Failure != "" || o.Input != 100 || o.Output != 40 || o.Charge != 600 || o.Action.Kind != "note" || o.Action.Text != "progress" || o.Stream.Empty() {
				t.Fatal(o)
			}
			media = "application/json"
			if !g.Dispatch(t.Context(), j, admitFixture).Uncertain || calls != 2 {
				t.Fatal("unexpected media type trusted or retried")
			}
			for _, bad := range []string{"", test.raw[:len(test.raw)-1], test.raw + test.raw, strings.Replace(test.raw, `"output_tokens":40`, `"output_tokens":99999`, 1), strings.Replace(test.raw, `"output_tokens":40`, `"output_tokens":40,"output_tokens":40`, 1)} {
				if r := streamed(route, strings.NewReader(bad)); !r.Uncertain || r.Action.Kind != "" || !r.Stream.Empty() {
					t.Fatal("ambiguous request settled")
				}
			}
		})
	}
}

func TestResponsesReceipts(t *testing.T) {
	route := configs(t).Workspaces[0].Routes["lead"]
	for index, bad := range []string{
		strings.Replace(responsesStream, "resp_123", "resp_wrong", 1),
		strings.Replace(responsesStream, "demo-open", "another", 1),
		strings.Replace(responsesStream, "progress", "different", 1),
		strings.Replace(responsesStream, `\"progress\"`, `\"other\"`, 1),
		strings.Replace(responsesStream, `"sequence_number":2`, `"sequence_number":1`, 1),
		strings.Replace(responsesStream, "event: response.completed", "event: response.failed", 1),
		strings.Replace(responsesStream, `"output_tokens":40`, `"omitted":40`, 1),
		strings.Split(responsesStream, "event: response.completed")[0],
	} {
		if !streamed(route, strings.NewReader(bad)).Uncertain {
			t.Fatal("untrusted response", index)
		}
	}
	partial := strings.ReplaceAll(responsesStream, "completed", "incomplete")
	r := streamed(route, strings.NewReader(partial))
	if r.Uncertain || r.Charge != 600 || r.Failure == "" || r.Action.Kind != "" || !r.Stream.Empty() {
		t.Fatal("dropped bill for incomplete result")
	}
}

func TestMessagesReceipts(t *testing.T) {
	route := configs(t).Workspaces[0].Routes["reviewer"]
	for _, bad := range []string{
		strings.Replace(messagesStream, `"index":0`, `"index":1`, 1),
		strings.Replace(messagesStream, `"role":"assistant"`, `"role":"user"`, 1),
		strings.Replace(messagesStream, "text_delta", "input_json_delta", 1),
		strings.Replace(messagesStream, `"output_tokens":40`, `"output_tokens":0`, 1),
		strings.Replace(messagesStream, `"output_tokens":40`, `"input_tokens":123,"output_tokens":40`, 1),
		strings.Replace(messagesStream, `"output_tokens":40`, `"cache_creation_input_tokens":1,"output_tokens":40`, 1),
		strings.Split(messagesStream, "event: message_stop")[0],
		strings.Replace(messagesStream, "event: ping", "event: error", 1),
	} {
		if !streamed(route, strings.NewReader(bad)).Uncertain {
			t.Fatal("untrusted message")
		}
	}
	partial := strings.Replace(messagesStream, "end_turn", "max_tokens", 1)
	r := streamed(route, strings.NewReader(partial))
	if r.Uncertain || r.Charge != 600 || r.Failure == "" || r.Action.Kind != "" || !r.Stream.Empty() {
		t.Fatal("dropped bill for incomplete result")
	}
}

// Synthetic arrivals exercise the adapters and database authorization together.
// These fixtures are never used by the local runner or capacity demonstration.
func scriptedStream(claude bool, reply map[string]any, action string) *http.Response {
	const bridge = "%%"
	var raw strings.Builder
	write := func(kind string, object map[string]any) {
		object["type"] = kind
		b, _ := json.Marshal(object)
		fmt.Fprintf(&raw, "event: %s\ndata: %s\n\n", kind, b)
	}
	if claude {
		write("message_start", map[string]any{"message": map[string]any{"id": reply["id"], "role": "assistant", "model": "demo-sonnet", "usage": map[string]int{"input_tokens": 1000, "output_tokens": 1}}})
		write("content_block_start", map[string]any{"index": 0, "content_block": block{Type: "text"}})
		for i, s := range []string{action[:4], action[4:]} {
			if i == 1 {
				raw.WriteString(bridge)
			}
			write("content_block_delta", map[string]any{"index": 0, "delta": block{Type: "text_delta", Text: s}})
		}
		write("content_block_stop", map[string]any{"index": 0})
		write("message_delta", map[string]any{"delta": map[string]string{"stop_reason": "end_turn"}, "usage": reply["usage"]})
		write("message_stop", map[string]any{})
	} else {
		reply["model"] = "demo-open"
		write("response.created", map[string]any{"sequence_number": 0, "response": map[string]string{"id": reply["id"].(string), "model": "demo-open", "status": "in_progress"}})
		write("response.output_text.delta", map[string]any{"sequence_number": 1, "delta": action[:4]})
		raw.WriteString(bridge)
		write("response.output_text.delta", map[string]any{"sequence_number": 2, "delta": action[4:]})
		write("response.completed", map[string]any{"sequence_number": 3, "response": reply})
	}
	first, last, _ := strings.Cut(raw.String(), bridge)
	r, w := io.Pipe()
	go func() {
		defer w.Close()
		if _, err := io.WriteString(w, first); err != nil {
			return
		}
		time.Sleep(40 * time.Millisecond)
		_, _ = io.WriteString(w, last)
	}()
	res := response("", 200)
	res.Body = r
	res.Header.Set("Content-Type", "text/event-stream")
	return res
}
