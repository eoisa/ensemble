package publication

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/testkit"
)

// localPeer accepts only the system and user strings decoded from the two
// test envelopes. Never forward provider URLs, credentials or other headers.
// There is no network transport, inference branch or executable in the
// application for this fixture.
type localPeer struct {
	joint, portfolio                       bool
	model, secondary                       *testkit.LocalModel
	secondInput, secondOutput, secondSteps int
	input, output, steps                   int
}

func newLocalPeer(t *testing.T) *localPeer {
	peer := &localPeer{model: testkit.NewLocalModel(t)}
	if os.Getenv("ISA_TEST_MIXED") == "yes" {
		peer.secondary = testkit.NewSecondLocalModel(t)
	}
	return peer
}

func (l *localPeer) infer(ctx context.Context, t *testing.T, system, prompt, role string) ([]byte, int, int) {
	t.Helper()
	l.steps++
	if system == "" || prompt == "" || l.steps > 40 {
		t.Fatal("unexpected model input or trial limit")
	}
	model := l.model
	if l.secondary != nil {
		switch role {
		case "builder", "reviewer":
			model = l.secondary
		case "lead", "analyst", "coordinator":
		default:
			t.Fatal("unexpected role for mixed inference")
		}
	}
	content, input, output, err := model.Infer(ctx, system, prompt, 1024, l.portfolio)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Local %02d · %s · %d + %d tokens · %s", l.steps, role, input, output, content)
	if model == l.secondary {
		l.secondInput += input
		l.secondOutput += output
		l.secondSteps++
	}
	l.input += input
	l.output += output
	return []byte(content), input, output
}

// Independently reconstruct the selection before comparing all effect
// receipts. The controller permits an omitted ID for a unique candidate.
func (l *localPeer) checkResult(t *testing.T, selected *string, d core.Detail) {
	t.Helper()
	if d.Mission.State != "delivered" {
		return
	}
	var patches []string
	passes := map[string]bool{}
	for _, a := range d.Artifacts {
		if a.Kind == "patch" {
			patches = append(patches, a.ID)
		}
		if a.Kind == "verdict" && a.Passed {
			passes[a.Verifies] = true
		}
	}
	if *selected == "" {
		if len(patches) != 1 {
			t.Fatal("no unique patch in the evidence")
		}
		*selected = patches[0]
		t.Log("The lead omitted an ID. The controller selected the only submitted patch.")
	}
	outcome := "Baseline 2/3 · Candidate 3/3"
	if d.Mission.DetachedPair {
		outcome = "Baseline 20/48 · Candidate 48/48"
	} else if l.joint {
		outcome = "Baseline 23/48 · Candidate 48/48"
	} else if d.Mission.SourceReview != "" {
		outcome = "Baseline 46/54 · Candidate 54/54"
	}
	if !passes[*selected] || !strings.Contains(d.Mission.Result, outcome) || !strings.Contains(d.Mission.Result, "Live product impact remains unmeasured") {
		t.Fatal("missing verified outcome")
	}
}
