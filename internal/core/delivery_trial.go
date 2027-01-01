package core

import (
	"fmt"
	"time"

	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/workset"
)

// DeliveryLink belongs to a separate read-only evaluation. Pin includes
// the full selection, including the review, verified diff and verdict.
// Template is the digest of the extra examples on the original program.
type DeliveryLink struct {
	Mission   string `json:"mission"`
	Revision  int    `json:"revision"`
	Candidate string `json:"candidate"`
	Verdict   string `json:"verdict"`
	Patch     string `json:"patchSHA256"`
	Pin       string `json:"pin"`
	Template  string `json:"template"`
}

func (p PatchExport) Pin() string { return fingerprint(p) }
func (p PatchExport) Delivery(template string) DeliveryLink {
	return DeliveryLink{Mission: p.Mission, Revision: p.Revision, Candidate: p.Candidate, Verdict: p.Verdict, Patch: p.Digest, Pin: p.Pin(), Template: template}
}

// TrialSource never goes into a command receipt, event, or model
// prompt. It is an immutable view for validating a large upload
// outside the write transaction.
type TrialSource struct {
	selection PatchExport
	base      storedSource
	next      project.Snapshot
	checker   string
}

func (t *Tx) checkDelivery(id, pin, checker string) (PatchExport, error) {
	if !t.Actor.Admin() || t.Workspace.Frozen || !workset.Fingerprint(pin) || !workset.Fingerprint(checker) {
		return PatchExport{}, ErrDenied
	}
	m, err := t.Mission(id)
	if err != nil {
		return PatchExport{}, err
	}
	if m.Owner != t.Actor.ID || m.Mode != Local || m.LocalModel != DeviceModel || m.Deliverable != "change" ||
		m.Publish || m.Binding != DeviceBinding(checker) || !t.ownerAuthorized(m) || t.unsettled(id) {
		return PatchExport{}, ErrDenied
	}
	p, err := t.SelectedPatch(id)
	if err != nil || p.Pin() != pin || p.ReviewHash == "" {
		return PatchExport{}, ErrConflict
	}
	return p, nil
}
func (t *Tx) TrialSource(id, pin, checker string) (TrialSource, error) {
	p, err := t.checkDelivery(id, pin, checker)
	if err != nil {
		return TrialSource{}, err
	}
	base, err := t.sourceRecord(p.Snapshot)
	if err != nil || base.Checks == nil {
		return TrialSource{}, ErrDenied
	}
	var a Artifact
	if !t.get("artifacts", p.Candidate, &a) || a.Mission != id || a.Revision != p.Revision {
		return TrialSource{}, ErrConflict
	}
	next, diff, err := base.Apply(a.Edits)
	if err != nil || next.Hash() != p.CandidateHash || diff != p.Diff {
		return TrialSource{}, ErrConflict
	}
	return TrialSource{p, base, next, checker}, nil
}

// A private state prevents a caller substituting another prepared set
// after passing template checks. No file is ever accepted as a patch.
type PreparedTrial struct {
	link    DeliveryLink
	set     *workset.Prepared
	checker string
}

func (s TrialSource) Prepare(template *workset.Prepared, expected string) (PreparedTrial, error) {
	if template.CheckTemplate(s.base.Snapshot, s.base.Checks, nil) != nil {
		return PreparedTrial{}, ErrInvalid
	}
	next, err := template.Substitute(s.next)
	if err != nil || next.Manifest().Digest != expected {
		return PreparedTrial{}, ErrConflict
	}
	return PreparedTrial{s.selection.Delivery(template.Manifest().Digest), next, s.checker}, nil
}
func (p PreparedTrial) Manifest() workset.Manifest { return p.set.Manifest() }

