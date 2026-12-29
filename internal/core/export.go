package core

type PatchExport struct {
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
	if m.State != "delivered" || m.Candidate == "" || m.Withheld >= m.Revision || !t.sourcesClear(m) || t.openIncident(id) {
		return PatchExport{}, ErrMissing
	}
	a, v, err := t.candidate(m, m.Candidate)
	if err != nil {
		return PatchExport{}, ErrConflict
	}
	base, err := t.Snapshot(m.Snapshot)
	if err != nil || base.Hash() != a.Base {
		return PatchExport{}, ErrConflict
	}
	next, diff, err := base.Apply(a.Edits)
	if err != nil || diff == "" || next.Hash() != a.Hash {
		return PatchExport{}, ErrConflict
	}
	return PatchExport{Mission: id, Revision: m.Revision, Snapshot: m.Snapshot, Candidate: a.ID, Verdict: v.ID, BaseHash: a.Base, CandidateHash: a.Hash, Digest: Digest([]byte(diff)), Diff: diff}, nil
}
