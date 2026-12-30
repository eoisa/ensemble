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
