package core

import (
	"fmt"
	"slices"
	"strings"
)

// The same ordered window feeds both the console and read-only replies.
// Limit the indexed proof scan before excluding patches. Never scan a
// large mission back to its first assignment just to fill four positions.
const recentChecksQuery = `SELECT jsonb_build_object('id',id,'passed',data->'passed','verifies',data->'verifies','scores',data->'scores','base',data->'base')
 FROM (
   SELECT id,data,logged_at FROM ensemble.artifacts
   WHERE tenant=$1 AND space=$2 AND mission=$3 AND evidence_revision=$4 AND is_proof
   ORDER BY logged_at DESC,id LIMIT 16
 ) recent WHERE data->>'kind'='verdict' ORDER BY logged_at DESC,id DESC LIMIT 4`

type recentCheck struct {
	ID, Verifies, Base string
	Passed             bool
	Scores             *CheckScores
}

// CheckComparison labels the original once. Each row is an independent
// result against that source, never a change applied to the previous row.
type CheckComparison struct {
	Base     string         `json:"base"`
	Baseline int            `json:"baseline"`
	Total    int            `json:"total"`
	Rows     []CheckedPatch `json:"rows"`
}

type CheckedPatch struct {
	Patch     string `json:"patch"`
	Verdict   string `json:"verdict"`
	Candidate int    `json:"candidate"`
	Passed    bool   `json:"passed"`
}

func canCompareChecks(m Mission) bool {
	return m.Corpus == nil && m.Withheld < m.Revision && (m.Deliverable == "change" || m.Mode == Local && m.LocalModel == "" && m.Deliverable == "")
}

// Reuse the initial page when it contains all records. The indexed
// fallback is needed only for a paginated evidence collection.
func (t *Tx) pageComparison(m Mission, newest []Artifact, more bool) *CheckComparison {
	if more {
		return compareChecks(m, list[recentCheck](t, recentChecksQuery, t.Tenant, t.Space, m.ID, m.Revision))
	}
	var records []recentCheck
	for _, a := range newest {
		if a.Kind == "verdict" {
			records = append(records, recentCheck{ID: a.ID, Verifies: a.Verifies, Base: a.Base, Passed: a.Passed, Scores: a.Scores})
			if len(records) == 4 {
				break
			}
		}
	}
	return compareChecks(m, records)
}

func compareChecks(m Mission, newest []recentCheck) *CheckComparison {
	if len(newest) == 0 || len(newest) > 4 || !canCompareChecks(m) {
		return nil
	}
	var c CheckComparison
	used := map[string]bool{}
	for i, r := range newest {
		s := r.Scores
		if s == nil || !s.Valid(r.Passed) || r.ID == "" || r.Base == "" || r.Verifies == "" || r.ID == r.Verifies ||
			used[r.ID] || used[r.Verifies] || m.Checks != nil && s.Total != m.Checks.Count ||
			m.Candidate == r.Verifies && !r.Passed {
			return nil
		}
		used[r.ID], used[r.Verifies] = true, true
		if i == 0 {
			c.Base, c.Baseline, c.Total = r.Base, s.Baseline, s.Total
		}
		if r.Base != c.Base || s.Baseline != c.Baseline || s.Total != c.Total {
			return nil
		}
		c.Rows = append(c.Rows, CheckedPatch{r.Verifies, r.ID, s.Candidate, r.Passed})
	}
	slices.Reverse(c.Rows)
	return &c
}

func (c *CheckComparison) summary() string {
	if c == nil {
		return ""
	}
	scores := make([]string, 0, len(c.Rows))
	for _, r := range c.Rows {
		scores = append(scores, fmt.Sprintf("%d/%d", r.Candidate, c.Total))
	}
	return fmt.Sprintf("\nOriginal %d/%d · Patches in the same order · %s", c.Baseline, c.Total, strings.Join(scores, " → "))
}
