package core

import (
	"slices"

	"github.com/eoisa/isa-harness/internal/fixture"
)

// ObservationInput identifies a complete local observation in a model request.
// Counts refer to the unescaped UTF-8 body, excluding the title. Device
// prompts can omit earlier evidence, trim bodies or deduplicate by title.
type ObservationInput struct {
	Artifact string `json:"artifact"`
	Bytes    int    `json:"bytes"`
	Digest   string `json:"digest"`
}

// deviceBaseline matches only the first available record for this title,
// mirroring the device adapter's deterministic de-duplication. Never use
// a free-form finding, comment, history line or truncated preview.
func (j Job) deviceBaseline(title string) (Artifact, bool) {
	if j.Mission.Mode != Local || j.Mission.LocalModel != DeviceModel || j.Task.Role != "lead" || j.Task.Parent != "" ||
		!j.Task.Grant.Read || title == "" {
		return Artifact{}, false
	}
	i := slices.IndexFunc(j.Artifacts, func(a Artifact) bool { return a.Kind == "baseline" && a.Title == title })
	if i < 0 {
		return Artifact{}, false
	}
	a := j.Artifacts[i]
	return a, a.ID != "" && a.Mission == j.Mission.ID && a.Revision == j.Mission.Revision && a.Tool == nil
}

// DeviceMeasurementIn matches a structured table in a device request.
// Unlike connected requests, these identify observations by title.
func (j Job) DeviceMeasurementIn(title, body string) (MeasurementInput, bool) {
	a, ok := j.deviceBaseline(title)
	if !ok {
		return MeasurementInput{}, false
	}
	return a.MeasurementIn(body)
}

func (j Job) ObservationIn(title, body string) (ObservationInput, bool) {
	a, ok := j.deviceBaseline(title)
	if !ok || body == "" || a.Body != body || a.Baseline != nil || len(a.Paths) != 1 || a.Task == "" || a.Author == "" {
		return ObservationInput{}, false
	}
	path := a.Paths[0]
	if j.Mission.Checks != nil {
		// Arbitrary code output stays a sample. It has no status as
		// protected evidence and its text remains untrusted.
		if title != "Sample outputs · "+path {
			return ObservationInput{}, false
		}
	} else if title != "Measured baseline · "+path || fixture.Observe(j.Snapshot, path) != body {
		return ObservationInput{}, false
	}
	return ObservationInput{Artifact: a.ID, Bytes: len(body), Digest: Digest([]byte(body))}, true
}

func (r ModelRequest) validObservations(j Job, in Exposure) (int, bool) {
	if len(r.Observations) > 16 || len(r.Observations) > len(in.Artifacts) {
		return 0, false
	}
	seen := map[string]bool{}
	total := 0
	for _, part := range r.Observations {
		if seen[part.Artifact] || !slices.Contains(in.Artifacts, part.Artifact) {
			return 0, false
		}
		seen[part.Artifact] = true
		i := slices.IndexFunc(j.Artifacts, func(a Artifact) bool { return a.ID == part.Artifact })
		if i < 0 {
			return 0, false
		}
		a := j.Artifacts[i]
		actual, ok := j.ObservationIn(a.Title, a.Body)
		if !ok || actual != part {
			return 0, false
		}
		total += part.Bytes
	}
	return total, true
}

// Only the server attaches source references. An agent's explanation is
// never parsed for an artifact ID. Resolve the saved request and exposure
// together and verify each immutable source still belongs to this revision.
func (t *Tx) assumptionSources(m Mission, x Task) []string {
	if x.Attempt == "" || x.Role != "lead" || x.Parent != "" || m.Withheld >= m.Revision {
		return nil
	}
	var request ModelRequest
	if !t.get("model_requests", x.Attempt, &request) {
		return nil
	}
	var in Exposure
	if !t.get("exposures", x.Attempt, &in) || in.Mission != m.ID || in.Revision != m.Revision ||
		in.Task != x.ID || in.Attempt != x.Attempt || in.Provider != x.Provider {
		return nil
	}
	return t.requestSources(m, in, request)
}

func (t *Tx) requestSources(m Mission, in Exposure, request ModelRequest) []string {
	var refs []string
	resolve := func(id string) (Artifact, bool) {
		var a Artifact
		ok := slices.Contains(in.Artifacts, id) && t.get("artifacts", id, &a) && a.ID == id && a.Kind == "baseline" && a.Mission == m.ID && a.Revision == m.Revision
		return a, ok
	}
	if m.Mode == Connected || m.Mode == Local && m.LocalModel == DeviceModel {
		for _, part := range request.Measurements {
			a, ok := resolve(part.Artifact)
			if !ok {
				return nil
			}
			text := a.Body
			if part.Ranked {
				text = a.RankedMeasurement()
			}
			item, ok := a.MeasurementIn(text)
			item.Turn = part.Turn
			if !ok || item != part {
				return nil
			}
			refs = append(refs, part.Artifact)
		}
	}
	if m.Mode == Local && m.LocalModel == DeviceModel {
		for _, part := range request.Observations {
			a, ok := resolve(part.Artifact)
			if !ok || part.Bytes != len(a.Body) || part.Digest != Digest([]byte(a.Body)) {
				return nil
			}
			refs = append(refs, a.ID)
		}
	}
	return refs
}

func observationNote(m Mission) string {
	switch {
	case m.Mode == Local && m.Snapshot == fixture.Source().ID:
		return "The sign-in cases check which workspace opens. Activation measures who opened a first project within 24 hours. Passing the route checks cannot establish an activation gain."
	case m.Mode == Local && m.Checks != nil:
		return "These samples show program output. Only an independent check can establish whether a patch meets the protected examples."
	default:
		return "These workspace measurements describe the supplied groups. A difference alone cannot establish cause."
	}
}
