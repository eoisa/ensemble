package main

import (
	"bytes"
	"encoding/json"
	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestToolFlags(t *testing.T) {
	valid := strings.Repeat("a", 64)
	another := strings.Repeat("b", 64)
	for _, args := range [][]string{
		{"--tool", valid, "Goal"},
		{"--device", "--tool", "activation", "Goal"},
		{"--device", "--tool", valid, "--tool", valid, "Goal"},
		{"--device", "--tool", valid, "--tool", another, "--tool", strings.Repeat("c", 64), "--tool", strings.Repeat("d", 64), "--tool", strings.Repeat("e", 64), "Goal"},
		{"--corpus", "cases", "--tool", valid, "Goal"},
	} {
		if _, err := missionRequest(args); err == nil {
			t.Fatal("accepted", args)
		}
	}
	in, err := missionRequest([]string{"--device", "--change", "--tool", valid, "--tool", another, "Improve activation"})
	if err != nil || !slices.Equal(in.ToolIDs, []string{valid, another}) || len(in.Tools) != 0 {
		t.Fatal("wrong public request", in, err)
	}
	path := filepath.Join(t.TempDir(), "example.wasm")
	var buf bytes.Buffer
	if err = os.WriteFile(path, []byte("not a module"), 0600); err != nil {
		t.Fatal(err)
	}
	if toolExample([]string{"example", path}, &buf) == nil || buf.Len() != 0 {
		t.Fatal("accepted invalid header")
	}
	b := []byte("\x00asm\x01\x00\x00\x00")
	if err = os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	if err = toolExample([]string{"example", path}, &buf); err != nil {
		t.Fatal(err)
	}
	var p config.Tool
	if err = json.Unmarshal(buf.Bytes(), &p); err != nil || !p.Spec.Valid() || p.Spec.Module != core.Digest(b) || p.Program != path {
		t.Fatal("wrong program template", p, err)
	}
}

func TestFocusedFlags(t *testing.T) {
	tool := strings.Repeat("a", 64)
	args := []string{"--device", "--tool", tool, "--repeat", "post_one"}
	m, err := missionRequest(args)
	if err != nil || m.RepeatPost != "post_one" || m.Goal != core.RepeatGoal || !m.Forum || m.Deliverable != "report" || len(m.ToolIDs) != 1 {
		t.Fatal(m, err)
	}
	for _, bad := range [][]string{
		args[1:], {"--device", "--repeat", "post_one"}, {"--device", "--tool", tool, "--repeat", "", "Other goal"},
		append(slices.Clone(args), "--change"), append(slices.Clone(args), "--follow", "thread_one"), append(slices.Clone(args), "new goal"),
		append(slices.Clone(args), "--team-only"), append(slices.Clone(args), "--tool", strings.Repeat("b", 64)),
	} {
		if _, err := missionRequest(bad); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestFocusedRelease(t *testing.T) {
	c := core.CrossCheck{State: "proposed", Revision: 2, Origin: "mission_a", Post: "post_a", Original: "art_a", Thread: "thread_a"}
	m := core.Mission{ID: c.Origin, State: "delivered", Revision: 2, Forum: true, Topic: c.Thread, CrossCheck: &c}
	eligible := func() bool { return reviewableRequest(m, "mission_a", "post_a") }
	if !eligible() || reviewableRequest(m, "mission_b", c.Post) || reviewableRequest(m, m.ID, "post_b") {
		t.Fatal("request binding")
	}
	m.State = "running"
	if eligible() {
		t.Fatal("not delivered")
	}
	m.State = "delivered"
	c.State = "shared"
	if eligible() {
		t.Fatal("already shared")
	}
	c.State = "proposed"
	m.Revision++
	if eligible() {
		t.Fatal("stale revision")
	}
	m.Revision--
	m.Withheld = m.Revision
	if eligible() {
		t.Fatal("withheld")
	}
}

func TestFocusedRequirement(t *testing.T) {
	id := strings.Repeat("a", 64)
	args := []string{"--device", "--tool", id, "--require-check"}
	for _, extra := range [][]string{{}, {"--change", "Goal"}, {"--forum", "Goal"}, {"--repeat", "post_one"}, {"--tool", strings.Repeat("b", 64), "Goal"}, {"--follow", "thread_one", "Goal"}} {
		if _, err := missionRequest(append(slices.Clone(args), extra...)); err == nil {
			t.Fatal(extra)
		}
	}
	in, err := missionRequest(append(args, "Review."))
	if err != nil || !in.RequireCheck || !in.TeamOnly || !in.Forum || in.Deliverable != "report" || in.RepeatPost != "" {
		t.Fatal(in, err)
	}
}
