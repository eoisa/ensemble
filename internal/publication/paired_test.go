package publication

import (
	"os"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/project"
)

func TestHostedPair(t *testing.T) {
	if os.Getenv("ENSEMBLE_HOSTED_PORTFOLIO") != "yes" {
		t.Skip("use make hosted-portfolio")
	}
	hostedTrial(t, "same-file")
}

func TestHostedPairModel(t *testing.T) {
	if os.Getenv("ENSEMBLE_HOSTED_PORTFOLIO") != "yes" || os.Getenv("ENSEMBLE_HOSTED_INFERENCE") != "yes" {
		t.Skip("use make hosted-pair-model")
	}
	hostedTrial(t, "same-file-model")
}

const entryFile = "examples/intake/entry.js"

func entryEdit(rule string) project.Edit {
	if rule == "eligibility" {
		return project.Edit{Path: entryFile, Before: "  if (!verified && !accepted) return \"review\";\n", After: "  if (!verified || !accepted) return \"review\";\n"}
	}
	return project.Edit{Path: entryFile, Before: "  if (taken > limit) return \"wait\";\n", After: "  if (taken >= limit) return \"wait\";\n"}
}

// Only the scripted transport uses these replies. The model version
// receives the same product brief, policy and actual provider request.
func (s *modelPeers) combineStatements(v turn) core.Action {
	switch v.Role {
	case "lead":
		switch s.turns["lead"] {
		case 1:
			if len(v.IntegrationChoices) > 0 {
				s.t.Fatal("trial before evidence")
			}
			return core.Action{Kind: "fork", Text: "I’ll check two conditions that can prevent a new user from entering a workspace.", Team: []core.Assignment{
				{Name: "Access", Role: "coordinator", Goal: "eligibility"},
				{Name: "Room", Role: "coordinator", Goal: "capacity"},
			}}
		case 2:
			if len(v.IntegrationChoices) != 1 || len(v.Children) != 2 {
				s.t.Fatal("missing integration choice", len(v.IntegrationChoices), len(v.Children))
			}
			a := v.IntegrationChoices[0]
			if a.Kind != "integrate" || len(a.Parts) != 2 || len(a.Edits) != 0 {
				s.t.Fatal("unexpected action", a)
			}
			for i, score := range []string{"44/48", "24/48"} {
				found := false
				for _, proof := range v.Evidence {
					if proof.Kind == "verdict" && !proof.Passed && proof.Verifies == a.Parts[i] && strings.Contains(proof.Body, "Baseline 20/48 · Candidate "+score) {
						found = true
					}
				}
				if !found {
					s.t.Fatal("no checked component", i)
				}
			}
			return a
		case 3:
			if len(v.IntegrationChoices) != 0 {
				s.t.Fatal("repeated tested combination")
			}
			for _, result := range v.Evidence {
				if result.Kind == "verdict" && result.Passed && strings.Contains(result.Body, "Baseline 20/48 · Candidate 48/48") {
					s.selected = result.Verifies
					return core.Action{Kind: "deliver", Artifact: s.selected, Text: "Both checks now work together. Production impact needs measurement."}
				}
			}
		}
	case "coordinator":
		if len(v.Children) == 0 {
			return core.Action{Kind: "fork", Team: []core.Assignment{{Role: "builder", Name: "Review", Goal: v.Assignment}}}
		}
		return core.Action{Kind: "report", Text: "This edit only fixes one condition. Test it together with the other edit."}
	case "builder":
		if len(v.History) == 0 {
			return core.Action{Kind: "read", Path: entryFile}
		}
		edit := entryEdit(v.Assignment)
		if !strings.Contains(v.History[0], strings.TrimSpace(edit.Before)) {
			s.t.Fatal("missing original")
		}
		return core.Action{Kind: "patch", Text: "Correct one entry condition.", Edits: []project.Edit{edit}}
	}
	s.t.Fatal("unexpected scripted turn", v.Role)
	return core.Action{}
}
