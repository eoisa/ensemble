package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/eoisa/isa-harness/internal/capacity"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/strictjson"
	"github.com/eoisa/isa-harness/internal/workset"
	"io"
	"net/http"
	"strings"
	"time"
)

type deliveryApproval struct {
	ObjectFields  []string                 `json:"objectFields,omitempty"`
	WorkerSeconds int                      `json:"maximumWorkerSeconds,omitempty"`
	Helpers       []project.FunctionTarget `json:"helpers,omitempty"`
	Manifest      workset.Manifest         `json:"template"`
	SHA256        string                   `json:"fileSHA256"`
	Rule          string                   `json:"rule"`
}
type deliveryRun struct {
	raw         []byte
	template    *workset.Prepared
	approval    deliveryApproval
	diagnostics io.Writer
}
type deliveryResult struct {
	Mission  string            `json:"mission"`
	Delivery core.DeliveryLink `json:"delivery"`
	Profile  workset.Profile   `json:"profile"`
	Grades   workset.Tally     `json:"grades"`
	Replayed int               `json:"jobsReplayed"`
	Passed   bool              `json:"passed"`
}

var errDeliveryCheck = errors.New("additional evaluation failed. No review bundle was written")
var errDeliveryReceipt = errors.New("missing or inconsistent delivery check receipt. Inspect both missions before repeating the same approved command")

