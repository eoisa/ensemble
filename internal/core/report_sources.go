package core

import (
	"fmt"
	"slices"
	"strings"
)

// MeasurementInput commits to the whole table in a provider
// request. Turn is nonzero only for an explicit, complete evidence read.
type MeasurementInput struct {
	Artifact string `json:"artifact"`
	Turn     int    `json:"turn,omitempty"`
	Ranked   bool   `json:"ranked,omitempty"`
	Bytes    int    `json:"bytes"`
	Digest   string `json:"digest"`
}

// MeasurementIn matches only a system-created table. An ID, a truncated
// ranking, an observation or a peer's transcription do not match.
func (a Artifact) MeasurementIn(body string) (MeasurementInput, bool) {
	ranked := a.RankedMeasurement()
	if a.ID == "" || ranked == a.Body || (body != a.Body && body != ranked) {
		return MeasurementInput{}, false
	}
	return MeasurementInput{Artifact: a.ID, Ranked: body == ranked, Bytes: len(body), Digest: Digest([]byte(body))}, true
}

func (r ModelRequest) validMeasurements(j Job, in Exposure) (int, bool) {
	if len(r.Measurements) > 4 || len(r.Measurements) > len(in.Artifacts) {
		return 0, false
	}
	seen := map[string]bool{}
	total := 0
	for _, part := range r.Measurements {
		if !j.Task.Grant.Read || j.Task.Role == "reviewer" || seen[part.Artifact] || !slices.Contains(in.Artifacts, part.Artifact) {
			return 0, false
		}
		seen[part.Artifact] = true
		i := slices.IndexFunc(j.Artifacts, func(a Artifact) bool { return a.ID == part.Artifact })
		if i < 0 {
			return 0, false
		}
		a := j.Artifacts[i]
		if a.Mission != j.Mission.ID || a.Revision != j.Mission.Revision {
			return 0, false
		}
		body := a.Body
		if part.Ranked {
			body = a.RankedMeasurement()
		}
		expected, ok := a.MeasurementIn(body)
		if j.Mission.Mode == Local && part.Turn == 0 {
			expected, ok = j.DeviceMeasurementIn(a.Title, body)
		} else if j.Mission.Mode != Connected {
			return 0, false
		}
		if !ok {
			return 0, false
		}
		if part.Turn != 0 {
			if part.Ranked || part.Turn < 1 || part.Turn > j.Task.Turn || !slices.ContainsFunc(in.Reads, func(v ReadReceipt) bool {
				return v.Turn == part.Turn && v.Kind == "evidence" && v.Artifact == a.ID && v.Offset == 0 && v.Size == part.Bytes && v.Bytes == part.Bytes && v.Digest == part.Digest
			}) {
				return 0, false
			}
			expected.Turn = part.Turn
		}
		if expected != part {
			return 0, false
		}
		total += part.Bytes
	}
	return total, true
}

// Use only the final, authorized request as the evidence boundary. The
// lead's text remains an interpretation even when it quotes a real table.
func (t *Tx) connectedReport(m Mission, x Task, answer string) (string, []string, error) {
	var request ModelRequest
	if !t.get("model_requests", x.Attempt, &request) {
		// Unbound control tests also support synthetic jobs without a provider.
		if t.binding == "" {
			return answer, nil, t.failure
		}
		return "", nil, ErrDenied
	}
	var in Exposure
	if !t.get("exposures", x.Attempt, &in) || in.Mission != m.ID || in.Revision != m.Revision || in.Task != x.ID || in.Attempt != x.Attempt {
		return "", nil, ErrDenied
	}
	var lines, refs []string
	for _, part := range request.Measurements {
		var a Artifact
		if !slices.Contains(in.Artifacts, part.Artifact) || !t.get("artifacts", part.Artifact, &a) || a.Mission != m.ID || a.Revision != m.Revision {
			return "", nil, ErrDenied
		}
		if len(lines) == 0 {
			lines = append(lines, "Measured on workspace data")
		}
		lines = append(lines, a.RankedMeasurement())
		refs = append(refs, part.Artifact)
	}
	lines, refs, err := t.reportSources(m, request, in, lines, refs)
	if err != nil {
		return "", nil, err
	}
	if len(lines) == 0 {
		return "", nil, invalid("the final report needs a complete workspace measurement or source excerpt in your request. Read a relevant file before delivering")
	}
	lines = append(lines, "", "Model interpretation · verify before relying on it", answer)
	return strings.Join(lines, "\n"), refs, t.failure
}

// A source read is distinct from a complete table. Show exactly which
// bytes reached this turn and which registered tools contributed results.
func (t *Tx) reportSources(m Mission, request ModelRequest, in Exposure, lines, refs []string) ([]string, []string, error) {
	lines, refs, err := t.appendTools(m, request, in, lines, refs)
	if err != nil {
		return nil, nil, err
	}
	if len(request.Files) > 0 {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, "Source in the lead’s final request · zero-based byte ranges")
		for _, part := range request.Files {
			k := slices.IndexFunc(in.Reads, func(r ReadReceipt) bool { return r.Kind == "read" && r.Turn == part.Turn })
			if k < 0 {
				return nil, nil, ErrDenied
			}
			r := in.Reads[k]
			lines = append(lines, fmt.Sprintf("%s · %d–%d of %d bytes", r.Path, r.Offset, r.Offset+part.Bytes-1, r.Size))
		}
	}
	return lines, refs, t.failure
}
