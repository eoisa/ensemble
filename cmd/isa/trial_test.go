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
	"sync/atomic"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
)

func TestTrialInput(t *testing.T) {
	c := trialCase{ID: "first", Commit: strings.Repeat("a", 40), Goal: "Improve the checklist", Plan: "plan.json", Holdout: "hidden.json"}
	makeSuite := func(tests ...trialCase) []byte {
		b, _ := json.Marshal(trialSuite{Version: 1, Study: "check", Cases: tests})
		return b
	}
	if _, err := parseSuite(makeSuite(c)); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*trialCase){
		func(c *trialCase) { c.ID = "../other" },
		func(c *trialCase) { c.Commit = "HEAD" },
		func(c *trialCase) { c.Goal = " " },
		func(c *trialCase) { c.Plan = "/abs.json" },
		func(c *trialCase) { c.Holdout = "../owner.json" },
		func(c *trialCase) { c.Holdout = c.Plan },
		func(c *trialCase) { c.Holdout = "" },
		func(c *trialCase) { c.Plan = "" },
		func(c *trialCase) { c.Portfolio = "portfolio.json" },
	} {
		fresh := c
		change(&fresh)
		if _, err := parseSuite(makeSuite(fresh)); err == nil {
			t.Fatal("bad case accepted", fresh)
		}
	}
	for _, raw := range [][]byte{makeSuite(), makeSuite(c, c), append([]byte(`{"version":1,`), makeSuite(c)[1:]...), append([]byte(`{"unknown":"private",`), makeSuite(c)[1:]...)} {
		if _, err := parseSuite(raw); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("bad suite", err)
		}
	}
	args := []string{"--repo", "R", "--suite", "S", "--out", "O"}
	if _, err := parseTrial(args); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]string{nil, args[:4], append(args, "extra"), append(args, "--out", "x"), append(args, "--approve", ""), append(args, "--publish", "true")} {
		if _, err := parseTrial(bad); err == nil {
			t.Fatal("bad flags", bad)
		}
	}
}