func prepareDelivery(path string, data []byte, h *ownerHoldout, diagnostics io.Writer) (*deliveryRun, error) {
	var sub project.Submission
	if strictjson.Decode(bytes.NewReader(data), &sub, 4<<20) != nil {
		return nil, noReview
	}
	raw, err := boundedFile(path, workset.MaxBytes)
	if err != nil {
		return nil, err
	}
	template, err := workset.Parse(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	var private []project.FunctionCase
	if h != nil {
		for _, g := range h.checks {
			private = append(private, g.Cases...)
		}
	}
	if err = template.CheckTemplate(sub.Snapshot, sub.Checks, private); err != nil {
		return nil, err
	}
	rule := "After local checks, upload these additional examples to the same demo workspace. Run a separate evaluation of the verified replacement file and replay every job locally. Export only if all pass. No scale increase or publication."
	if len(sub.Checks.Helpers) > 0 {
		rule = strings.Replace(rule, "replacement file", "entry point and its listed helper files in order", 1)
	}
	if template.Manifest().Matrix != "" {
		rule = "After local checks, upload this finite JavaScript decision matrix to the same demo workspace. Approve its complete input ranges, rule, job count, retry allowance and time limits. Run the verified replacement on every combination and replay each job locally. Export only if all pass. No scale increase or publication."
	}
	if sub.Checks.ObjectFields != nil {
		rule += " Call the function with one object using the listed fields in order."
	}
	approval := deliveryApproval{ObjectFields: sub.Checks.ObjectFields, Helpers: sub.Checks.Helpers, Manifest: template.Manifest(), SHA256: core.Digest(raw), Rule: rule}
	return &deliveryRun{raw, template, approval, diagnostics}, nil
}

func (c apiClient) startDelivery(ctx context.Context, scope solvePreview, patch core.PatchExport, run *deliveryRun, expected workset.Manifest) (string, error) {
	// Repeating after a lost response must not start another team. A change
	// to an entirely private holdout does not produce a new service key.
	pin := patch.Pin()
	key := "check-" + core.Digest([]byte(strings.Join([]string{scope.Approval, pin, run.approval.Manifest.Digest, expected.Digest}, "/")))
	view := strings.Join([]string{scope.Tenant, scope.Workspace, scope.Actor, "admin"}, "/")
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	confirmation := pin + "/" + expected.Digest
	if run.approval.Manifest.Matrix != "" {
		confirmation += "/" + run.approval.Manifest.Digest
	}
	res, err := c.sendDelivery(ctx, http.MethodPost, "/v1/missions/"+patch.Mission+"/delivery-checks", "application/x-ndjson", run.raw, key, view, core.DeviceBinding(scope.Checker), confirmation)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var receipt struct {
		core.Receipt
		Manifest workset.Manifest `json:"manifest"`
	}
	if res.StatusCode != 200 || strictjson.Decode(res.Body, &receipt, 8192) != nil || !hasID(receipt.ID, "mission") || receipt.ID == patch.Mission || receipt.Manifest != expected {
		return "", errDeliveryReceipt
	}
	return receipt.ID, nil
}
func (c apiClient) waitDelivery(ctx context.Context, scope solvePreview, result deliveryResult, wait bool) (workset.Tally, error) {
	for {
		var d struct {
			Mission core.Mission `json:"mission"`
		}
		if err := c.call(ctx, "/v1/missions/"+result.Mission, nil, &d); err != nil {
			return workset.Tally{}, err
		}
		m := d.Mission
		if m.ID != result.Mission || m.Owner != scope.Actor || m.Revision != 1 || !hasID(m.Snapshot, "src") ||
			m.Mode != core.Evaluation || m.Forum || m.Publish || m.LocalModel != "" || m.EvaluationChoice != nil ||
			m.Verifies == nil || *m.Verifies != result.Delivery || m.Corpus == nil || *m.Corpus != result.Profile ||
			m.Withheld >= m.Revision || m.Held != 0 || m.Spent != 0 {
			return workset.Tally{}, errDeliveryReceipt
		}
		if m.State == "delivered" && m.Tally != nil && m.Tally.Valid(workset.Range{First: 1, Last: result.Profile.Jobs}, result.Profile.Manifest) && m.Tally.Cases == result.Profile.Cases {
			return *m.Tally, nil
		}
		if !wait || m.State != "running" {
			return workset.Tally{}, errors.New("the additional evaluation stopped before verification. Inspect the evaluation mission in the console")
		}
		select {
		case <-ctx.Done():
			return workset.Tally{}, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// Reuse the paginated, identity-bound interval reader. Stream it into
// the independent grader without writing cases or traces to disk.
func (c apiClient) deliveryGrades(ctx context.Context, id string, set *workset.Prepared) (capacity.Summary, map[int]int, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r, w := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := c.intervals(ctx, id, w, false)
		w.CloseWithError(err)
		done <- err
	}()
	summary, grades, err := capacity.Grades(r, set, "")
	r.CloseWithError(err)
	cancel()
	if fetch := <-done; err == nil {
		err = fetch
	}
	return summary, grades, err
}

func (c apiClient) verifyDelivery(ctx context.Context, scope solvePreview, patch core.PatchExport, next project.Snapshot, run *deliveryRun) (*deliveryResult, error) {
	set, err := run.template.Substitute(next)
	if err != nil {
		return nil, err
	}
	profile, err := localChecker()
	if err != nil || profile.Digest != scope.Checker {
		return nil, noReview
	}
	id, err := c.startDelivery(ctx, scope, patch, run, set.Manifest())
	if err != nil {
		return nil, err
	}
	fmt.Fprintln(run.diagnostics, "Follow the additional evaluation at", c.origin+"/#mission/"+id)
	result := deliveryResult{Mission: id, Delivery: patch.Delivery(run.approval.Manifest.Digest), Profile: workset.Profile{Checker: scope.Checker, Manifest: set.Manifest()}}
	result.Grades, err = c.waitDelivery(ctx, scope, result, true)
	if err != nil {
		return nil, err
	}
	summary, grades, err := c.deliveryGrades(ctx, id, set)
	if err != nil {
		return nil, err
	}
	owner := capacity.Owner{Tenant: scope.Tenant, Workspace: scope.Workspace, Principal: scope.Actor, Mission: id}
	if summary.Window.Owner != owner || summary.Window.Corpus != result.Profile || summary.Window.Final != result.Grades || summary.Window.Plan.ID != "" {
		return nil, errDeliveryReceipt
	}
	if err = replayJobs(ctx, profile, set, grades, 4, false); err != nil {
		return nil, err
	}
	again, err := c.waitDelivery(ctx, scope, result, false)
	if err != nil || again != result.Grades {
		return nil, errDeliveryReceipt
	}
	result.Replayed = len(grades)
	result.Passed = result.Grades.Passed == result.Profile.Cases && result.Grades.Passing == result.Profile.Jobs
	return &result, nil
}
