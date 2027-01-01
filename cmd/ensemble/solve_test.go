package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/intake"
	"github.com/eoisa/ensemble/internal/project"
)

// Reuse the checked-in product and real checker from TestReviewFunction.
// Only the service replies are simulated. The source, patch and Git
// history are rechecked/exported by the production implementation.
func exerciseSolve(t *testing.T, dir string, sub project.Submission, good core.PatchExport, checker string) {
	t.Helper()
	t.Setenv("ENSEMBLE_REQUEST_ID", "irrelevant")
	t.Setenv("ENSEMBLE_SNAPSHOT", "other")
	const goal = "Make onboarding better."
	const root = "/v1/workspaces/product/"
	good.Revision = 1
	plan, err := json.Marshal(intake.Plan{Name: sub.Name, Brief: sub.Brief, Paths: sub.Paths(), Measurements: sub.Measurements, Checks: sub.Checks})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile("plan.json", plan, 0600); err != nil {
		t.Fatal(err)
	}
	receipt, source, err := intake.Prepare(t.Context(), dir, sub.Base, plan)
	if err != nil {
		t.Fatal(err)
	}
	binding := core.DeviceBinding(checker)
	mission := core.Mission{ID: good.Mission, Owner: "alex", Snapshot: good.Snapshot, Goal: goal, LocalModel: core.DeviceModel, Mode: core.Local, Revision: 1, Deliverable: "change", State: "delivered", TeamOnly: true, Forum: true, Binding: binding}
	var changed atomic.Bool
	var mu sync.Mutex
	keys := map[string]string{}
	var launched, posts, reads, downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Error("wrong credential")
			http.Error(w, "", 401)
			return
		}
		reply := json.NewEncoder(w)
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/overview":
			tenant := "pilot"
			if changed.Load() {
				tenant = "other"
			}
			_ = reply.Encode(map[string]any{"tenant": tenant, "workspace": core.Workspace{ID: "product"}, "actor": core.Member{ID: "alex", Role: "admin"}, "demo": true, "device": true, "deviceBinding": binding})
		case "POST " + root + "snapshots", "POST " + root + "missions":
			posts.Add(1)
			key := r.Header.Get("Idempotency-Key")
			body, err := io.ReadAll(r.Body)
			if strings.Contains(string(body), "owner-only-result") || strings.Contains(string(body), `"groups"`) || strings.Contains(string(body), `"holdout"`) {
				t.Error("sent owner checks")
			}
			if err != nil || !core.ValidID(key) || key == "irrelevant" || r.Header.Get("X-Ensemble-View") != "pilot/product/alex/admin" || r.Header.Get("X-Ensemble-Device") != binding {
				t.Error("unpinned command")
			}
			mu.Lock()
			fingerprint := r.URL.Path + core.Digest(body)
			prev := keys[key]
			if prev != "" && prev != fingerprint {
				t.Error("reused key for different command")
			}
			keys[key] = fingerprint
			mu.Unlock()
			if r.URL.Path == root+"snapshots" {
				if !bytes.Equal(body, source) {
					t.Error("sent different bytes")
				}
				_ = reply.Encode(core.Receipt{ID: good.Snapshot})
				return
			}
			var m core.NewMission
			if json.Unmarshal(body, &m) != nil || m.Goal != goal || m.Snapshot != good.Snapshot || m.LocalModel != core.DeviceModel || m.Publish || m.Mode != core.Local || !m.TeamOnly || !m.Forum || m.Deliverable != "change" {
				t.Error("wrong goal or permissions")
			}
			if prev == "" {
				launched.Add(1)
				http.Error(w, "receipt lost", 503)
				return
			}
			_ = reply.Encode(core.Receipt{ID: good.Mission})
		case "GET /v1/missions/" + good.Mission:
			m := mission
			switch reads.Add(1) {
			case 1:
				m.State = "paused"
			case 2:
				m.Revision++
			}
			_ = reply.Encode(core.Detail{Mission: m})
		case "GET /v1/missions/" + good.Mission + "/patch":
			p := core.ReviewPatch{PatchExport: good, VerdictUnix: 1712312345}
			switch downloads.Add(1) {
			case 1:
				p.Snapshot = core.ID("src")
			case 2:
				p.Revision++
			}
			_ = reply.Encode(p)
		default:
			t.Error("unexpected request")
			http.Error(w, "", 404)
		}
	}))
	defer server.Close()
	client := apiClient{origin: server.URL, space: "product", token: "test"}
	dest := filepath.Join(t.TempDir(), "change.bundle")
	args := []string{"--repo", dir, "--commit", sub.Base, "--plan", "plan.json", "--out", dest, "--team-only"}
	var out, diagnostics bytes.Buffer
	run := func(extra ...string) error {
		out.Reset()
		diagnostics.Reset()
		return client.solve(t.Context(), append(args, extra...), &out, &diagnostics)
	}
	if err = run(goal); err != nil {
		t.Fatal(err)
	}
	var preview solvePreview
	if json.Unmarshal(out.Bytes(), &preview) != nil || len(preview.Approval) != 64 || preview.Source.SHA256 != receipt.SHA256 || preview.Checker != checker ||
		strings.Contains(out.String(), dir) || strings.Contains(out.String(), sub.Brief) || strings.Contains(out.String(), "completed <=") || diagnostics.Len() != 0 {
		t.Fatal("wrong preview")
	}
	approval := preview.Approval
	for _, a := range [][]string{{"--approve", approval, "Another goal"}, {"--run-id", "second", "--approve", approval, goal}, {"--team-only=false", "--approve", approval, goal}, {"--out", filepath.Join(dir, "unsafe.bundle"), "--approve", approval, goal}} {
		if run(a...) == nil {
			t.Fatal("changed approval accepted")
		}
	}
	changed.Store(true)
	if run("--approve", approval, goal) == nil || posts.Load() != 0 {
		t.Fatal("sent data before approval or after a tenant change")
	}
	changed.Store(false)
	for i, want := range []string{"receipt lost", "before delivery", "differs from", "review", "review"} {
		err = run("--approve", approval, goal)
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), want) || out.Len() != 0 {
			t.Fatalf("step %d: %v", i, err)
		}
		if _, err = os.Stat(dest); !os.IsNotExist(err) {
			t.Fatal("released a bundle early")
		}
	}
	if err = run("--approve", approval, goal); err != nil {
		t.Fatal(err)
	}
	var proof reviewReceipt
	if json.Unmarshal(out.Bytes(), &proof) != nil || proof.Mission != good.Mission || !proof.Verified || proof.Checker != checker ||
		proof.SourceSHA256 != receipt.SHA256 || !strings.Contains(diagnostics.String(), good.Mission) || launched.Load() != 1 || posts.Load() != 12 || downloads.Load() != 4 {
		t.Fatal("recovery changed mission or verification")
	}
	if run("--approve", approval, goal) == nil || posts.Load() != 12 {
		t.Fatal("reused existing bundle path")
	}
	// A stricter local release decision for the same mission must not send
	// any examples, change the idempotency key or incur a second model run.
	again := filepath.Join(t.TempDir(), "with-owner-checks.bundle")
	bad, goodCases := saveHoldout(t, failChecks()), saveHoldout(t, privateChecks)
	previewWith := func(file string) string {
		t.Helper()
		if err := run("--out", again, "--holdout", file, goal); err != nil {
			t.Fatal(err)
		}
		var p solvePreview
		if json.Unmarshal(out.Bytes(), &p) != nil || p.Holdout == nil || p.Holdout.Total != 5 || len(p.Holdout.Groups) != 2 || p.Holdout.Groups[0].Baseline != 2 || p.Holdout.Groups[0].Candidate != nil || p.Holdout.Passed != nil || p.Approval == approval || len(p.Approval) != 64 || strings.Contains(out.String(), "owner-only-result") || strings.Contains(out.String(), file) {
			t.Fatal("invalid owner preview")
		}
		return p.Approval
	}
	badApproval, goodApproval := previewWith(bad), previewWith(goodCases)
	if run("--out", again, "--approve", approval, goal, "--holdout", bad) == nil || run("--out", again, "--holdout", bad, "--holdout", goodCases, "--approve", goodApproval, goal) == nil || posts.Load() != 12 {
		t.Fatal("accepted a misplaced or duplicate holdout")
	}
	if badApproval == goodApproval {
		t.Fatal("changed holdout did not invalidate approval")
	}
	for _, options := range [][]string{{"--holdout", bad, "--approve", goodApproval}, {"--approve", goodApproval}, {"--holdout", "", "--approve", approval}, {"--holdout", goodCases, "--approve", approval}} {
		if run(append(append([]string{"--out", again}, options...), goal)...) == nil || out.Len() != 0 || posts.Load() != 12 {
			t.Fatal("approval bypass")
		}
	}
	if err = run("--out", again, "--holdout", bad, "--approve", badApproval, goal); err != errHoldout || strings.Contains(out.String(), "owner-only-result") {
		t.Fatal("released failed holdout", err)
	}
	var withheld struct {
		Action, Mission, PatchSHA256 string
		Holdout                      *holdoutReport
	}
	if json.Unmarshal(out.Bytes(), &withheld) != nil || withheld.Action != "withheld" || withheld.Mission != good.Mission || withheld.PatchSHA256 != good.Digest || withheld.Holdout == nil || withheld.Holdout.Passed == nil || *withheld.Holdout.Passed {
		t.Fatal("failed holdout has no evidence")
	}
	if _, err = os.Stat(again); !os.IsNotExist(err) {
		t.Fatal("released withheld bundle")
	}
	if err = run("--out", again, "--holdout", goodCases, "--approve", goodApproval, goal); err != nil {
		t.Fatal(err)
	}
	var accepted reviewReceipt
	if json.Unmarshal(out.Bytes(), &accepted) != nil || accepted.Holdout == nil || accepted.Holdout.Passed == nil || !*accepted.Holdout.Passed || accepted.Holdout.SHA256 != core.Digest([]byte(privateChecks)) || !accepted.Verified || accepted.Mission != proof.Mission || accepted.CandidateHash != proof.CandidateHash || launched.Load() != 1 || posts.Load() != 16 || downloads.Load() != 8 {
		t.Fatal("acceptance changed the underlying mission")
	}
	t.Run("private_trial", func(t *testing.T) { exerciseTrial(t, client, dir, sub.Base, goal, plan, &launched, &posts, &changed) })
}