func exerciseTrial(t *testing.T, c apiClient, repo, base, goal string, plan []byte, launched, posts *atomic.Int32, changed *atomic.Bool) {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, b []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("plan.json", plan)
	write("owner.json", []byte(failChecks()))
	test := trialCase{ID: "checklist", Commit: base, Goal: goal, Plan: "plan.json", Holdout: "owner.json", TeamOnly: true}
	raw, _ := json.Marshal(trialSuite{1, "study", []trialCase{test}})
	write("requests.json", raw)
	var out bytes.Buffer
	run := func(dest, pin string) error {
		out.Reset()
		args := []string{"--repo", repo, "--suite", filepath.Join(dir, "requests.json"), "--out", filepath.Join(dir, dest)}
		if pin != "" {
			args = append(args, "--approve", pin)
		}
		return c.trial(t.Context(), args, &out, io.Discard)
	}
	n, a := posts.Load(), launched.Load()
	preview := func(dest string) trialPlan {
		t.Helper()
		if err := run(dest, ""); err != nil {
			t.Fatal(err)
		}
		var p trialPlan
		if json.Unmarshal(out.Bytes(), &p) != nil || p.Requests != 1 || p.Limit != core.DeviceCalls || len(p.Cases) != 1 || p.Cases[0].Owner == nil || p.Cases[0].Owner.Total != 5 || len(p.Approval) != 64 || strings.Contains(out.String(), "owner-only-result") || strings.Contains(out.String(), dir) {
			t.Fatal("review disclosed examples or lost scope")
		}
		if _, err := os.Stat(filepath.Join(dir, dest)); !os.IsNotExist(err) {
			t.Fatal("preview created output")
		}
		return p
	}
	p := preview("trial")
	t.Run("stops", func(t *testing.T) { exerciseTrialStops(t, *p.Cases[0].Solve) })
	changed.Store(true)
	if run("trial", p.Approval) == nil {
		t.Fatal("approved in another workspace")
	}
	changed.Store(false)
	write("owner.json", []byte(privateChecks))
	if run("trial", p.Approval) == nil || posts.Load() != n {
		t.Fatal("private cases changed")
	}
	write("owner.json", []byte(failChecks()))
	if run("lost", p.Approval) == nil || launched.Load() != a+1 || posts.Load() != n+2 {
		t.Fatal("first response not lost")
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	report := func(dest string) trialReport {
		var r trialReport
		if json.Unmarshal(read(dest+"/report.json"), &r) != nil || len(r.Cases) != 1 {
			t.Fatal("bad report")
		}
		return r
	}
	if r := report("lost"); r.Complete || r.Unassessed != 1 || r.Cases[0].Status != "unconfirmed" {
		t.Fatal("lost response counted", r)
	}
	if run("withheld", p.Approval) == nil || posts.Load() != n+4 || launched.Load() != a+1 {
		t.Fatal("wrong recovery")
	}
	if r := report("withheld"); !r.Complete || r.Withheld != 1 || r.AllAccepted || r.Cases[0].Candidate == nil || *r.Cases[0].Candidate >= r.Cases[0].Examples || r.Cases[0].Bundle != "" {
		t.Fatal("failed holdout", r)
	}
	if _, err := os.Stat(filepath.Join(dir, "withheld/case-01.bundle")); !os.IsNotExist(err) {
		t.Fatal("exported a failure")
	}
	write("owner.json", []byte(privateChecks))
	revised := preview("accepted")
	if revised.Approval == p.Approval || revised.Cases[0].Solve.Approval != p.Cases[0].Solve.Approval {
		t.Fatal("owner checks affected service identity")
	}
	if err := run("accepted", revised.Approval); err != nil {
		t.Fatal(err)
	}
	r := report("accepted")
	row := r.Cases[0]
	if !r.Complete || !r.AllAccepted || r.Accepted != 1 || row.Candidate == nil || *row.Candidate != 5 || row.Receipt != core.Digest(read("accepted/case-01.json")) || row.Bundle != core.Digest(read("accepted/case-01.bundle")) || row.Mission != report("withheld").Cases[0].Mission || launched.Load() != a+1 || posts.Load() != n+6 {
		t.Fatal("did not reuse and regrade", r)
	}
	if run("accepted", revised.Approval) == nil || posts.Load() != n+6 {
		t.Fatal("overwrote a trial")
	}
	pin := core.Digest(read("accepted/report.json"))
	replay := func(pin string, options ...string) error {
		out.Reset()
		args := []string{"--repo", repo, "--suite", filepath.Join(dir, "requests.json"), "--results", filepath.Join(dir, "accepted"), "--report-sha256", pin}
		return trialReplay(t.Context(), append(args, options...), &out)
	}
	if err := replay(pin); err != nil || !strings.Contains(out.String(), `"replayed":1`) || !strings.Contains(out.String(), `"privateExamples":5`) {
		t.Fatal("offline replay", err)
	}
	if strings.Contains(out.String(), `"fileChecks"`) {
		t.Fatal("unexpected file review")
	}
	if err := replay(pin, "--check-files"); err != nil {
		t.Fatal("review changed files", err)
	}
	var inspected struct {
		Checks []omissionReview `json:"fileChecks"`
	}
	if json.Unmarshal(out.Bytes(), &inspected) != nil || len(inspected.Checks) != 1 || inspected.Checks[0].Patch != row.Patch || len(inspected.Checks[0].Files) != 1 || inspected.Checks[0].Files[0].Protected || inspected.Checks[0].Files[0].Private != nil || inspected.Checks[0].Files[0].StillPasses {
		t.Fatal("omitting only change should reproduce the baseline")
	}
	if replay(pin, "--check-files", "--check-files") == nil || out.Len() != 0 {
		t.Fatal("duplicate flag")
	}
	if replay(core.Digest(raw)) == nil || out.Len() > 0 {
		t.Fatal("unreviewed report")
	}
	for _, file := range []string{"accepted/case-01.json", "accepted/case-01.patch", "accepted/case-01.bundle", "accepted/plan.json", "accepted/report.json", "requests.json", "owner.json"} {
		saved := read(file)
		write(file, []byte("{}"))
		if replay(pin) == nil || out.Len() > 0 {
			t.Fatal("accepted changed evidence", file)
		}
		write(file, saved)
	}
	if posts.Load() != n+6 {
		t.Fatal("offline replay posted to server")
	}
}

func exerciseTrialStops(t *testing.T, first solvePreview) {
	t.Helper()
	mid := [2]string{core.ID("mission"), core.ID("mission")}
	source := core.ID("src")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enc := json.NewEncoder(w)
		binding := core.DeviceBinding(first.Checker)
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/overview":
			_ = enc.Encode(map[string]any{"tenant": first.Tenant, "workspace": core.Workspace{ID: first.Workspace}, "actor": core.Member{ID: first.Actor, Role: "admin"}, "demo": true, "device": true, "deviceBinding": binding})
		case "POST /v1/workspaces/product/snapshots":
			_ = enc.Encode(core.Receipt{ID: source})
		case "POST /v1/workspaces/product/missions":
			i := int(requests.Add(1)) - 1
			if i >= len(mid) {
				t.Error("ran past pause")
				http.Error(w, "", 403)
				return
			}
			_ = enc.Encode(core.Receipt{ID: mid[i]})
		case "GET /v1/missions/" + mid[0], "GET /v1/missions/" + mid[1]:
			id := strings.TrimPrefix(r.URL.Path, "/v1/missions/")
			state := "blocked"
			if id == mid[1] {
				state = "paused"
			}
			_ = enc.Encode(core.Detail{Mission: core.Mission{ID: id, Owner: first.Actor, Snapshot: source, Goal: first.Goal, Revision: 1, LocalModel: core.DeviceModel, Mode: core.Local, Deliverable: "change", Binding: binding, TeamOnly: true, Forum: true, State: state, DeviceTurns: 3}})
		default:
			t.Error("unexpected request")
		}
	}))
	defer server.Close()
	c := apiClient{server.URL, first.Workspace, "fake"}
	plan := trialPlan{Requests: 3, Cases: []trialJob{{ID: "ineligible", NoChange: &first.Source}}}
	for _, name := range []string{"blocked", "paused", "later"} {
		p, err := c.previewSolve(t.Context(), first.Source, first.Goal, name, true)
		if err != nil {
			t.Fatal(err)
		}
		plan.Cases = append(plan.Cases, trialJob{ID: name, Solve: &p, data: []byte("{}")})
	}
	var out bytes.Buffer
	err := c.runTrial(t.Context(), trialOptions{out: t.TempDir()}, plan, &out, io.Discard)
	var r trialReport
	if err == nil || json.Unmarshal(out.Bytes(), &r) != nil || r.Complete || r.AllAccepted || r.Stopped != 1 || r.NoChange != 1 || r.Unassessed != 2 || r.Turns != 6 || requests.Load() != 2 || len(r.Cases) != 4 || r.Cases[2].State != "paused" || r.Cases[3].Status != "pending" {
		t.Fatal("miscounted stops", r, err)
	}
}
