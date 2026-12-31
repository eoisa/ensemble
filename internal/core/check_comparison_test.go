package core

import (
	"strings"
	"testing"
)

func TestCheckComparisonBounds(t *testing.T) {
	mission := Mission{Revision: 2, Deliverable: "change", Candidate: "b"}
	input := func() []recentCheck {
		return []recentCheck{
			{ID: "vb", Verifies: "b", Base: "source1", Scores: &CheckScores{78, 84, 84}, Passed: true},
			{ID: "va", Verifies: "a", Base: "source1", Scores: &CheckScores{78, 72, 84}},
		}
	}
	ok := compareChecks(mission, input())
	if ok == nil || len(ok.Rows) != 2 || ok.Rows[0].Patch != "a" || ok.Rows[1].Patch != "b" || !strings.Contains(ok.summary(), "72/84 → 84/84") {
		t.Fatal(ok)
	}
	mutations := []func(*Mission, []recentCheck){
		func(m *Mission, _ []recentCheck) { m.Withheld = 2 },
		func(m *Mission, _ []recentCheck) { m.Deliverable = "report" },
		func(m *Mission, _ []recentCheck) { m.Candidate = "a" },
		func(_ *Mission, r []recentCheck) { r[1].Scores = nil },
		func(_ *Mission, r []recentCheck) { r[1].Scores.Total = 85 },
		func(_ *Mission, r []recentCheck) { r[1].Scores.Baseline = 77 },
		func(_ *Mission, r []recentCheck) { r[1].Base = "source2" },
		func(_ *Mission, r []recentCheck) { r[1].ID = r[0].Verifies },
		func(_ *Mission, r []recentCheck) { r[1].Verifies = r[0].Verifies },
		func(_ *Mission, r []recentCheck) { r[0].Passed = false },
		func(_ *Mission, r []recentCheck) { r[1].Scores.Candidate = -1 },
	}
	for i, mutate := range mutations {
		m, r := mission, input()
		mutate(&m, r)
		if compareChecks(m, r) != nil {
			t.Fatalf("invalid comparison %d", i)
		}
	}
}

func TestCheckComparisonBeyondFirstPage(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 5*Micro, false)
	var selected, earlier string
	for i, n := range []int{72, 84} {
		mustWrite(t, s, p, func(tx *Tx) error {
			m, e := tx.Mission(id)
			if e != nil {
				return e
			}
			patch := ID("artifact")
			tx.save("artifacts", patch, Artifact{ID: patch, Mission: id, Revision: 1, Kind: "patch", Base: "source", Created: tx.Now}, id)
			proof := ID("artifact")
			tx.save("artifacts", proof, Artifact{ID: proof, Mission: id, Revision: 1, Kind: "verdict", Base: "source", Verifies: patch, Scores: &CheckScores{78, n, 84}, Passed: i == 1, Created: tx.Now}, id)
			if i == 1 {
				m.Candidate = patch
				selected = proof
				tx.putMission(&m)
			} else {
				earlier = patch
			}
			return tx.failure
		})
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		for range EvidencePageSize + 3 {
			extra := ID("artifact")
			tx.save("artifacts", extra, Artifact{ID: extra, Mission: id, Revision: 1, Created: tx.Now, Kind: "finding"}, id)
		}
		later := ID("artifact")
		tx.save("artifacts", later, Artifact{ID: later, Mission: id, Revision: 2, Created: tx.Now, Kind: "verdict", Passed: true}, id)
		return tx.failure
	})
	d := inspect(t, s, p, id)
	c := d.CheckComparison
	if c == nil || len(c.Rows) != 2 || c.Rows[0].Patch != earlier || c.Rows[1].Verdict != selected || d.Artifacts[0].Kind != "finding" || d.Next["artifacts"] == "" {
		t.Fatal("missing comparison", c, d.Mission.Deliverable)
	}
	for _, prompt := range []string{"Which attempts failed?", "Compare the patches.", "Which changes regressed?"} {
		q := questionAnswer(t, s, p, id, Question{Revision: 1, Text: prompt})
		if !strings.Contains(q.Text, "Original 78/84") || !strings.Contains(q.Text, "72/84 → 84/84") {
			t.Fatal(q.Text)
		}
	}
}
