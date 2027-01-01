package core

import "time"

// HoldoutReceipt stores a decision on the branch effect. This is a trusted
// publisher receipt. It cannot be submitted by a model or the HTTP client.
// The binding already pins the complete worker and GitHub configuration.
type HoldoutReceipt struct {
	Attempt string    `json:"attempt"`
	Checked string    `json:"checked"`
	Passed  bool      `json:"passed"`
	At      time.Time `json:"at"`
}

func holdoutSubject(m Mission, e Effect) string {
	kind := "owner-examples-v1"
	if m.RequireEachFile {
		kind = "owner-file-omission-v1"
	}
	return fingerprint([]any{kind, m.Binding, m.SourceReview, m.Snapshot, m.ID, m.Revision, e.ID, e.Artifact, e.Verdict, e.Round})
}

// The proof is shared by the four steps of exactly one publication
// round. A new CI correction has new artifact and verdict IDs. Resuming
// an already written branch retains the proof for its read-back.
func releasePassed(m Mission, steps []Effect) bool {
	if !m.RequireHoldout {
		return !m.RequireEachFile
	}
	if m.Mode != Connected || !m.Publish || m.Binding == "" || m.SourceReview == "" || len(steps) != len(publicationTargets) {
		return false
	}
	branch := steps[0]
	h := branch.Holdout
	if h == nil || !h.Passed || h.At.IsZero() || h.Attempt == "" || h.Checked != holdoutSubject(m, branch) || branch.Artifact != m.Candidate || branch.Verdict == "" {
		return false
	}
	for i, step := range steps {
		if step.Target != publicationTargets[i] || step.Round != len(m.Repairs) || step.Mission != m.ID || step.Revision != m.Revision || step.Artifact != branch.Artifact || step.Verdict != branch.Verdict {
			return false
		}
	}
	return true
}

func (d Dispatch) CheckingHoldout() bool {
	e := d.Effect
	return d.Mission.RequireHoldout && !d.Reconcile && e.State == "checking" && e.Target == "1-branch" &&
		e.Mission == d.Mission.ID && e.Revision == d.Mission.Revision && d.Mission.Generation == e.Generation &&
		e.Round == len(d.Mission.Repairs) && e.Holdout == nil && e.Artifact == d.Candidate.ID && e.Artifact == d.Mission.Candidate && e.Verdict == d.Verdict.ID && e.Attempt != ""
}

func (d Dispatch) ReleasePassed() bool {
	return d.Effect.State != "checking" && releasePassed(d.Mission, d.Steps)
}

// Only the result on the selected patch is persisted. Keep all example
// names, arguments, answers, scores and paths out of the activity record.
func (d Dispatch) HoldoutDecision(passed bool) Result {
	return Result{Holdout: &HoldoutReceipt{Attempt: d.Effect.Attempt, Checked: holdoutSubject(d.Mission, d.Effect), Passed: passed}}
}

func (t *Tx) confirmHoldout(d Dispatch, m Mission, e Effect, r Result) error {
	if !d.CheckingHoldout() || !m.RequireHoldout || e.State != "checking" || m.State != "publishing" ||
		m.Generation != e.Generation || !t.Now.Before(e.Until) || m.CheckOnly != "" || m.Binding != d.Mission.Binding ||
		m.Candidate != e.Artifact || holdoutSubject(m, e) != holdoutSubject(d.Mission, d.Effect) {
		return ErrStale
	}
	if _, _, ok := t.validEffect(m, e); !ok {
		return ErrDenied
	}
	attempt := e.Attempt
	e.Attempt, e.DispatchDigest, e.Until = "", "", time.Time{}
	e.State = "failed"
	e.Detail = "Owner checks unavailable. No GitHub request was made for this candidate."
	if v := r.Holdout; v != nil {
		if fingerprint(r) != fingerprint(d.HoldoutDecision(v.Passed)) {
			return ErrDenied
		}
		receipt := *v
		receipt.At = t.Now
		e.Holdout = &receipt
		if receipt.Passed {
			e.State = "pending"
			e.Detail = "Owner checks passed for the selected change"
		} else {
			e.Detail = "Owner checks rejected this change before GitHub contact. A different change requires a new mission."
		}
	}
	t.save("effects", e.ID, e, m.ID)
	t.record(Event{Actor: "publisher", Kind: "publication.owner_checked", Mission: m.ID, Subject: attempt, Detail: e.Detail})
	if e.State == "failed" {
		m.State = "partial"
		m.Result = e.Detail
		t.say(m, "lead", "blocked", m.Result)
		t.putMission(&m)
	}
	return nil
}
