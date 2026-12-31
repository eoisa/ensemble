package providers

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/sandbox"
)

// The named starting edits are fixtures. Recompute their grades, ask the
// local model to route, repair and integrate, and check the returned edits.
func checkRedirectModel(t *testing.T, lead, builder, stopped core.Job, reversed, helper, wrong, fixed project.Edit) {
	t.Helper()
	d, err := OpenDevice(t.Context(), os.Getenv("ISA_DEVICE_SOCKET"), os.Getenv("ISA_DEVICE_CHECKER"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	checker, err := sandbox.OpenBaseline(t.Context(), config.Evaluator{Module: d.checker.Module, Digest: d.checker.Digest})
	if err != nil {
		t.Fatal(err)
	}
	defer checker.Close()
	raw, err := os.ReadFile("../../examples/return.json")
	if err != nil {
		t.Fatal(err)
	}
	var sub project.Submission
	if err = json.Unmarshal(raw, &sub); err != nil {
		t.Fatal(err)
	}
	grade := func(want int, edits ...project.Edit) (project.Snapshot, string) {
		t.Helper()
		s := lead.Snapshot
		var body string
		var err error
		if len(edits) > 0 {
			s, body, err = s.Apply(edits)
			if err != nil {
				t.Fatal(err)
			}
		}
		n, err := checker.Baseline(t.Context(), s, sub.Checks)
		if err != nil || n != want {
			t.Fatalf("expected %d, received %d: %v", want, n, err)
		}
		t.Logf("verified %d/%d", n, len(sub.Checks.Cases))
		return s, body
	}
	grade(23)
	grade(24, helper)
	grade(45, wrong)
	grade(45, helper, wrong)
	grade(17, reversed)
	ask := func(j core.Job, kind string) core.Action {
		t.Helper()
		j.Task.Provider = "local/" + core.DeviceModel
		var digest string
		o := d.perform(t.Context(), j, func(m *core.ModelRequest) error { digest = m.Digest; return nil })
		t.Logf("%s · %s · %d input · %d output · request %s", j.Task.Role, o.Action.Kind, o.Input, o.Output, digest)
		if o.Action.Kind != kind || o.Failure != "" || o.Charge != 0 || o.Input == 0 || o.Output == 0 || len(digest) != 64 {
			t.Fatal(o.Failure, kind, o.Action.Kind)
		}
		return o.Action
	}
	report := ask(stopped, "report")
	if len(report.Edits) > 0 || report.Text == "" || report.Artifact != "" {
		t.Fatal("expected a finding only")
	}
	a := ask(lead, "fork")
	if len(a.Team) != 1 || a.Targets[a.Team[0].Name] != fixed.Path {
		t.Fatal("different assignment")
	}
	builder.Task.Goal = a.Team[0].Goal
	b := ask(builder, "patch")
	if !slices.Equal(b.Edits, []project.Edit{fixed}) {
		t.Fatal("wrong fix")
	}
	next, body := grade(47, b.Edits...)
	lead.Artifacts = append(lead.Artifacts, core.Artifact{ID: "fresh", Kind: "patch", Mission: "mission", Revision: 2, Author: "builder2", Base: lead.Snapshot.Hash(), Hash: next.Hash(), Body: body, Edits: b.Edits},
		core.Artifact{ID: "fresh-result", Kind: "verdict", Mission: "mission", Revision: 2, Author: "verifier2", Base: lead.Snapshot.Hash(), Hash: next.Hash(), Verifies: "fresh", Scores: &core.CheckScores{Baseline: 23, Candidate: 47, Total: 48}})
	lead.Task.Turn++
	combined := ask(lead, "integrate")
	if !slices.Equal(combined.Parts, []string{"expiry", "fresh"}) {
		t.Fatal(combined.Parts)
	}
	grade(48, helper, b.Edits[0])
}