// Reauthorize even a repeated receipt. Import, the unique use grant,
// and the child mission must commit together or roll back together.
func (t *Tx) StartTrial(key, operation string, p PreparedTrial, settings NewMission) (Receipt, error) {
	if p.set == nil || settings.Mode != Evaluation || settings.Evaluator != p.checker || settings.EvaluationEngine != "" {
		return Receipt{}, ErrDenied
	}
	// Confirm the caller's original template before translating it to the
	// delivered program. Recheck even if a command receipt already exists.
	var matrixID string
	m := p.Manifest()
	if m.Matrix != "" {
		if settings.MatrixID != p.link.Template || !settings.MatrixLimits.Permits(m) {
			return Receipt{}, ErrDenied
		}
		matrixID = m.Digest
	} else if settings.MatrixID != "" {
		return Receipt{}, ErrDenied
	}
	current, err := t.checkDelivery(p.link.Mission, p.link.Pin, p.checker)
	if err != nil {
		return Receipt{}, err
	}
	if current.Delivery(p.link.Template) != p.link {
		return Receipt{}, ErrConflict
	}
	command := struct {
		Delivery DeliveryLink
		Profile  workset.Profile
	}{p.link, workset.Profile{Checker: p.checker, Manifest: p.Manifest()}}
	return t.Command(key, operation, command, func() (Receipt, error) {
		src, err := t.importCorpus(p.set, p.link.Pin)
		if err != nil {
			return Receipt{}, err
		}
		in := NewMission{Mode: Evaluation, Binding: settings.Binding, Evaluator: p.checker, MatrixLimits: settings.MatrixLimits, MatrixID: matrixID,
			Goal: fmt.Sprintf("Check the verified change from %s revision %d against additional examples.", p.link.Mission, p.link.Revision), Snapshot: src.ID, trial: &p.link}
		run, err := t.Create(in)
		if err != nil {
			return Receipt{}, err
		}
		t.Event(run.ID, "evaluation.delivery_bound", p.link.Pin)
		t.Event(p.link.Mission, "delivery.evaluation_started", run.ID)
		return run, t.failure
	})
}

// Evaluation jobs carry no forum excerpts. They still depend on the
// owner's right to use the original patch at dispatch and settlement.
func (t *Tx) deliveryCurrent(m Mission) bool {
	d := m.Verifies
	if d == nil {
		return true
	}
	if m.Mode != Evaluation || m.Corpus == nil || m.ID == d.Mission || !workset.Fingerprint(d.Template) {
		return false
	}
	parent, err := t.Mission(d.Mission)
	if err != nil || parent.Owner != m.Owner || parent.Mode != Local || parent.LocalModel != DeviceModel ||
		parent.Binding != DeviceBinding(m.Corpus.Checker) || !t.ownerAuthorized(parent) {
		return false
	}
	p, err := t.SelectedPatch(d.Mission)
	return err == nil && p.Delivery(d.Template) == *d
}

type DeliveryCheck struct {
	Created  time.Time      `json:"created"`
	ID       string         `json:"id"`
	State    string         `json:"state"`
	Template string         `json:"template"`
	Manifest string         `json:"manifest"`
	Program  string         `json:"program"`
	Jobs     int            `json:"jobs"`
	Cases    int            `json:"cases"`
	Tally    *workset.Tally `json:"tally,omitempty"`
}

// Read at most six child missions from the parent's ordered event trail.
// The launch event is a pointer. Verify each row against the current
// selection before showing its counts. Never project input values.
func (t *Tx) deliveryChecks(m Mission) []DeliveryCheck {
	if m.Mode != Local || m.LocalModel != DeviceModel || m.Deliverable != "change" || m.State != "delivered" ||
		m.Verifies != nil || m.Withheld >= m.Revision || m.Candidate == "" {
		return nil
	}
	ids := list[string](t, `SELECT data->>'detail' FROM isa.events
     WHERE tenant=$1 AND space=$2 AND mission=$3 AND seq>$4 AND data->>'kind'='delivery.evaluation_started'
     ORDER BY seq DESC LIMIT 6`, t.Tenant, t.Space, m.ID, m.WithheldSeq)
	if len(ids) == 0 {
		return nil
	}
	parent, err := t.SelectedPatch(m.ID)
	if err != nil {
		return nil
	}
	var result []DeliveryCheck
	for _, id := range ids {
		child, err := t.Mission(id)
		if err != nil || child.Owner != m.Owner || child.Mode != Evaluation || child.Corpus == nil ||
			child.Verifies == nil || child.Withheld >= child.Revision || child.Revision != 1 ||
			*child.Verifies != parent.Delivery(child.Verifies.Template) || t.openIncident(id) {
			continue
		}
		profile := child.Corpus
		result = append(result, DeliveryCheck{Created: child.Created, ID: child.ID, State: child.State, Template: child.Verifies.Template,
			Manifest: profile.Digest, Program: profile.Program, Jobs: profile.Jobs, Cases: profile.Cases, Tally: child.Tally})
	}
	return result
}
