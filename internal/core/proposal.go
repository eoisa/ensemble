package core

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/eoisa/ensemble/internal/fixture"
)

// ProposedCheck describes a future measurement. Only the key can be selected
// by the model. The definitions come from the supplied data or checker.
// A selection grants no authority to run an experiment or change product data.
type ProposedCheck struct {
	Title           string `json:"title"`
	Basis           string `json:"basis"`
	Key             string `json:"key"`
	PopulationFixed bool   `json:"populationFixed,omitempty"`
	Population      string `json:"population"`
	Success         string `json:"success"`
	Comparison      string `json:"comparison"`
	Uncertainty     string `json:"uncertainty"`
}

// CheckOptions uses source-specific definitions only when the corresponding
// measurement is present. In particular, a table of activation counts cannot
// imply the existence of redirect events in that table.
func CheckOptions(m Mission, observations []Artifact) []ProposedCheck {
	if m.Mode != Local || m.LocalModel != DeviceModel || m.Deliverable != "report" {
		return nil
	}
	var options []ProposedCheck
	var tables []ProposedCheck
	seen := map[string]bool{}
	for _, a := range observations {
		if a.Kind != "baseline" || seen[a.Title] {
			continue
		}
		seen[a.Title] = true
		if m.Snapshot == fixture.Source().ID {
			switch a.Title {
			case "Measured baseline · events.csv":
				options = append(options, ProposedCheck{
					Key: "activation", Title: "Track first-project activation for invited signups", Basis: a.ID,
					Population:  "All invited signups in a new observation period, allowing each signup a full 24 hours.",
					Success:     "The signup opens a first project within 24 hours.",
					Comparison:  "Compare equivalent invitation cohorts before and after the change. Track direct signups over both periods as a separate reference.",
					Uncertainty: "Changes in the mix of users or other product changes could affect activation. Group differences alone cannot identify a cause.",
				}, ProposedCheck{
					Key: "experiment", Title: "Test one proposed change in a controlled comparison", Basis: a.ID,
					Population:  "All eligible invited signups randomly assigned to a control or one reversible variant, including those who never open a project.",
					Success:     "The signup opens a first project within 24 hours.",
					Comparison:  "Vary one proposed feature. Compare the rate per assigned signup in each arm. Keep routing, authorization and consent rules the same in both arms.",
					Uncertainty: "The supplied cohorts were grouped by signup route. They cannot establish the effect of an untested feature.",
				})
			case "Measured baseline · " + fixture.File:
				options = append(options, ProposedCheck{
					Key: "destination", Title: "Check that invited users reach the right workspace after sign-in", Basis: a.ID,
					Population:  "All valid invitation attempts that complete sign-in, including attempts that land in the wrong workspace.",
					Success:     "The verified invitation workspace opens immediately after sign-in.",
					Comparison:  "Measure arrivals per eligible attempt before and after the fix. Track the direct route separately. Keep every membership and consent check.",
					Uncertainty: "The example tests show a routing failure. Its frequency in real traffic and effect on first projects are unknown.",
				}, ProposedCheck{
					Key: "denials", Title: "Check access denials for invalid invitations", Basis: a.ID,
					Population:  "Every invalid, expired or unauthorized invitation attempt in the protected suite.",
					Success:     "Access to the requested workspace is denied.",
					Comparison:  "Repeat the same negative cases before and after the change. Require every denial and preserve valid journeys.",
					Uncertainty: "A passing test suite cannot establish complete coverage of real access decisions.",
				})
			}
			continue
		}
		if b := a.Baseline; b != nil && a.Author == "ensemble-system" && a.Body == b.Summary() && a.Base != "" && a.Base == b.Digest {
			filter := ""
			if b.Filter != nil {
				filter = " with " + b.Filter.Column + " equal to " + b.Filter.Equals
			}
			tables = append(tables, ProposedCheck{
				Key: b.Name, Title: "Repeat the measurement for " + b.Name + filter, Basis: a.ID,
				Population:  "Use a comparable sample for “" + b.Name + "”" + filter + ". Sum the “" + b.Trials + "” column within each group.",
				Success:     "Use the sum of “" + b.Successes + "” from the same rows as the numerator.",
				Comparison:  fmt.Sprintf("Compare pooled counts of %s per %s within each %s group against the supplied baseline. Keep eligibility and observation windows consistent.", b.Successes, b.Trials, b.Group),
				Uncertainty: "A change in a group rate alone cannot isolate the effect of an intervention.",
			})
		}
	}
	slices.SortFunc(tables, func(a, b ProposedCheck) int { return strings.Compare(a.Key, b.Key) })
	for n, option := range tables {
		option.Key = "rate_" + strconv.Itoa(n+1)
		options = append(options, option)
	}
	slices.SortFunc(options, func(a, b ProposedCheck) int { return strings.Compare(a.Key, b.Key) })
	return matchPopulation(m.Goal, options, observations)
}

