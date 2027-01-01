package core

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
)

const MaxCorrections = 2

// No log text, annotations, links from the check runner or external
// instructions enter model context. The publisher accepts names only from
// the operator's list for that repository and App.
type CheckFailure struct {
	Name string `json:"name"`
	App  int64  `json:"app"`
	Run  int64  `json:"run"`
}

func ValidFailures(checks []CheckFailure) bool {
	if len(checks) == 0 || len(checks) > 8 {
		return false
	}
	names := map[string]bool{}
	ids := map[int64]bool{}
	for _, f := range checks {
		if f.App <= 0 || f.Run <= 0 || names[f.Name] || ids[f.Run] || !validText(f.Name, 120) || strings.IndexFunc(f.Name, unicode.IsControl) >= 0 {
			return false
		}
		ids[f.Run], names[f.Name] = true, true
	}
	return true
}

// Correction preserves the prior three receipts when a failed check returns
// work to the lead. The issue has not been dispatched at that point.
type Correction struct {
	At     time.Time `json:"at"`
	Branch Effect    `json:"branch"`
	Pull   Effect    `json:"pull"`
	Check  Effect    `json:"check"`
}

var publicationTargets = []string{"1-branch", "2-pull-request", "3-checks", "4-issue"}

func samePublication(m Mission, steps []Effect, round int) bool {
	if len(steps) != 4 || steps[0].Head == "" || steps[0].Artifact != m.Candidate {
		return false
	}
	for i, s := range steps {
		if s.Mission != m.ID || s.Revision != m.Revision || s.Target != publicationTargets[i] || s.Round != round ||
			s.Artifact != steps[0].Artifact || s.Verdict != steps[0].Verdict || s.Artifact == "" || s.Verdict == "" {
			return false
		}
		if i < 3 && (s.Head != steps[0].Head || s.Reference == "" || s.Attempt == "") {
			return false
		}
	}
	return steps[0].State == "confirmed" && steps[1].State == "confirmed" && steps[2].State == "failed" && steps[2].Reference == steps[1].Reference+"/checks" && ValidFailures(steps[2].FailedChecks) &&
		steps[3].State == "pending" && steps[3].Attempt == "" && steps[3].Head == "" && steps[3].Reference == ""
}

func (t *Tx) beginCorrection(m *Mission, e Effect) bool {
	round := len(m.Repairs)
	if m.Mode != Connected || m.State != "publishing" || !m.Publish || m.Repairing || round >= m.RepairLimit || m.RepairLimit > MaxCorrections || m.CheckOnly != "" || m.Spent+m.Held >= m.Budget ||
		e.Target != "3-checks" || e.Generation != m.Generation || e.State != "failed" || t.unsettled(m.ID) {
		return false
	}
	if _, _, ok := t.validEffect(*m, e); !ok {
		return false
	}
	steps := t.effects(m.ID)
	if !samePublication(*m, steps, round) || steps[2].ID != e.ID || steps[2].Attempt != e.Attempt {
		return false
	}
	leads := list[Task](t, `SELECT data FROM ensemble.tasks WHERE tenant=$1 AND space=$2 AND mission=$3 AND task_revision=$4 AND data->>'role'='lead' LIMIT 2`, t.Tenant, t.Space, m.ID, m.Revision)
	if len(leads) != 1 {
		return false
	}
	x := leads[0]
	if x.Parent != "" || x.State != "accepted" || !x.Grant.Plan || !slices.Contains(x.Grant.Delegate, "builder") || x.Turn >= MaxTurn-1 {
		return false
	}
	msg := fmt.Sprintf("Required CI failed on %s. Correction %d of %d must pass independent verification against the original source before the same pull request can change.", e.Head, round+1, m.RepairLimit)
	var reviewer Task
	if round > 0 {
		// Independent diagnosis after two failed submissions. No peer findings
		// or prior patch are included in the reviewer's model prompt.
		var err error
		reviewer, err = t.assignment(*m, x, Assignment{Name: "CI diagnosis", Role: "reviewer", Goal: "Diagnose the failing requirement from the original files. Report the most likely missing condition and a distinct test. No edits."})
		if err != nil {
			return false
		}
	}
	// No prior response, permission or cost allowance is reset.
	t.invalidate(m, "running", msg)
	m.Repairs = append(m.Repairs, Correction{At: t.Now, Branch: steps[0], Pull: steps[1], Check: steps[2]})
	m.Repairing = true
	m.Result = ""
	x.State = "ready"
	x.ReadyAt = t.Now
	x.Epoch++
	x.Output = ""
	x.History = append(x.History, msg)
	if reviewer.ID != "" {
		x.State = "waiting"
		t.putTask(&reviewer)
		t.record(Event{Actor: x.ID, Subject: reviewer.ID, Mission: m.ID, Kind: "task.created", Detail: reviewer.Name})
	}
	t.putTask(&x)
	t.say(*m, "lead", "plan", msg, steps[0].Artifact, steps[0].Verdict)
	t.Event(m.ID, "publication.correction", msg)
	return true
}

func (t *Tx) previousPublication(m Mission) (Artifact, error) {
	if len(m.Repairs) == 0 || len(m.Repairs) > m.RepairLimit || m.RepairLimit > MaxCorrections {
		return Artifact{}, ErrDenied
	}
	prev := m.Repairs[len(m.Repairs)-1].Branch
	a, v, err := t.candidate(m, prev.Artifact)
	if err != nil || v.ID != prev.Verdict || a.ID == m.Candidate {
		return Artifact{}, ErrDenied
	}
	return a, nil
}

// Reuse the four business targets, including the original PR and unissued
// comment. A new round has new content and each request gets a fresh lease.
func (t *Tx) stagePublication(m Mission, patch, proof Artifact) error {
	steps := t.effects(m.ID)
	round := len(m.Repairs)
	if m.Repairing {
		if !m.Publish || m.Mode != Connected || round == 0 || round > m.RepairLimit || m.RepairLimit > MaxCorrections || !samePublication(m, steps, round-1) {
			return ErrDenied
		}
		last := m.Repairs[round-1]
		if fingerprint(steps[:3]) != fingerprint([]Effect{last.Branch, last.Pull, last.Check}) {
			return ErrDenied
		}
		for _, prior := range m.Repairs {
			old, verdict, err := t.candidate(m, prior.Branch.Artifact)
			if err != nil || verdict.ID != prior.Branch.Verdict {
				return ErrDenied
			}
			if old.ID == patch.ID || old.Hash == patch.Hash {
				return invalid("CI corrections must change the previously submitted content")
			}
		}
		if !patch.Created.After(last.At) || proof.Created.Before(patch.Created) {
			return invalid("CI requires a different candidate and fresh independent verification after the failed check")
		}
	} else if round != 0 || len(steps) > 0 {
		return ErrConflict
	}
	for i, target := range publicationTargets {
		id := ID("effect")
		if len(steps) > 0 {
			id = steps[i].ID
		}
		e := Effect{ID: id, Target: target, Mission: m.ID, Revision: m.Revision, Artifact: patch.ID, Verdict: proof.ID, State: "pending", Round: round}
		t.save("effects", e.ID, e, m.ID)
	}
	return t.failure
}
