package providers

import (
	"encoding/json"
	"io"
	"strings"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/observed"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

// A text delta can be evidence of progress. It is never a tool call. No
// action is decoded until a unique terminal receipt with usage arrives.
func streamed(r config.Route, body io.Reader, choices ...statement) core.Outcome {
	var stream remoteStream
	parse := stream.responses
	if r.Provider == "anthropic" {
		parse = stream.messages
	}
	if err := events(body, parse); err != nil || !stream.complete {
		return core.Outcome{Uncertain: true}
	}
	out := interpretReply(r, stream.reply, choices)
	if !out.Uncertain && out.Failure == "" {
		out.Stream = stream.observed
	}
	return out
}

type remoteStream struct {
	started, complete, done bool
	reply                   reply
	text                    strings.Builder
	observed                observed.Capture
	// Responses uses an ordered event sequence. Messages uses one open
	// content block at a time, followed by cumulative usage.
	sequence int
	block    string
	next     int
	final    bool
}

func (s *remoteStream) write(f frameEvent, v string) error {
	if v == "" {
		return nil
	}
	if s.text.Len()+len(v) > 128<<10 {
		return errStream
	}
	s.observed.Output(f.at)
	s.text.WriteString(v)
	return nil
}

func (s *remoteStream) responses(f frameEvent) error {
	if s.done {
		return errStream
	}
	if string(f.data) == "[DONE]" && s.complete {
		s.done = true
		return nil
	}
	if s.complete {
		return errStream
	}
	var event struct {
		Type     string          `json:"type"`
		Number   *int            `json:"sequence_number"`
		Response *reply          `json:"response"`
		Delta    json.RawMessage `json:"delta"`
	}
	if strictjson.Object(f.data) != nil || json.Unmarshal(f.data, &event) != nil ||
		f.name != "" && event.Type != f.name || event.Number == nil || *event.Number < 0 || s.started && *event.Number <= s.sequence {
		return errStream
	}
	s.sequence = *event.Number
	if event.Response != nil && s.started && (event.Response.ID != s.reply.ID || event.Response.Model != s.reply.Model) {
		return errStream
	}
	if !s.started && event.Type != "response.created" {
		return errStream
	}
	switch event.Type {
	case "response.created":
		if s.started || event.Response == nil || !core.ValidID(event.Response.ID) || event.Response.Model == "" || (event.Response.Status != "in_progress" && event.Response.Status != "queued") {
			return errStream
		}
		s.started = true
		s.reply = *event.Response
	case "response.output_text.delta":
		var delta string
		if len(event.Delta) == 0 || event.Delta[0] != '"' || json.Unmarshal(event.Delta, &delta) != nil {
			return errStream
		}
		return s.write(f, delta)
	case "response.completed", "response.failed", "response.incomplete":
		v := event.Response
		if v == nil || event.Type != "response."+v.Status {
			return errStream
		}
		if v.Status == "completed" {
			var final strings.Builder
			for _, msg := range v.Output {
				if msg.Type != "message" {
					continue
				}
				for _, p := range msg.Content {
					if p.Type == "output_text" {
						final.WriteString(p.Text)
					}
				}
			}
			if final.String() != s.text.String() {
				return errStream
			}
		}
		s.reply = *v
		s.complete = true
	case "response.in_progress", "response.queued", "response.output_item.added", "response.output_item.done",
		"response.content_part.added", "response.content_part.done", "response.output_text.done", "response.output_text.annotation.added",
		"response.refusal.delta", "response.refusal.done", "response.reasoning_summary_part.added", "response.reasoning_summary_part.done",
		"response.reasoning_summary_text.delta", "response.reasoning_summary_text.done", "response.reasoning_text.delta", "response.reasoning_text.done":
		// Metadata, reasoning and refusal frames confer no output credit.
	default:
		return errStream
	}
	return nil
}

func (s *remoteStream) messages(f frameEvent) error {
	var event struct {
		Type    string `json:"type"`
		Index   *int   `json:"index"`
		Message *reply `json:"message"`
		Block   block  `json:"content_block"`
		Delta   struct {
			Type string `json:"type"`
			Text string `json:"text"`
			Stop string `json:"stop_reason"`
		} `json:"delta"`
		Usage *usage `json:"usage"`
	}
	if s.complete || strictjson.Object(f.data) != nil || json.Unmarshal(f.data, &event) != nil || f.name != event.Type {
		return errStream
	}
	if event.Type == "ping" {
		return nil
	}
	if !s.started && event.Type != "message_start" || s.final && event.Type != "message_stop" {
		return errStream
	}
	indexOK := event.Index != nil && *event.Index == s.next
	switch event.Type {
	case "message_start":
		v := event.Message
		if s.started || v == nil || !core.ValidID(v.ID) || v.Role != "assistant" || v.Model == "" || len(v.Content) > 0 || v.Stop != "" ||
			v.Usage == nil || v.Usage.Input == nil || v.Usage.Output == nil || *v.Usage.Input < 0 || *v.Usage.Output < 0 {
			return errStream
		}
		s.reply = *v
		s.started = true
	case "content_block_start":
		if !indexOK || s.block != "" || event.Block.Text != "" {
			return errStream
		}
		switch event.Block.Type {
		case "text", "thinking", "redacted_thinking":
			s.block = event.Block.Type
		default:
			return errStream
		}
	case "content_block_delta":
		if !indexOK {
			return errStream
		}
		if s.block == "thinking" && (event.Delta.Type == "thinking_delta" || event.Delta.Type == "signature_delta") {
			return nil
		}
		if s.block != "text" || event.Delta.Type != "text_delta" {
			return errStream
		}
		return s.write(f, event.Delta.Text)
	case "content_block_stop":
		if !indexOK || s.block == "" {
			return errStream
		}
		s.next++
		s.block = ""
	case "message_delta":
		if s.block != "" || event.Usage == nil || event.Usage.Output == nil {
			return errStream
		}
		// The final output count is cumulative. Do not bill the initial
		// partial count twice or silently accept a changed cache tariff.
		u, prior := event.Usage, s.reply.Usage
		if *u.Output < *prior.Output || u.Input != nil && *u.Input != *prior.Input || u.Created != 0 || u.Cached != 0 && u.Cached != prior.Cached {
			return errStream
		}
		prior.Output = u.Output
		if event.Delta.Stop != "" {
			s.reply.Stop = event.Delta.Stop
			s.final = true
		}
	case "message_stop":
		if !s.final || s.block != "" {
			return errStream
		}
		s.complete = true
		s.reply.Content = []block{{Type: "text", Text: s.text.String()}}
	default:
		return errStream
	}
	return nil
}
