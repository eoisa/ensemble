package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/intake"
	"github.com/eoisa/isa-harness/internal/project"
)

func TestSolvePortfolio(t *testing.T) {
	examples, checker := prepareFunctionChecker(t)
	repo := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "HOME=" + repo, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(b))
	}
	git("init", "-q", "--template=", "--object-format=sha1")
	dest := filepath.Join(repo, "examples", "intake")
	if err := os.MkdirAll(dest, 0700); err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join(examples, "intake", name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	for _, file := range []string{"profile.js", "setup.js", "invitation.js", "destination.js"} {
		if err := os.WriteFile(filepath.Join(dest, file), read(file), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "examples")
	git("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "product")
	base := git("rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(dest, "destination.js"), []byte("uncommitted"), 0600); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != "GET" || r.URL.Path != "/v1/overview" {
			t.Error("unexpected upload")
			http.Error(w, "", 403)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"tenant": "pilot", "workspace": core.Workspace{ID: "product"}, "actor": core.Member{ID: "alex", Role: "admin"}, "demo": true, "device": true, "deviceBinding": core.DeviceBinding(checker)})
	}))
	defer server.Close()
	client := apiClient{origin: server.URL, space: "product", token: "test"}
	plan := read("portfolio.json")
	run := func(data []byte, approval string) ([]byte, error) {
		t.Helper()
		if err := os.WriteFile("portfolio.json", data, 0600); err != nil {
			t.Fatal(err)
		}
		args := []string{"--repo", repo, "--commit", base, "--portfolio", "portfolio.json", "--out", "review.bundle"}
		if approval != "" {
			args = append(args, "--approve", approval)
		}
		var out bytes.Buffer
		err := client.solve(t.Context(), append(args, "Make onboarding better."), &out, io.Discard)
		return out.Bytes(), err
	}
	before, err := run(plan, "")
	var p solvePreview
	if err != nil || json.Unmarshal(before, &p) != nil || p.Source.Selection == nil || p.Source.Selection.Selected != "Invitation return" || p.Approval == "" {
		t.Fatal("expected verified choice", err)
	}
	s := p.Source.Selection
	if s.Checker != p.Checker || p.Source.Base != base || s.Input != core.Digest(plan) || len(s.Areas) != 3 || len(p.Source.Files) != 2 ||
		s.Areas[0].Missing != 800 || s.Areas[0].Decision != "already_passing" || s.Areas[0].Passed != 12 ||
		s.Areas[1].Missing != 123 || s.Areas[1].Decision != "lower_priority" || s.Areas[1].Passed != 46 ||
		s.Areas[2].Missing != 152 || s.Areas[2].Decision != "selected" || s.Areas[2].Passed != 23 || s.Areas[2].Checks.Count != 48 {
		t.Fatal("wrong protected findings", s.Areas)
	}
	if bytes.Contains(before, []byte("function currentInvitation")) || bytes.Contains(before, []byte("step,period,")) || bytes.Contains(before, []byte("expect\"")) {
		t.Fatal("raw product or checks in preview")
	}
	r, data, err := solveSource(t.Context(), repo, base, "", "portfolio.json", "review.bundle", nil)
	var sub project.Submission
	if err != nil || json.Unmarshal(data, &sub) != nil || r.SHA256 != p.Source.SHA256 || core.Digest(data) != p.Source.SHA256 ||
		!strings.Contains(sub.Brief, s.Rationale) || len(sub.Files) != 2 || len(sub.Measurements) != 0 || sub.Checks == nil || !s.MatchesBaseline(23, s.Areas[2].Checks) || s.MatchesBaseline(24, s.Areas[2].Checks) {
		t.Fatal("selection and upload disagree", err)
	}
	for _, secret := range []string{"function profileReady", "setup.js", "function setupStatus", "step,period,", "uncommitted"} {
		if bytes.Contains(data, []byte(secret)) {
			t.Fatal("leaked unselected or working data")
		}
	}
	countBefore := requests.Load()
	offline := func(action string) (intake.Receipt, error) {
		t.Helper()
		var result bytes.Buffer
		args := []string{action, "--repo", repo, "--commit", base, "--portfolio"}
		if action == "prepare" {
			args = append(args, "--out", "chosen.json", "portfolio.json")
		} else {
			args = append(args, "portfolio.json", "chosen.json")
		}
		err := snapshotCommand(t.Context(), args, &result)
		var receipt intake.Receipt
		if err == nil {
			err = json.Unmarshal(result.Bytes(), &receipt)
		}
		return receipt, err
	}
	created, err := offline("prepare")
	if err != nil || created.Action != "created" || created.SHA256 != r.SHA256 || created.Selection.Input != s.Input {
		t.Fatal("offline survey", err)
	}
	written, err := os.ReadFile("chosen.json")
	if err != nil || !bytes.Equal(written, data) {
		t.Fatal("offline material differs")
	}
	matched, err := offline("check")
	if err != nil || matched.Action != "matched" || matched.SHA256 != r.SHA256 || requests.Load() != countBefore {
		t.Fatal("offline check", err)
	}

	changed := bytes.Replace(plan, []byte("A verified person"), []byte("Each verified person"), 1)
	if _, err := run(changed, p.Approval); err == nil || !strings.Contains(err.Error(), "No upload attempted") {
		t.Fatal("unselected input change did not invalidate approval", err)
	}
	reverse := bytes.Replace(plan, []byte("week1,187,250"), []byte("week1,87,250"), 1)
	after, err := run(reverse, "")
	var q solvePreview
	if err != nil || json.Unmarshal(after, &q) != nil || q.Source.Selection.Selected != "Workspace setup" || len(q.Source.Files) != 1 ||
		q.Approval == p.Approval || q.Source.SHA256 == p.Source.SHA256 {
		t.Fatal("changed exposure should change choice", err)
	}
	if _, err := offline("check"); err == nil {
		t.Fatal("different winning area matched")
	}
	var x intake.Portfolio
	if err := json.Unmarshal(plan, &x); err != nil {
		t.Fatal(err)
	}
	x.Outcome.CSV = "step,reached,started\nWorkspace setup,10,10\nProfile,1,100\nInvitation return,12,12\n"
	raw, err := json.Marshal(x)
	if err != nil {
		t.Fatal(err)
	}
	count := requests.Load()
	answer, err := run(raw, "")
	var no intake.Receipt
	if err != nil || json.Unmarshal(answer, &no) != nil || no.Action != "no_change" || no.Selection.Selected != "" || requests.Load() != count {
		t.Fatal("no eligible change should stay offline", err)
	}
	if _, err := run(raw, p.Approval); err == nil || requests.Load() != count {
		t.Fatal("obsolete approval accepted")
	}
	if err := os.Remove("chosen.json"); err != nil {
		t.Fatal(err)
	}
	if r, err := offline("prepare"); err != nil || r.Action != "no_change" {
		t.Fatal("missing offline no-change receipt", err)
	}
	if _, err := os.Stat("chosen.json"); !os.IsNotExist(err) {
		t.Fatal("empty survey should leave no file")
	}
	if _, err := offline("check"); err == nil {
		t.Fatal("empty comparison cannot match")
	}
	if _, err := os.Stat("review.bundle"); !os.IsNotExist(err) {
		t.Fatal("unexpected output file")
	}
}
