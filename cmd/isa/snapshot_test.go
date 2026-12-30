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
)

func TestSnapshotCommands(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "LC_ALL=C"}
		data, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v %s", args[0], err, data)
		}
		return strings.TrimSpace(string(data))
	}
	put := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "--quiet", "--template=", "--object-format=sha1")
	file := filepath.Join(dir, "main.js")
	put(file, "// committed private body\r\n")
	git("add", "main.js")
	git("-c", "user.name=Tester", "-c", "user.email=test@example.invalid", "commit", "-qm", "initial")
	commit := git("rev-parse", "HEAD")
	put(file, "// new private changes")
	git("add", "main.js")
	plan := filepath.Join(dir, "plan.json")
	dest := filepath.Join(dir, "source.json")
	const spec = `{"name":"Private task","paths":["main.js"],"brief":"Private brief"}`
	put(plan, spec)
	var out bytes.Buffer
	run := func(action string, args ...string) intake.Receipt {
		t.Helper()
		out.Reset()
		if err := snapshotCommand(t.Context(), append([]string{action, "--repo", dir}, args...), &out); err != nil {
			t.Fatal(err)
		}
		var result intake.Receipt
		if err := json.Unmarshal(out.Bytes(), &result); err != nil || strings.Contains(strings.ToLower(out.String()), "private") || strings.Contains(out.String(), dir) {
			t.Fatalf("unredacted or invalid receipt %q", out.String())
		}
		return result
	}
	preview := run("prepare", plan)
	if list, err := os.ReadDir(dir); err != nil || len(list) != 3 || preview.Action != "preview" || preview.Base != commit || len(preview.Files) != 1 {
		t.Fatal("unexpected preview", preview, list, err)
	}
	created := run("prepare", "--out", dest, plan)
	info, err := os.Stat(dest)
	if err != nil || info.Mode().Perm() != 0600 || created.Action != "created" || created.SHA256 != preview.SHA256 {
		t.Fatal("unexpected output", created, err)
	}
	checked := run("check", "--commit", commit, plan, dest)
	if checked.Action != "matched" || checked.SHA256 != created.SHA256 {
		t.Fatal(checked)
	}
	reject := func(args ...string) {
		t.Helper()
		out.Reset()
		if err := snapshotCommand(t.Context(), args, &out); err == nil || out.Len() != 0 || strings.Contains(strings.ToLower(err.Error()), "private body") || strings.Contains(err.Error(), dir) {
			t.Fatal("expected a refusal without contents", err)
		}
	}
	reject("prepare", "--repo", dir, "--out", dest, plan)
	reject("prepare", "--repo", dir, "--out=-", plan)
	reject("check", "--repo", dir, "--commit=", plan, dest)
	original, err := os.ReadFile(dest)
	if err != nil || core.Digest(original) != preview.SHA256 || !bytes.Contains(original, []byte("committed private body")) || bytes.Contains(original, []byte("new private changes")) {
		t.Fatal("file disagrees with preview")
	}
	put(dest, string(original)+" ")
	reject("check", "--repo", dir, plan, dest)
	put(plan, `{"name":"private","name":"public","paths":["main.js"]}`)
	reject("prepare", "--repo", dir, plan)
	link := filepath.Join(dir, "indirect")
	if err := os.Symlink(dest, link); err != nil {
		t.Fatal(err)
	}
	if _, err := snapshotInput(link); err == nil {
		t.Fatal("followed a symbolic link")
	}
}

func TestImportReviewedBytes(t *testing.T) {
	id := core.ID("src")
	path := "/v1/workspaces/product/snapshots"
	var calls atomic.Int32
	const body = "  " + `{"files":{"x.js":"// α"},"name":"Incoming"}` + "\r\n"
	digest := core.Digest([]byte(body))
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		b, err := io.ReadAll(r.Body)
		if err != nil || r.URL.Path != path || r.Method != "POST" || string(b) != body || r.Header.Get("Idempotency-Key") == "" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("expected original reviewed bytes and credentials")
		}
		_ = json.NewEncoder(w).Encode(core.Receipt{ID: id})
	}))
	defer s.Close()
	c := apiClient{origin: s.URL, token: "test"}
	file := filepath.Join(t.TempDir(), "incoming.json")
	write := func(v string) {
		if err := os.WriteFile(file, []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	upload := func(args ...string) error { out.Reset(); return c.importSnapshot(t.Context(), path, args, &out) }
	write(body)
	for _, bad := range []string{"", strings.Repeat("a", 64), digest[:63], strings.Repeat("X", 64)} {
		if err := upload("--sha256", bad, file); err == nil {
			t.Fatal("accepted incorrect digest")
		}
	}
	write(body + "\n")
	if err := upload("--sha256", digest, file); err == nil {
		t.Fatal("accepted changed file")
	}
	for _, bad := range []string{`{"name":"a","name":"b","files":{"x":"ok"}}`, `{"name":"a","files":{"secrets/production.json":"ok"}}`} {
		write(bad)
		if err := upload("--sha256", core.Digest([]byte(bad)), file); err == nil {
			t.Fatal("accepted invalid file")
		}
	}
	if calls.Load() != 0 {
		t.Fatal("uploaded unreviewed content")
	}
	write(body)
	if err := upload("--sha256", strings.ToUpper(digest), file); err != nil || calls.Load() != 1 || !strings.Contains(out.String(), id) {
		t.Fatal("expected receipt", err)
	}
	if err := upload(file); err != nil || calls.Load() != 2 {
		t.Fatal("existing import compatibility", err)
	}
}
