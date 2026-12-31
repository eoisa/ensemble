package providers

import (
	"fmt"
	"slices"

	"github.com/eoisa/isa-harness/internal/core"
)

type evidenceEntry struct {
	Title string `json:"title"`
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Body  string `json:"body"`
}

// Inspect the structured payload after context limits have been applied.
// Prefer the dedicated table over a second copy in read history.
func measurementInputs(j core.Job, evidence []evidenceEntry, history []string) []core.MeasurementInput {
	if j.Mission.Mode != core.Connected {
		return nil
	}
	out := []core.MeasurementInput{}
	for _, a := range j.Artifacts {
		if a.Baseline == nil {
			continue
		}
		match := func() (core.MeasurementInput, bool) {
			for _, record := range evidence {
				if record.ID == a.ID && record.Kind == "baseline" {
					if part, ok := a.MeasurementIn(record.Body); ok {
						return part, true
					}
				}
			}
			for _, r := range j.Task.Reads {
				if r.Kind != "evidence" || r.Artifact != a.ID || r.Offset != 0 || r.Size != len(a.Body) || r.Bytes != r.Size || r.Body != a.Body {
					continue
				}
				header := fmt.Sprintf("evidence %s · byte 0 of %d · end", a.ID, r.Size)
				if !slices.Contains(history, header+"\n"+a.Body) {
					continue
				}
				if part, ok := a.MeasurementIn(r.Body); ok {
					part.Turn = r.Turn
					return part, true
				}
			}
			return core.MeasurementInput{}, false
		}
		if part, ok := match(); ok {
			out = append(out, part)
		}
	}
	return out
}
