package providers

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/fixture"
)

// Derive the manifest from the final bytes about to go to the transport.
// Reading the data after size limits and prioritization avoids crediting
// truncated or omitted posts. Only the structured forum list counts.
func approveBody(j core.Job, body []byte, approve core.DispatchGate) bool {
	if approve == nil || len(body) == 0 || len(body) > 2000000 {
		return false
	}
	var frame struct {
		Model    string `json:"model"`
		Input    string `json:"input"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if json.Unmarshal(body, &frame) != nil {
		return false
	}
	provider, model, ok := strings.Cut(j.Task.Provider, "/")
	if !ok || model == "" || model != frame.Model {
		return false
	}
	input := frame.Input
	switch provider {
	case "openai", "application":
		if len(frame.Messages) != 0 {
			return false
		}
	case "anthropic", "local":
		first := 0
		if provider == "local" {
			first = 1
		}
		if input != "" || len(frame.Messages) != first+1 || frame.Messages[first].Role != "user" {
			return false
		}
		input = frame.Messages[first].Content
	default:
		return false
	}
	var payload struct {
		Options []trial `json:"repairOptions"`
		Repair  *struct {
			Line      int    `json:"line"`
			Statement string `json:"statement"`
		} `json:"repairOption"`
		Analysis     []core.ToolFact   `json:"analysis"`
		Team         []evidenceEntry   `json:"teamEvidence"`
		Verified     []evidenceEntry   `json:"verifiedMeasurements"`
		Evidence     []evidenceEntry   `json:"evidence"`
		History      []string          `json:"history"`
		Observations []json.RawMessage `json:"observations"`
		Forum        []struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		} `json:"forum"`
	}
	if json.Unmarshal([]byte(input), &payload) != nil || len(payload.Forum) > 32 {
		return false
	}
	r := core.ModelRequest{Digest: core.Digest(body), Bytes: len(body), Forum: []core.PostRange{}, Files: fileRanges(j, payload.History, payload.Observations)}
	r.Measurements = measurementInputs(j, payload.Evidence, payload.History)
	if provider == "local" {
		if payload.Repair != nil {
			if len(payload.Options) > 0 {
				return false
			}
			payload.Options = []trial{{Option: 1, Line: payload.Repair.Line, Replacement: payload.Repair.Statement}}
		}
		for i, option := range payload.Options {
			target, ok := j.Mission.BuilderCheck(j.Task)
			if !ok || option.Option != i+1 {
				return false
			}
			r.Repairs = append(r.Repairs, core.RepairInput{Path: target.Path, Line: option.Line, Bytes: len(option.Replacement), Digest: core.Digest([]byte(option.Replacement))})
		}
		for _, entry := range append(payload.Team, payload.Verified...) {
			if entry.Kind != "baseline" {
				continue
			}
			if part, ok := j.ObservationIn(entry.Title, entry.Body); ok {
				r.Observations = append(r.Observations, part)
			} else if part, ok := j.DeviceMeasurementIn(entry.Title, entry.Body); ok {
				r.Measurements = append(r.Measurements, part)
			}
		}
		// The sealed diagnostic selector uses a positional pair, not
		// labeled team entries. Only recognize its exact final envelope.
		if j.Mission.Deliverable == "report" && j.Mission.Snapshot == fixture.Source().ID && len(payload.Observations) == 2 {
			expect, _, err := measurementPrompt(j.Mission.Goal, j.Artifacts, core.CheckOptions(j.Mission, j.Artifacts))
			if err == nil && bytes.Equal(body, expect) {
				for i, path := range []string{"events.csv", fixture.File} {
					var text string
					if json.Unmarshal(payload.Observations[i], &text) != nil {
						return false
					}
					part, ok := j.ObservationIn("Measured baseline · "+path, text)
					if !ok {
						return false
					}
					r.Observations = append(r.Observations, part)
				}
			}
		}
	}
	for _, fact := range payload.Analysis {
		r.Tools = append(r.Tools, fact.Receipt())
	}
	if len(payload.Forum) > 0 {
		if !j.Task.Grant.Forum || j.Task.Role == "reviewer" || j.Task.Role == "verifier" {
			return false
		}
		supplied := map[string]string{}
		for _, p := range j.Posts {
			if !p.Held {
				supplied[p.ID] = p.Text
			}
		}
		for _, part := range payload.Forum {
			original, ok := supplied[part.ID]
			if !ok || part.Text == "" {
				return false
			}
			delete(supplied, part.ID)
			prefix := part.Text
			if original != prefix {
				var cut bool
				prefix, cut = strings.CutSuffix(prefix, excerptSuffix)
				if !cut || prefix == "" || len(prefix) >= len(original) || !strings.HasPrefix(original, prefix) {
					return false
				}
			}
			r.Forum = append(r.Forum, core.PostRange{ID: part.ID, Bytes: len(prefix), Total: len(original)})
		}
	}
	return approve(&r) == nil
}
