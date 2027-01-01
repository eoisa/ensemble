package core

// GitHubRecord is an administrator's point-in-time comparison input. It
// contains the selected paths and file set digests, never source, test
// cases, conversations, provider credentials or the GitHub App key.
type GitHubRecord struct {
	Scope       Scope          `json:"scope"`
	Mission     string         `json:"mission"`
	Revision    int            `json:"revision"`
	Snapshot    string         `json:"snapshot"`
	Binding     string         `json:"binding"`
	Paths       []string       `json:"paths"`
	Base        GitHubCommit   `json:"base"`
	Commits     []GitHubCommit `json:"commits"`
	RepairLimit int            `json:"repairLimit"`
	Pull        string         `json:"pull"`
	Comment     string         `json:"comment"`
	Record      string         `json:"recordSHA256"`
}

type GitHubCommit struct {
	Commit string `json:"commit"`
	Files  string `json:"filesDigest"`
}

// Digest detects an accidental change to the export. An operator must
// establish the origin separately, just as for a snapshot receipt.
func (r GitHubRecord) Digest() string {
	r.Record = ""
	return fingerprint([]any{"ensemble-github-record-v1", r})
}

func (t *Tx) GitHubRecord(m Mission) (GitHubRecord, error) {
	var zero GitHubRecord
	if !t.Actor.Admin() {
		return zero, ErrDenied
	}
	if m.Mode != Connected || !m.Publish || m.Repairing || m.State != "delivered" || m.Binding == "" || len(m.Repairs) > m.RepairLimit || m.RepairLimit > MaxCorrections {
		return zero, ErrMissing
	}
	selected, err := t.checkedPatch(m)
	if err != nil {
		return zero, err
	}
	steps := t.effects(m.ID)
	if len(steps) != 4 || steps[0].Artifact != selected.patch.ID || steps[0].Verdict != selected.verdict.ID {
		return zero, ErrConflict
	}
	for _, step := range steps {
		if step.State != "confirmed" {
			return zero, ErrConflict
		}
	}
	// Reuse the full lineage check, including each prior failed CI round.
	trace, err := t.Delivery(DeliveryQuery{Reference: steps[3].Reference})
	if err != nil {
		return zero, err
	}
	if trace.Mission != m.ID || trace.Revision != m.Revision || len(trace.Rounds) != len(m.Repairs)+1 {
		return zero, ErrConflict
	}
	source, err := t.sourceRecord(m.Snapshot)
	if err != nil {
		return zero, err
	}
	if !gitDeliveryHead.MatchString(source.Base) || len(source.Files) == 0 || len(source.Files) > 100 {
		return zero, ErrConflict
	}
	result := GitHubRecord{Scope: t.Scope, Mission: m.ID, Revision: m.Revision, Binding: m.Binding, Snapshot: m.Snapshot,
		Paths: source.Paths(), Base: GitHubCommit{source.Base, selected.export.BaseHash}, RepairLimit: m.RepairLimit,
		Pull: steps[1].Reference, Comment: steps[3].Reference}
	for i, round := range trace.Rounds {
		if len(round.Steps) < 3 || round.Change.Base != result.Base.Files || round.Steps[0].Head == "" ||
			(i < len(m.Repairs) && m.Repairs[i].Pull.Reference != result.Pull) {
			return zero, ErrConflict
		}
		result.Commits = append(result.Commits, GitHubCommit{round.Steps[0].Head, round.Change.Hash})
	}
	if result.Commits[len(result.Commits)-1].Files != selected.export.CandidateHash {
		return zero, ErrConflict
	}
	result.Record = result.Digest()
	return result, nil
}
