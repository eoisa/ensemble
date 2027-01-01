package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/intake"
)

func sealComparison(t *testing.T, p *solvePreview) {
	t.Helper()
	p.Approval = ""
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	p.Approval = core.Digest(b)
}

func comparisonFixture(t *testing.T, study, mission, origin string) savedTrial {
	t.Helper()
	c := trialCase{ID: "first", Commit: strings.Repeat("3", 40), Goal: "Improve the first visit", Plan: "first.json", Holdout: "extra.json"}
	p := solvePreview{Version: 1, Origin: origin, Source: intake.Receipt{Base: c.Commit}, Goal: c.Goal, Profile: core.DeviceModel, Checker: "guest", Tenant: "north", Workspace: "product", Actor: "alex", RunID: "trial-" + core.Digest([]byte(study+"\nfirst")), CallLimit: core.DeviceCalls}
	sealComparison(t, &p)
	return savedTrial{
		suite:  trialSuite{Study: study, Cases: []trialCase{c}},
		plan:   trialPlan{Cases: []trialJob{{ID: "first", Solve: &p, Owner: &holdoutReport{SHA256: "examples"}}}, Requests: 1, Limit: p.CallLimit},
		report: trialReport{Complete: true, Planned: 1, Stopped: 1, Cases: []trialResult{{ID: "first", Status: "stopped", State: "blocked", Mission: "mission_" + strings.Repeat(mission, 26)}}},
	}
}

func TestMatchTrials(t *testing.T) {
	a := comparisonFixture(t, "one", "a", "http://127.0.0.1:8001")
	fresh := func() savedTrial { return comparisonFixture(t, "two", "b", "http://127.0.0.1:8002") }
	if err := matchTrials(a, fresh()); err != nil {
		t.Fatal(err)
	}
	if err := matchTrials(a, a); !errors.Is(err, errTrialReuse) {
		t.Fatal("recovered mission was counted twice")
	}
	for k, change := range []func(*savedTrial){
		func(z *savedTrial) { z.report.Complete = false },
		func(z *savedTrial) { z.report.Cases[0].Turns = -1 },
		func(z *savedTrial) { z.report.Cases[0].Turns = core.DeviceCalls + 1 },
		func(z *savedTrial) { z.suite.Cases[0].Goal = "new" },
		func(z *savedTrial) { z.plan.Cases[0].Owner.SHA256 = "different" },
		func(z *savedTrial) { z.plan.Cases[0].Solve.Workspace = "other" },
		func(z *savedTrial) { z.plan.Cases[0].Solve.Actor = "someone" },
		func(z *savedTrial) { z.plan.Cases[0].Solve.TeamOnly = true },
		func(z *savedTrial) { z.plan.Cases[0].Solve.Checker = "other" },
		func(z *savedTrial) { z.plan.Cases[0].Solve.Profile = "isa-qwen3-4b" },
		func(z *savedTrial) { z.plan.Cases[0].Solve.CallLimit++ },
		func(z *savedTrial) { z.plan.Cases[0].Solve.Source.Base = "changed" },
		func(z *savedTrial) { z.plan.Cases[0].Solve.RunID = "guessed" },
		func(z *savedTrial) { z.plan.Cases[0].NoChange = &intake.Receipt{} },
	} {
		z := fresh()
		change(&z)
		sealComparison(t, z.plan.Cases[0].Solve)
		if err := matchTrials(a, z); !errors.Is(err, errTrialPair) {
			t.Fatalf("change %d slipped through: %v", k, err)
		}
	}
	z := fresh()
	z.plan.Cases[0].Solve.Origin = "changed after approval"
	if matchTrials(a, z) == nil {
		t.Fatal("stale seal")
	}
}

func TestCompareTrialCoverage(t *testing.T) {
	a := savedTrial{report: trialReport{Accepted: 2, Turns: 42, Cases: []trialResult{
		{ID: "a", Status: "accepted", Patch: "old"}, {ID: "b", Status: "stopped"}, {ID: "c", Status: "accepted"}, {ID: "d", Status: "withheld"}, {ID: "e", Status: "no_change"},
	}}}
	b := savedTrial{report: trialReport{Accepted: 2, Turns: 64, Cases: []trialResult{
		{ID: "a", Status: "accepted", Patch: "new"}, {ID: "b", Status: "accepted"}, {ID: "c", Status: "withheld"}, {ID: "d", Status: "stopped"}, {ID: "e", Status: "no_change"},
	}}}
	r := compareResults(a, b)
	if r.Gained != 1 || r.Lost != 1 || r.Retained != 1 || r.Unresolved != 1 || r.NoChange != 1 || *r.Before.PerDelivery != 21 || *r.After.PerDelivery != 32 || *r.Cases[0].SamePatch || r.Cases[3].SamePatch != nil || r.Cases[2].Change != "lost" {
		t.Fatal(r)
	}
	if compareResults(savedTrial{}, savedTrial{}).After.PerDelivery != nil {
		t.Fatal("invented rate")
	}
}