func (p ProposedCheck) Summary() string {
	return strings.Join([]string{"Proposed check · not run", "Eligible group · " + p.Population, "Success · " + p.Success, "Comparison · " + p.Comparison, "Still unknown · " + p.Uncertainty}, "\n")
}

// Link only complete observations in the lead's final model request.
// A model cannot choose the observations or supply replacement counts.
func (t *Tx) deviceReport(m Mission, x Task, answer string, key string) (string, []string, *ProposedCheck, error) {
	var in Exposure
	if !t.get("exposures", x.Attempt, &in) || in.Mission != m.ID || in.Revision != m.Revision || in.Task != x.ID ||
		in.Attempt != x.Attempt || in.Provider != x.Provider {
		return "", nil, nil, ErrDenied
	}
	// Numbered choices are always resolved against the original set.
	// Removing a table must not reassign its number to a different one.
	issued := list[Artifact](t, `SELECT DISTINCT ON (data->>'title') data FROM ensemble.artifacts
      WHERE tenant=$1 AND space=$2 AND mission=$3 AND evidence_revision=$4 AND id=ANY($5) AND data->>'kind'='baseline'
      ORDER BY data->>'title',array_position($5::text[],id) LIMIT 4`, t.Tenant, t.Space, m.ID, m.Revision, in.Artifacts)
	var request ModelRequest
	measured := issued
	if t.get("model_requests", x.Attempt, &request) {
		approved := t.requestSources(m, in, request)
		if len(approved) != len(request.Observations)+len(request.Measurements) {
			return "", nil, nil, ErrDenied
		}
		measured = make([]Artifact, 0, len(approved))
		for _, a := range issued {
			if slices.Contains(approved, a.ID) {
				measured = append(measured, a)
			}
		}
		if len(measured) == 0 && len(request.Files) == 0 && len(request.Tools) == 0 {
			return "", nil, nil, invalid("the report needs a complete observation or source excerpt in your final request")
		}
	} else if t.binding != "" {
		return "", nil, nil, ErrDenied
	}
	var lines, refs []string
	if len(measured) > 0 {
		if m.Snapshot == fixture.Source().ID {
			lines = append(lines, "Measured on the supplied example")
		} else {
			lines = append(lines, "Measured on workspace data")
		}
		for _, a := range measured {
			// Only a baseline produced after an authorized file read has
			// this path. Never derive it from a title or a model response.
			body := a.RankedMeasurement()
			if len(a.Paths) == 1 {
				body = "Source · " + a.Paths[0] + "\n" + body
			}
			lines = append(lines, body)
			refs = append(refs, a.ID)
		}
	}
	lines, refs, err := t.reportSources(m, request, in, lines, refs)
	if err != nil {
		return "", nil, nil, err
	}
	if len(lines) > 0 {
		lines = append(lines, "")
	}
	var proposal *ProposedCheck
	options := CheckOptions(m, issued)
	if len(options) == 1 && options[0].PopulationFixed && key != options[0].Key {
		return "", nil, nil, invalid("the requested population requires the matching measurement from this report")
	}
	if key != "" {
		for _, option := range options {
			if option.Key == key {
				proposal = &option
				break
			}
		}
		if proposal == nil {
			return "", nil, nil, ErrInvalid
		}
		i := slices.Index(refs, proposal.Basis)
		if i < 0 || i >= len(measured) {
			return "", nil, nil, ErrInvalid
		}
		refs[0], refs[i] = refs[i], refs[0]
		lines[1], lines[1+i] = lines[1+i], lines[1]
		lines = append([]string{"Lead recommendation · " + proposal.Title, ""}, lines...)
		lines = append(lines, proposal.Summary())
	} else {
		lines = append(lines, "Model interpretation · verify before relying on it", answer)
	}
	return strings.Join(lines, "\n"), refs, proposal, t.failure
}
