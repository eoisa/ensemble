package sandbox

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/fixture"
)

func TestStrictCounts(t *testing.T) {
	spec := config.ActivationExample("", strings.Repeat("a", 64)).Spec
	for _, text := range []string{"[]", "[null,1,2,3,4,5]", "[0,1.0,2,3,4,5]", "[0,1,2,3,4,-1]", "[1,2,3,4,5,1000000001]", "[1,2,3,4,5,6]true", "[0,1,2,3,4,5,6]", `{"action":"deliver"}`, `["1",2,3,4,5,6]`} {
		var w toolWriter
		_, _ = w.Write([]byte(text))
		if _, err := w.counts(spec, nil); err == nil {
			t.Fatal("unapproved result", text)
		}
	}
	var w toolWriter
	_, _ = w.Write([]byte("[0,1,2,3,4,5]"))
	if _, err := w.counts(spec, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(make([]byte, 1025)); err == nil {
		t.Fatal("not capped")
	}
	if _, err := w.counts(spec, nil); err == nil {
		t.Fatal("valid prefix accepted after overflow")
	}
}

func TestIsolatedAnalysis(t *testing.T) {
	program := os.Getenv("ISA_TEST_ACTIVATION")
	if program == "" {
		t.Skip("use make analysis")
	}
	b, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(t.TempDir(), "tool.wasm")
	if err = os.WriteFile(tmp, b, 0600); err != nil {
		t.Fatal(err)
	}
	cfg := config.ActivationExample(tmp, core.Digest(b))
	spec := cfg.Spec
	original := fixture.Source()
	projected, err := spec.Project(original)
	if err != nil {
		t.Fatal(err)
	}
	g := core.ToolGrant{ID: spec.Digest(), ToolSpec: spec, Parent: "lead", RequesterRole: "lead", RequestedBy: "attempt_issuer", Task: "tool_child", Attempts: 1, Revision: 1, Input: projected.Hash()}
	j := core.Job{Mission: core.Mission{ID: "mission_activation", Snapshot: spec.Snapshot, Tools: []core.ToolGrant{g}, Revision: 1}, Snapshot: projected,
		Task: core.Task{ID: g.Task, Role: "tool", Tool: g.ID, Revision: g.Revision, Mission: "mission_activation", Parent: g.Parent}}
	count := 0
	authorize := func(m *core.ModelRequest) error {
		count++
		if m != nil {
			t.Fatal("billed model request")
		}
		return nil
	}
	if err = ValidateTool(cfg); err != nil {
		t.Fatal(err)
	}
	got := Analyze(t.Context(), cfg, j, authorize)
	if count != 1 || got.Failure != "" || got.Action.Kind != "counts" || got.Tool == nil || got.Tool.ID != g.ID || got.Tool.Input != g.Input ||
		!slices.Equal(got.Tool.Values, []int64{600, 210, 6500, 400, 260, 3500}) {
		t.Fatal(count, got.Failure, got.Tool)
	}
	if got = Analyze(t.Context(), cfg, j, func(*core.ModelRequest) error { return core.ErrStale }); got.Tool != nil || got.Failure == "" {
		t.Fatal("dispatch bypassed")
	}
	expired, cancel := context.WithCancel(t.Context())
	cancel()
	if got = Analyze(expired, cfg, j, authorize); got.Tool != nil || got.Failure == "" {
		t.Fatal("cancelled result")
	}
	count = 0
	changed := j
	changed.Snapshot.Files = map[string]string{"events.csv": "cohort,signups,first_project_24h\ndirect,2,0\ninvitation,3,1\n"}
	if got = Analyze(t.Context(), cfg, changed, authorize); got.Tool != nil || got.Failure == "" {
		t.Fatal("changed input")
	}
	changed.Snapshot = original
	if got = Analyze(t.Context(), cfg, changed, authorize); got.Tool != nil || got.Failure == "" {
		t.Fatal("excess data")
	}
	if err = os.WriteFile(tmp, append(b, 0), 0600); err != nil {
		t.Fatal(err)
	}
	if ValidateTool(cfg) == nil {
		t.Fatal("changed module at startup")
	}
	if got = Analyze(t.Context(), cfg, j, authorize); got.Tool != nil || got.Failure == "" || count != 0 {
		t.Fatal("dispatch after change", count, got)
	}
}
