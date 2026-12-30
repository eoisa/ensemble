package providers

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

func TestDecisionContext(t *testing.T) {
	w := &configs(t).Workspaces[0]
	w.Sandbox = &config.Sandbox{Snapshot: "source"}
	j := largeJob()
	j.Mission.Deliverable = "change"
	j.Snapshot.Files = map[string]string{"welcome.json": "{}"}
	j.Snapshot.Brief = "Preserve membership"
	j.Posts = nil
	j.Children = nil
	j.Artifacts = nil
	route := w.Routes["lead"]
	route.MaxInput = 6000
	body, err := connectedRequest(j, w, route)
	if err != nil {
		t.Fatal(err)
	}
	var wrapper struct{ Instructions, Input string }
	if json.Unmarshal(body, &wrapper) != nil || strings.Contains(wrapper.Instructions, "allowed role") || strings.Contains(wrapper.Instructions, "assumption or progress") || strings.Contains(wrapper.Instructions, "welcome.json") || strings.Contains(wrapper.Instructions, "integrate") {
		t.Fatal("untrusted path, incomplete action or copyable placeholder")
	}
	var frame struct{ ReadAction core.Action }
	if json.Unmarshal([]byte(wrapper.Input), &frame) != nil || frame.ReadAction.Kind != "read" || frame.ReadAction.Path != "welcome.json" {
		t.Fatal("missing bounded read aid")
	}
	a, b := core.ID("artifact"), core.ID("artifact")
	j.Artifacts = []core.Artifact{
		{ID: a, Kind: "patch", Edits: []project.Edit{{Path: "a"}}},
		{ID: b, Kind: "patch", Edits: []project.Edit{{Path: "b"}}},
		{Kind: "verdict", Verifies: a, Passed: true},
		{Kind: "verdict", Verifies: b, Passed: true},
		{Kind: "verdict", Verifies: core.ID("artifact"), Passed: true},
	}
	if !slices.Equal(passingIDs(j), []string{b, a}) || !canCombine(j.Artifacts) {
		t.Fatal("incomplete or orphaned selection")
	}
	j.Artifacts[3].Passed = false
	if !slices.Equal(passingIDs(j), []string{a}) || !canCombine(j.Artifacts) {
		t.Fatal("a failing part can still contribute to a new integrated candidate")
	}
	j.Artifacts[1].Edits[0].Path = "a"
	if canCombine(j.Artifacts) {
		t.Fatal("overlapping edits")
	}
	j.Mission.Repairs = []core.Correction{{Check: core.Effect{Artifact: a}}}
	if len(passingIDs(j)) != 0 {
		t.Fatal("reoffered a patch with a recorded CI failure")
	}
	j.Task.Role = "reviewer"
	bdy, err := connectedRequest(j, w, route)
	if err != nil || strings.Contains(string(bdy), "verifiedPatches") || strings.Contains(string(bdy), a) {
		t.Fatal("leaked previous work to independent reviewer")
	}
}
