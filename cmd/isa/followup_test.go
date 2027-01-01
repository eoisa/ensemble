package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/intake"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/publication"
)

func followUpFixture(t *testing.T) ([]string, reviewReceipt, outcomeObservation) {
	t.Helper()
	const base = "../../docs/results/portfolio/return"
	const inputs = "../../examples/intake/"
	read := func(name string) []byte {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var saved struct {
		Receipt json.RawMessage `json:"receipt"`
	}
	var r reviewReceipt
	var o outcomeObservation
	if err := json.Unmarshal(read(base+".json"), &saved); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(saved.Receipt, &r); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(read(inputs+"followup.json"), &o); err != nil {
		t.Fatal(err)
	}
	receipt := filepath.Join(t.TempDir(), "receipt.json")
	if err := os.WriteFile(receipt, saved.Receipt, 0600); err != nil {
		t.Fatal(err)
	}
	return []string{"--receipt-sha256", core.Digest(saved.Receipt), receipt, base + ".bundle", inputs + "portfolio.json", inputs + "followup.json"}, r, o
}

func TestFollowUpComparison(t *testing.T) {
	args, r, o := followUpFixture(t)
	var out bytes.Buffer
	if err := compareFollowUp(args, &out, o.After.Until); err != nil {
		t.Fatal(err)
	}
	var got outcomeComparison
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Selected != "Invitation return" || got.Basis != "owner_reported_observation" || got.Bundle != r.BundleSHA256 ||
		got.Receipt != args[1] || got.Portfolio != r.Selection.Input || len(got.Observation) != 64 || got.Metric != "Workspace reached in 24 hours" ||
		got.ReviewedCommit != o.Commit || got.Period != "period" || len(got.Rows) != 3 || !strings.Contains(got.Limit, "cannot verify deployment") ||
		strings.Contains(out.String(), "week") || strings.Contains(out.String(), "examples/intake/") {
		t.Fatalf("unexpected report %+v", got)
	}
	want := []struct{ group, delta, direction string }{
		{"Invitation return", "7.5309", "higher"},
		{"Workspace setup", "0.0000", "unchanged"},
		{"Profile", "-1.8571", "lower"},
	}
	for i, w := range want {
		row := got.Rows[i]
		if row.Group != w.group || row.Direction != w.direction || row.Difference != w.delta || row.Selected != (i == 0) {
			t.Errorf("row %+v", row)
		}
	}
	row := got.Rows[0]
	if row.Before != (observedCount{253, 405, "62.47%", 2}) || row.After != (observedCount{294, 420, "70.00%", 2}) {
		t.Fatalf("counts %+v", row)
	}
}

func TestFollowUpTime(t *testing.T) {
	_, r, o := followUpFixture(t)
	verdict := o.Before.Until
	if !o.validFor(r.Commit, verdict, verdict, o.After.Until) {
		t.Fatal("valid contiguous period")
	}
	verdict = o.Effective
	if !o.validFor(r.Commit, verdict, verdict, o.After.Until) {
		t.Fatal("valid at verdict")
	}
	for _, bad := range []time.Time{o.Before.Until.Add(-time.Nanosecond), o.Effective.Add(time.Nanosecond)} {
		if o.validFor(r.Commit, bad, bad, o.After.Until) {
			t.Error("allowed impossible verdict")
		}
	}
	var unknown time.Time
	if o.validFor(r.Commit, unknown, unknown, o.After.Until.Add(-time.Nanosecond)) {
		t.Error("allowed unfinished observation")
	}
	for _, bad := range []func(*outcomeObservation){
		func(v *outcomeObservation) { v.Before.From = v.Before.Until },
		func(v *outcomeObservation) { v.Before.Until = v.Effective.Add(time.Second) },
		func(v *outcomeObservation) { v.Effective = v.After.From.Add(time.Second) },
		func(v *outcomeObservation) { v.After.Until = v.After.From },
		func(v *outcomeObservation) { v.Before.From = time.Time{} },
		func(v *outcomeObservation) { v.Commit = r.Parent },
		func(v *outcomeObservation) { v.Version++ },
	} {
		c := o
		bad(&c)
		if c.validFor(r.Commit, unknown, unknown, o.After.Until) {
			t.Error("allowed invalid observation")
		}
	}
}

func TestFollowUpPrecision(t *testing.T) {
	a := project.Rate{Group: "A", Successes: 4500000000000000, Trials: 9000000000000000}
	b := a
	b.Successes--
	if c := changeSinceReview(a, b, "A"); c.Difference != "0.0000" || c.Direction != "lower" {
		t.Errorf("%+v", c)
	}
	if c := changeSinceReview(b, a, "A"); c.Difference != "0.0000" || c.Direction != "higher" {
		t.Errorf("%+v", c)
	}
	c := changeSinceReview(project.Rate{Trials: 1}, project.Rate{Successes: 1, Trials: 2000000}, "A")
	if c.Difference != "0.0001" {
		t.Errorf("halfway %+v", c)
	}
}

func TestFollowUpRejectsOtherEvidence(t *testing.T) {
	args, _, o := followUpFixture(t)
	reject := func(name string, v []string) {
		t.Helper()
		var out bytes.Buffer
		if err := compareFollowUp(v, &out, o.After.Until); err == nil || out.Len() != 0 || strings.Contains(err.Error(), "PRIVATE") {
			t.Errorf("%s unexpectedly returned %q, %v", name, out.String(), err)
		}
	}
	reject("missing input", args[:5])
	for i := range args {
		bad := append([]string{}, args...)
		bad[i] = "PRIVATE"
		reject("wrong argument", bad)
	}
	for i := 2; i < len(args); i++ {
		raw, err := os.ReadFile(args[i])
		if err != nil {
			t.Fatal(err)
		}
		bad := append([]string{}, args...)
		bad[i] = filepath.Join(t.TempDir(), "PRIVATE")
		if err = os.Symlink(filepath.Base(bad[i])+".source", bad[i]); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(bad[i]+".source", raw, 0600); err != nil {
			t.Fatal(err)
		}
		// Match the existing owner's CLI for regular files mounted as symlinks.
		var out bytes.Buffer
		if err := compareFollowUp(bad, &out, o.After.Until); err != nil || out.Len() == 0 {
			t.Fatalf("regular file via link: %v", err)
		}
		bad[i] = filepath.Dir(bad[i])
		reject("directory", bad)
		bad[i] = filepath.Join(bad[i], "PRIVATE")
		altered := append(raw, ' ')
		if i == 5 {
			altered = bytes.Replace(raw, []byte(`"version": 1`), []byte(`"version": 1, "version": 1`), 1)
		}
		if err = os.WriteFile(bad[i]+".changed", altered, 0600); err != nil {
			t.Fatal(err)
		}
		bad[i] += ".changed"
		reject("changed bytes or duplicate key", bad)
	}
	for name, edit := range map[string]func(*reviewReceipt){
		"unverified":        func(r *reviewReceipt) { r.Verified = false },
		"other branch":      func(r *reviewReceipt) { r.Ref = "refs/heads/main" },
		"other bundle":      func(r *reviewReceipt) { r.BundleSHA256 = r.PatchSHA256 },
		"other suite":       func(r *reviewReceipt) { r.Suite = r.PatchSHA256 },
		"count":             func(r *reviewReceipt) { r.Checks++ },
		"score":             func(r *reviewReceipt) { r.Selection.Areas[0].Passed = -1 },
		"selection":         func(r *reviewReceipt) { r.Selection.Selected = "Profile" },
		"baseline":          func(r *reviewReceipt) { r.Selection.Outcome.Rates[0].Trials++ },
		"case":              func(r *reviewReceipt) { r.Selection.Areas[0].Checks.Digest = r.PatchSHA256 },
		"files":             func(r *reviewReceipt) { r.Selection.Areas[0].Files[0].Path = "another.js" },
		"missing portfolio": func(r *reviewReceipt) { r.Selection = nil },
		"incorrect purpose": func(r *reviewReceipt) { r.Selection.Areas[0].Decision = "selected" },
		"failing owner check": func(r *reviewReceipt) {
			ok := false
			r.Holdout = &holdoutReport{SHA256: r.Suite, Passed: &ok, Total: 1}
		},
		"missing results": func(r *reviewReceipt) { r.Fleet = &deliveryResult{Passed: true} },
	} {
		bad, r, _ := followUpFixture(t)
		edit(&r)
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(bad[2], b, 0600); err != nil {
			t.Fatal(err)
		}
		bad[1] = core.Digest(b)
		reject(name, bad)
	}
}

// Keep the connected review offline. Match the archived survey to the pilot
// fixture's one-file scope and use its fake responses for both providers.
func TestFollowUpPilot(t *testing.T) {
	dir := t.TempDir()
	p, r, a, _ := pilotFixture(t, dir)
	fixture, receipt, o := followUpFixture(t)
	raw, err := os.ReadFile(fixture[4])
	if err != nil {
		t.Fatal(err)
	}
	var original intake.Portfolio
	if err = json.Unmarshal(raw, &original); err != nil {
		t.Fatal(err)
	}
	s := receipt.Selection
	s.Checker = p.Split.Checker
	for i := range s.Areas {
		area := &s.Areas[i]
		if area.Group != s.Selected {
			continue
		}
		area.Files = p.Selection.Files
		checks := &original.Areas[i].Checks
		checks.Path, checks.Helpers = area.Files[0].Path, nil
		body, err := json.Marshal(checks)
		if err != nil {
			t.Fatal(err)
		}
		area.Checks.Path = checks.Path
		area.Checks.Digest = core.Digest(body)
	}
	s.Input = core.Digest(pilotWrite(t, dir, "portfolio", original))
	p.Selection.Selection = s
	pilotWrite(t, dir, "selection", p.Selection)
	// The destination check is bound to the full selection, including
	// the portfolio. Issue a matching offline fixture for the changed input.
	cfg, err := config.Read(pilotConfig)
	if err != nil {
		t.Fatal(err)
	}
	before, err := publication.ReviewDestination(t.Context(), cfg, r.GitHub.Scope, p.Selection, "")
	if err != nil {
		t.Fatal(err)
	}
	before.Mode, before.CheckedAt, before.TokenRevoked = "verified", p.Destination.CheckedAt, true
	pilotWrite(t, dir, "destination", before)
	o.Commit = a.Head
	o.Before = observationPeriod{r.Created.Add(-24 * time.Hour), r.Created}
	o.Effective = r.Updated
	o.After = observationPeriod{r.Updated, r.Updated.Add(24 * time.Hour)}
	pilotWrite(t, dir, "after", o)
	var out bytes.Buffer
	run := func(v ...string) error { out.Reset(); return pilotCommand(t.Context(), pilotConfig, v, &out) }
	var plan pilotPlan
	if err = run("pilot-plan", pilotScope, dir, "2000"); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(out.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	pilotWrite(t, dir, "plan", plan)
	args := []string{"pilot-review", pilotScope, dir, r.GitHub.Mission, plan.Plan, r.Record}
	if err = run(args...); err != nil || strings.Contains(out.String(), `"outcomes"`) {
		t.Fatalf("plain review %v", err)
	}
	args = append(args, "--outcomes", filepath.Join(dir, "portfolio.json"), filepath.Join(dir, "after.json"))
	if err = run(args...); err != nil {
		t.Fatal(err)
	}
	var report pilotComparison
	if err = json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	got := report.Outcomes
	if got == nil || got.ReviewedCommit != report.Head || got.ReviewedCommit != o.Commit || got.Plan != plan.Plan || got.Pilot != r.Record || got.Receipt != "" ||
		got.Bundle != "" || got.Selected != s.Selected || got.Portfolio != s.Input || len(got.Rows) != 3 || got.Rows[0].Difference != "7.5309" {
		t.Fatalf("pilot results %+v", got)
	}
	for _, v := range [][]string{args[:7], args[:8], append(append([]string{}, args...), "other"), append(append([]string{}, args[:6]...), "--other", args[7], args[8])} {
		if err = run(v...); err == nil || out.Len() != 0 {
			t.Error("allowed malformed command")
		}
	}
	for _, change := range []func(*outcomeObservation){
		func(c *outcomeObservation) { c.Commit = r.GitHub.Base.Commit },
		func(c *outcomeObservation) { c.Before.Until = r.Created.Add(time.Nanosecond) },
		func(c *outcomeObservation) { c.Effective = r.Updated.Add(-time.Nanosecond) },
		func(c *outcomeObservation) { c.CSV = strings.Replace(c.CSV, "week3", "week1", 1) },
	} {
		c := o
		change(&c)
		pilotWrite(t, dir, "after", c)
		if err = run(args...); err == nil || out.Len() != 0 {
			t.Error("allowed invalid pilot observation")
		}
	}
	pilotWrite(t, dir, "after", o)
	pilotWrite(t, dir, "statement", struct{}{})
	if err = run(args...); err == nil || out.Len() != 0 {
		t.Error("observation bypassed statement matching")
	}
}
