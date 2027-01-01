package core

import "time"

// PilotRecord joins publication, verification and the entire mission's
// spending in one read transaction. No patch, prompt, statement, token,
// user identity or private example belongs in the export.
type PilotRecord struct {
	SinglePilot     bool         `json:"singlePilot,omitempty"`
	Preview         string       `json:"previewId,omitempty"`
	Version         int          `json:"version"`
	GitHub          GitHubRecord `json:"github"`
	Usage           UsageReport  `json:"usage"`
	SourceReview    string       `json:"sourceReview,omitempty"`
	Budget          int64        `json:"budgetMicros"`
	Checks          *CheckScores `json:"checks,omitempty"`
	EachFileChecked bool         `json:"eachFileChecked,omitempty"`
	OwnerChecked    bool         `json:"ownerChecksPassed"`
	Created         time.Time    `json:"created"`
	Updated         time.Time    `json:"updated"`
	Record          string       `json:"pilotSHA256"`
}

func (r PilotRecord) Digest() string {
	r.Record = ""
	return fingerprint([]any{"ensemble-pilot-v1", r})
}

// A digest can detect accidental edits. Establish the origin and retain
// the expected digest independently. Comparability is a separate check.
// An operator still needs a record when billing is outstanding.
func (r PilotRecord) Consistent() bool {
	g, u := r.GitHub, r.Usage
	if r.Version != 1 || r.Record != r.Digest() || g.Record != g.Digest() || !u.Consistent() ||
		g.Mission != u.Mission || g.Revision != u.Revision || g.Scope != u.Scope || u.State != "delivered" ||
		!ValidID(g.Snapshot) || !usageHash(g.Binding) || len(g.Commits) < 1 || len(g.Commits) > MaxCorrections+1 ||
		r.Created.IsZero() || r.Updated.Before(r.Created) || r.Budget < u.Spent || r.Budget-u.Spent < u.Held ||
		r.Preview != "" && (!usageHash(r.Preview) || g.Revision != 1) ||
		r.SourceReview != "" && !usageHash(r.SourceReview) || r.OwnerChecked && r.SourceReview == "" || r.EachFileChecked && !r.OwnerChecked ||
		r.Checks != nil && !r.Checks.Valid(true) {
		return false
	}
	return true
}

func (t *Tx) PilotRecord(m Mission) (PilotRecord, error) {
	var zero PilotRecord
	// GitHubRecord checks the operator, four confirmed effects, selected
	// patch and every correction before any account data is read.
	g, err := t.GitHubRecord(m)
	if err != nil {
		return zero, err
	}
	if !releasePassed(m, t.effects(m.ID)) {
		return zero, ErrConflict
	}
	selected, err := t.checkedPatch(m)
	if err != nil {
		return zero, err
	}
	u, err := t.AccountUsage(m)
	if err != nil {
		return zero, err
	}
	r := PilotRecord{SinglePilot: m.SinglePilot, Version: 1, Preview: m.PreviewID, GitHub: g, Usage: u, SourceReview: m.SourceReview, Budget: m.Budget,
		Checks: selected.verdict.Scores, OwnerChecked: m.RequireHoldout, EachFileChecked: m.RequireEachFile, Created: m.Created.UTC(), Updated: m.Updated.UTC()}
	r.Record = r.Digest()
	if !r.Consistent() {
		return zero, ErrConflict
	}
	return r, nil
}