func TestCompareWithheld(t *testing.T) {
	dir := t.TempDir()
	n, ok := 2, false
	g := holdoutGroup{Name: "one", Total: 3, Baseline: 1}
	want := holdoutReport{SHA256: "owner", Total: 3, Rule: "all", Groups: []holdoutGroup{g}}
	row := trialResult{Mission: "mission_" + strings.Repeat("a", 26), Examples: 3, Baseline: 1, Candidate: &n, State: "delivered", Status: "withheld"}
	g.Candidate = &n
	h := want
	h.Passed = &ok
	h.Groups = []holdoutGroup{g}
	store := func() {
		raw, err := json.Marshal(map[string]any{"action": "withheld", "mission": row.Mission, "patchSHA256": strings.Repeat("a", 64), "holdout": h})
		if err != nil || os.WriteFile(filepath.Join(dir, "case-01.json"), raw, 0600) != nil {
			t.Fatal("write")
		}
		row.Receipt = core.Digest(raw)
	}
	store()
	if !matchesWithheld(dir, 0, row, want) {
		t.Fatal("missed receipt")
	}
	ok = true
	store()
	if matchesWithheld(dir, 0, row, want) {
		t.Fatal("accepted passing result as withheld")
	}
	ok = false
	h.SHA256 = "different"
	store()
	if matchesWithheld(dir, 0, row, want) {
		t.Fatal("accepted changed owner")
	}
	h.SHA256 = want.SHA256
	n = 3
	store()
	if matchesWithheld(dir, 0, row, want) {
		t.Fatal("accepted inconsistent grade")
	}
}

func TestCompareSyntax(t *testing.T) {
	for _, args := range [][]string{nil, {"--repo", "x", "--repo", "y"}, {"--after-suite"}, {"--input", "/irrelevant"}, {"--repo", ""}} {
		var buf bytes.Buffer
		if trialCompare(t.Context(), args, &buf) == nil || buf.Len() > 0 {
			t.Fatal("unexpected comparison")
		}
	}
}

func TestMissionDurations(t *testing.T) {
	empty := missionDurations([]trialResult{{Status: "no_change"}})
	if empty.Missions != 0 || empty.Median != nil || empty.PerAcceptance != nil || empty.P95 != nil {
		t.Fatal(empty)
	}
	three := []trialResult{{Status: "stopped", Millis: 400}, {Status: "withheld", Millis: 0}, {Status: "stopped", Millis: 321}}
	d := missionDurations(three)
	if d.Missions != 3 || d.Sum != 721 || *d.Median != 321 || d.PerAcceptance != nil || d.P95 != nil {
		t.Fatal(d)
	}
	four := append(three, trialResult{Status: "accepted", Millis: 10}, trialResult{Status: "no_change"})
	d = missionDurations(four)
	if d.Missions != 4 || d.Sum != 731 || d.Accepted != 10 || d.Stopped != 721 || d.Withheld != 0 ||
		*d.Median != 165.5 || *d.PerAcceptance != 731 || d.P95 != nil {
		t.Fatal(d)
	}
	var sample []trialResult
	for i := 1; i <= 32; i++ {
		sample = append(sample, trialResult{Status: "withheld", Millis: int64(i)})
		e := missionDurations(sample)
		if i < 20 && e.P95 != nil || i >= 20 && (e.P95 == nil || *e.P95 != int64(i-1)) {
			t.Fatalf("unexpected rank for %d samples", i)
		}
	}
	for i := range sample {
		sample[i].Millis = maxMissionMillis
	}
	g := missionDurations(sample)
	if g.Sum != 32*maxMissionMillis || g.Sum <= 0 || *g.P95 != maxMissionMillis || *g.Median != float64(maxMissionMillis) || g.Withheld != g.Sum {
		t.Fatal(g)
	}
}

func TestCompareDurationsBoundToEachRun(t *testing.T) {
	a := comparisonFixture(t, "one", "a", "http://127.0.0.1:8001")
	b := comparisonFixture(t, "two", "b", "http://127.0.0.1:8002")
	a.report.Cases[0].Millis = 450
	b.report.Cases[0].Millis = 870
	if err := matchTrials(a, b); err != nil {
		t.Fatal(err)
	}
	c := compareResults(a, b)
	if c.Cases[0].BeforeMillis != 450 || c.Cases[0].AfterMillis != 870 || c.Before.Time.Sum != 450 || c.After.Time.Sum != 870 {
		t.Fatal(c)
	}
	for _, bad := range []int64{-1, maxMissionMillis + 1} {
		b.report.Cases[0].Millis = bad
		if !errors.Is(matchTrials(a, b), errTrialPair) {
			t.Fatalf("invalid duration %d", bad)
		}
	}
}
