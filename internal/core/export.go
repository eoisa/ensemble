package core

import (
	"slices"

	"github.com/eoisa/isa-harness/internal/project"
)

type PatchExport struct {
	ReviewHash    string `json:"reviewHash,omitempty"`
	Mission       string `json:"mission"`
	Revision      int    `json:"revision"`
	Snapshot      string `json:"snapshot"`
	Candidate     string `json:"candidate"`
	Verdict       string `json:"verdict"`
	BaseHash      string `json:"baseHash"`
	CandidateHash string `json:"candidateHash"`
	Digest        string `json:"digest"`
	Diff          string `json:"diff"`
}

// SelectedPatch rechecks the recorded decision and renders a fresh patch
// from the exact base and accepted edits. An old display diff is never an
// authority on the file bytes. There is no client-selected artifact ID.
func (t *Tx) SelectedPatch(id string) (PatchExport, error) {
	m, err := t.Mission(id)
	if err != nil {
		return PatchExport{}, err
	}
	checked, err := t.checkedPatch(m)
	return checked.export, err
}

// ReviewPatch keeps the verifier timestamp separate from the durable patch
// pin. Existing delivery commands must keep resolving to the same receipt.
type ReviewPatch struct {
	PatchExport
	VerdictUnix int64 `json:"verdictUnix"`
}

func (t *Tx) ReviewPatch(id string) (ReviewPatch, error) {
	m, err := t.Mission(id)
	if err != nil {
		return ReviewPatch{}, err
	}
	checked, err := t.checkedPatch(m)
	if err != nil {
		return ReviewPatch{}, err
	}
	if checked.verdict.Created.IsZero() {
		return ReviewPatch{}, ErrConflict
	}
	return ReviewPatch{PatchExport: checked.export, VerdictUnix: checked.verdict.Created.Unix()}, nil
}

type checkedSelection struct {
	export         PatchExport
	patch, verdict Artifact
}

// Call only after authorizing the mission in this transaction. The plan
// view must match the export even when both artifacts have paged out.
func (t *Tx) checkedPatch(m Mission) (checkedSelection, error) {
	if m.Verifies != nil || m.State != "delivered" || m.Candidate == "" || m.Withheld >= m.Revision || !t.sourcesClear(m) || t.openIncident(m.ID) {
		return checkedSelection{}, ErrMissing
	}
	a, v, err := t.candidate(m, m.Candidate)
	if err != nil || a.ID != m.Candidate || v.ID == "" {
		return checkedSelection{}, ErrConflict
	}
	base, err := t.sourceRecord(m.Snapshot)
	if err != nil || base.Hash() != a.Base {
		return checkedSelection{}, ErrConflict
	}
	next, diff, err := base.Apply(a.Edits)
	if err != nil || diff == "" || next.Hash() != a.Hash {
		return checkedSelection{}, ErrConflict
	}
	var review string
	if m.Checks != nil {
		info, err := base.Checks.Inspect(base.Snapshot)
		if err != nil || info != *m.Checks || !slices.Equal(base.Checks.Helpers, m.Helpers) {
			return checkedSelection{}, ErrConflict
		}
		review = project.ReviewHash(base.Snapshot, info, base.Baselines)
	}
	export := PatchExport{ReviewHash: review, Mission: m.ID, Revision: m.Revision, Snapshot: m.Snapshot, Candidate: a.ID, Verdict: v.ID, BaseHash: a.Base, CandidateHash: a.Hash, Digest: Digest([]byte(diff)), Diff: diff}
	return checkedSelection{export, a, v}, nil
}
