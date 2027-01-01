package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/intake"
	"github.com/eoisa/isa-harness/internal/project"
)

func TestLocateCommand(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(err, string(b))
		}
		return strings.TrimSpace(string(b))
	}
	git("init", "-q", "--template=", "--object-format=sha1")
	under := "examples/intake"
	dest := filepath.Join(dir, under)
	if err := os.MkdirAll(dest, 0700); err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var full intake.Portfolio
	if err := json.Unmarshal(read("../../examples/intake/portfolio.json"), &full); err != nil {
		t.Fatal(err)
	}
	original, err := json.Marshal(full)
	if err != nil {
		t.Fatal(err)
	}
	for i := range full.Areas {
		checks := &full.Areas[i].Checks
		for _, path := range append([]project.FunctionTarget{{Path: checks.Path}}, checks.Helpers...) {
			write(filepath.Join(dir, path.Path), read("../../"+path.Path))
		}
		checks.Path = ""
		for k := range checks.Helpers {
			checks.Helpers[k].Path = ""
		}
	}
	git("add", under)
	git("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "product")
	base := git("rev-parse", "HEAD")
	input := filepath.Join(t.TempDir(), "brief.json")
	output := filepath.Join(t.TempDir(), "plan.json")
	data, err := json.Marshal(full)
	if err != nil {
		t.Fatal(err)
	}
	write(input, data)
	var buf bytes.Buffer
	root := []string{"locate", "--under", under, "--repo", dir, "--commit", base}
	run := func(args ...string) error {
		buf.Reset()
		return snapshotCommand(t.Context(), append(root, args...), &buf)
	}
	bad := func(args ...string) {
		t.Helper()
		if err := run(args...); err == nil || buf.Len() > 0 || strings.Contains(err.Error(), dir) || strings.Contains(err.Error(), input) {
			t.Fatal("unexpected output", err)
		}
	}
	bad("--under", "examples", input)
	bad("--commit", base, input)
	bad("--out", "-", input)
	bad("--out", "", input)
	bad("--out", output, input, input)
	bad("--out", output, dir)
	if _, err := os.Lstat(output); !os.IsNotExist(err) {
		t.Fatal("unexpected write")
	}
	if err := run(input); err != nil {
		t.Fatal(err)
	}
	preview := buf.String()
	if err := run("--out", output, input); err != nil {
		t.Fatal(err)
	}
	var result intake.LocationReceipt
	info, err := os.Lstat(output)
	if err != nil || info.Mode().Perm() != 0600 || !bytes.Equal(read(output), append(original, '\n')) || preview != buf.String() ||
		json.Unmarshal(buf.Bytes(), &result) != nil || result.SHA256 != core.Digest(read(output)) || result.Input != core.Digest(data) || result.Base != base || len(result.Matches) != 4 ||
		strings.Contains(preview, "profileReady") || strings.Contains(preview, "expect") || strings.Contains(preview, "step,period") {
		t.Fatal("wrong resolution or preview", err)
	}
	write(output, []byte("existing"))
	bad("--out", output, input)
	if string(read(output)) != "existing" {
		t.Fatal("overwrote a private file")
	}
}
