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
	"github.com/eoisa/isa-harness/internal/project"
)

func TestReviewFunction(t *testing.T) {
	root, checker := prepareFunctionChecker(t)
	data, err := os.ReadFile(filepath.Join(root, "setup.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s project.Submission
	if err = json.Unmarshal(data, &s); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1"}
		raw, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(err, string(raw))
		}
		return strings.TrimSpace(string(raw))
	}
	git("init", "-q", "--template=", "--object-format=sha1")
	file := filepath.Join(dir, s.Checks.Path)
	if err = os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, []byte(s.Files[s.Checks.Path]), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "--all")
	git("-c", "user.name=Fixture", "-c", "user.email=test@example.invalid", "commit", "-qm", "setup baseline")
	s.Base = git("rev-parse", "HEAD")
	data, err = json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile("source.json", data, 0600); err != nil {
		t.Fatal(err)
	}
	sha := core.Digest(data)
	info, err := s.Checks.Inspect(s.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	values, err := s.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	var edit project.Edit
	for _, line := range strings.SplitAfter(s.Files[info.Path], "\n") {
		if strings.Contains(line, "completed <= required") {
			edit = project.Edit{Path: info.Path, Before: line, After: strings.Replace(line, "completed <=", "completed <", 1)}
		}
	}
	next, diff, err := s.Apply([]project.Edit{edit})
	if err != nil {
		t.Fatal(err)
	}
	good := core.PatchExport{Mission: core.ID("mission"), Revision: 3, Snapshot: core.ID("src"), Candidate: core.ID("artifact"), Verdict: core.ID("artifact"),
		ReviewHash: project.ReviewHash(s.Snapshot, info, values), BaseHash: s.Hash(), CandidateHash: next.Hash(), Digest: core.Digest([]byte(diff)), Diff: diff}
	t.Run("approved_solve", func(t *testing.T) { exerciseSolve(t, dir, s, good, checker) })
	for _, name := range []string{"digest", "brief", "malformed", "other", "wrong", "hold", "withdrawn_holdout", "withdrawn_failure", "with_holdout", "replaced", "restamped", "unstamped", "delivered", "exists"} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				i := calls.Add(1)
				body, err := io.ReadAll(r.Body)
				if err != nil || len(body) != 0 || r.Method != "GET" || r.URL.RequestURI() != "/v1/missions/"+good.Mission+"/patch?stamp=verdict" || r.Header.Get("Authorization") != "Bearer test" {
					t.Error("unexpected request")
					http.Error(w, "untrusted response", 403)
					return
				}
				reply := core.ReviewPatch{PatchExport: good, VerdictUnix: 1712312345}
				switch name {
				case "brief":
					alt := s.Snapshot
					alt.Brief += " changed"
					reply.ReviewHash = project.ReviewHash(alt, info, values)
				case "malformed":
					io.WriteString(w, "{\"duplicate\":1,\"duplicate\":2}")
					return
				case "other":
					reply.Mission = core.ID("mission")
				case "wrong":
					wrong := edit
					wrong.After = strings.Replace(wrong.After, "completed <", "completed >", 1)
					changed, patch, _ := s.Apply([]project.Edit{wrong})
					reply.Diff = patch
					reply.Digest = core.Digest([]byte(patch))
					reply.CandidateHash = changed.Hash()
				case "hold", "withdrawn_holdout", "withdrawn_failure":
					if i == 2 {
						http.Error(w, "untrusted response", 404)
						return
					}
				case "unstamped":
					reply.VerdictUnix = 0
				case "restamped":
					if i == 2 {
						reply.VerdictUnix++
					}
				case "replaced":
					if i == 2 {
						reply.Verdict = core.ID("artifact")
					}
				}
				_ = json.NewEncoder(w).Encode(reply)
			}))
			defer server.Close()
			dest := filepath.Join(t.TempDir(), "change.bundle")
			digest := sha
			if name == "digest" {
				digest = strings.Repeat("0", 64)
			}
			if name == "exists" {
				if err := os.WriteFile(dest, []byte("original"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var out bytes.Buffer
			c := apiClient{origin: server.URL, token: "test"}
			args := []string{"--repo", dir, "--snapshot", "source.json", "--sha256", digest, "--out", dest}
			switch name {
			case "withdrawn_holdout", "with_holdout":
				args = append(args, "--holdout", saveHoldout(t, privateChecks))
			case "withdrawn_failure":
				args = append(args, "--holdout", saveHoldout(t, failChecks()))
			}
			err := c.review(t.Context(), append(args, good.Mission), &out)
			wantCalls := int32(2)
			switch name {
			case "digest":
				wantCalls = 0
			case "malformed", "other", "brief", "wrong", "unstamped":
				wantCalls = 1
			}
			if calls.Load() != wantCalls {
				t.Fatalf("calls %d, want %d, error %v", calls.Load(), wantCalls, err)
			}
			b, readErr := os.ReadFile(dest)
			if name != "delivered" && name != "with_holdout" {
				if err == nil || strings.Contains(err.Error(), "untrusted response") || out.Len() != 0 {
					t.Fatal("released invalid bundle or untrusted detail", err)
				}
				if name == "exists" {
					if string(b) != "original" {
						t.Fatal("overwrote a file")
					}
				} else if !os.IsNotExist(readErr) {
					t.Fatal("released invalid bundle")
				}
				return
			}
			if err != nil || readErr != nil {
				t.Fatal(err, readErr)
			}
			fileinfo, err := os.Stat(dest)
			if err != nil || fileinfo.Mode().Perm()&0077 != 0 {
				t.Fatal("not private", err)
			}
			var result reviewReceipt
			if err := json.Unmarshal(out.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if name == "with_holdout" && (result.Holdout == nil || result.Holdout.Passed == nil || !*result.Holdout.Passed || result.Holdout.Total != 5) {
				t.Fatal("missing holdout")
			}
			if result.Parent != s.Base || result.BundleSHA256 != core.Digest(b) || result.SourceSHA256 != sha || result.CandidateHash != next.Hash() ||
				result.Checker != checker || result.Suite != info.Digest || result.Checks != 54 || !result.Verified || result.Verdict != good.Verdict ||
				result.PatchSHA256 != good.Digest || result.ReviewHash != good.ReviewHash || result.Snapshot != good.Snapshot || result.Candidate != good.Candidate {
				t.Fatal("wrong review receipt")
			}
			for _, marker := range []string{dir, "completed <=", s.Brief, info.Path, "BEGIN", "PACK"} {
				if strings.Contains(out.String(), marker) {
					t.Fatal("private data in receipt")
				}
			}
			git("bundle", "verify", dest)
			if got := git("bundle", "list-heads", dest); got != result.Commit+" "+result.Ref {
				t.Fatal(got)
			}
			t.Log("confirmed a private Git bundle and 54 protected checks")
		})
	}
}
