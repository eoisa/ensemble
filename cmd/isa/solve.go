package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/intake"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/strictjson"
	"github.com/eoisa/isa-harness/internal/workset"
)

var solveUsage = errors.New("use isa solve --repo DIR [--commit FULL_SHA] (--plan PLAN.json | --portfolio FILE.json) --out NEW.bundle [--team-only] [--holdout FILE.json] [--fleet FILE.ndjson] [--run-id NAME] [--approve DIGEST] GOAL")

// The preview is a digest of a particular instruction and destination,
// never a bearer token. No credential, local directory or source text
// participates in its encoding. The source receipt binds the exact bytes.
type solvePreview struct {
	deliveryChecks bool
	deliveryLimits workset.MatrixLimits
	Fleet          *deliveryApproval `json:"fleet,omitempty"`
	Version        int               `json:"version"`
	Source         intake.Receipt    `json:"source"`
	Origin         string            `json:"origin"`
	Tenant         string            `json:"tenant"`
	Workspace      string            `json:"workspace"`
	Actor          string            `json:"actor"`
	Goal           string            `json:"goal"`
	RunID          string            `json:"runId"`
	Profile        string            `json:"profile"`
	Checker        string            `json:"checker"`
	CallLimit      int               `json:"callLimit"`
	TeamOnly       bool              `json:"teamOnly"`
	Visibility     string            `json:"visibility"`
	Delivery       string            `json:"delivery"`
	Holdout        *holdoutReport    `json:"holdout,omitempty"`
	Approval       string            `json:"approval,omitempty"`
}

func localChecker() (config.Evaluator, error) {
	module, err := filepath.Abs(".local/inference/invitecheck.wasm")
	if err != nil {
		return config.Evaluator{}, err
	}
	wasm, err := boundedFile(module, 32<<20)
	if err != nil {
		return config.Evaluator{}, errors.New("build the protected guest with make checker from the repository root")
	}
	return config.Evaluator{Module: module, Digest: core.Digest(wasm)}, nil
}

func solveSource(ctx context.Context, dir, commit, plan, portfolio, dest string, b *batchChecker) (intake.Receipt, []byte, error) {
	file := plan
	if portfolio != "" {
		file = portfolio
	}
	input, err := snapshotInput(file)
	if err != nil {
		return intake.Receipt{}, nil, err
	}
	if portfolio == "" {
		return intake.PrepareReview(ctx, dir, commit, input, dest)
	}
	return survey(ctx, dir, commit, input, dest, b)
}

func survey(ctx context.Context, dir, commit string, input []byte, bundle string, b *batchChecker) (intake.Receipt, []byte, error) {
	profile, err := localChecker()
	if err != nil {
		return intake.Receipt{}, nil, err
	}
	checker, release, err := b.baseline(ctx, profile)
	if err != nil {
		return intake.Receipt{}, nil, err
	}
	defer release()
	return intake.PreparePortfolio(ctx, dir, commit, input, bundle, checker)
}

func (c apiClient) previewSolve(ctx context.Context, source intake.Receipt, goal, runID string, team bool) (solvePreview, error) {
	var p solvePreview
	u, err := url.Parse(c.origin)
	if err != nil || !apiOrigin(c.origin) || u.Hostname() != "127.0.0.1" || u.Scheme != "http" || !core.ValidID(c.space) || c.token == "" {
		return p, errors.New("solve requires the local loopback demo")
	}
	if source.Checks == 0 {
		return p, errors.New("solve requires a Git plan with protected function checks")
	}
	profile, err := localChecker()
	if err != nil {
		return p, err
	}
	checker := profile.Digest
	if source.Selection != nil && (source.Selection.Selected == "" || source.Selection.Checker != checker) {
		return p, errors.New("the local checker or priority selection changed")
	}
	var account struct {
		Tenant         string               `json:"tenant"`
		Workspace      core.Workspace       `json:"workspace"`
		Actor          core.Member          `json:"actor"`
		Demo           bool                 `json:"demo"`
		Device         bool                 `json:"device"`
		DeviceBinding  string               `json:"deviceBinding"`
		DeliveryChecks bool                 `json:"deliveryChecks"`
		DeliveryLimits workset.MatrixLimits `json:"deliveryMatrixLimits"`
	}
	if err = c.call(ctx, "/v1/overview", nil, &account); err != nil {
		return p, err
	}
	if !account.Demo || !account.Device || !account.Actor.Admin() || !core.ValidID(account.Actor.ID) || !core.ValidID(account.Tenant) || account.Workspace.ID != c.space {
		return p, errors.New("solve needs an administrator on the local demo with the on-device model enabled")
	}
	if account.DeviceBinding != core.DeviceBinding(checker) {
		return p, errors.New("the local and running checker profiles differ. Review the build and restart the demo")
	}
	if account.Workspace.Frozen {
		return p, errors.New("this workspace is frozen")
	}
	p = solvePreview{deliveryChecks: account.DeliveryChecks, deliveryLimits: account.DeliveryLimits, Version: 1, Source: source, Origin: c.origin, Tenant: account.Tenant, Workspace: c.space, Actor: account.Actor.ID,
		Goal: goal, RunID: runID, Profile: core.DeviceModel, Checker: checker, CallLimit: core.DeviceCalls, TeamOnly: team,
		Visibility: "The workspace can see the supplied source and mission. No forum thread.",
		Delivery:   "One local Git review bundle. No remote writes."}
	if team {
		p.Visibility = "The workspace can see the supplied source, mission and team thread. No other threads are included."
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return p, err
	}
	p.Approval = core.Digest(raw)
	return p, nil
}

// Stable, distinct keys for the two commands survive an interrupted
// client or a lost acknowledgement. The service revalidates the actor,
// workspace and device before consulting its command receipts.
func (c apiClient) solvePost(ctx context.Context, p solvePreview, operation, prefix string, data []byte) (string, error) {
	path := "/v1/workspaces/" + p.Workspace + "/" + operation
	view := strings.Join([]string{p.Tenant, p.Workspace, p.Actor, "admin"}, "/")
	key := "solve-" + operation + "-" + p.Approval
	bound, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	res, err := c.sendFor(bound, http.MethodPost, path, "application/json", data, key, view, core.DeviceBinding(p.Checker))
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var receipt core.Receipt
	if res.StatusCode != 200 || strictjson.Decode(res.Body, &receipt, 4096) != nil || !hasID(receipt.ID, prefix) {
		return "", errors.New("missing command receipt. Repeat the same approved command to recover it")
	}
	return receipt.ID, nil
}

func (c apiClient) startSolve(ctx context.Context, p solvePreview, data []byte) (string, string, error) {
	snapshot, err := c.solvePost(ctx, p, "snapshots", "src", data)
	if err != nil {
		return "", "", err
	}
	raw, err := json.Marshal(core.NewMission{Mode: core.Local, Goal: p.Goal, Snapshot: snapshot, Deliverable: "change", LocalModel: core.DeviceModel, Forum: p.TeamOnly, TeamOnly: p.TeamOnly})
	if err != nil {
		return "", "", err
	}
	id, err := c.solvePost(ctx, p, "missions", "mission", raw)
	return id, snapshot, err
}

func (c apiClient) awaitSolve(ctx context.Context, p solvePreview, id, source string) (core.Mission, error) {
	var zero core.Mission
	for {
		var d struct {
			Mission core.Mission `json:"mission"`
		}
		if err := c.call(ctx, "/v1/missions/"+id, nil, &d); err != nil {
			return zero, err
		}
		m := d.Mission
		if m.ID != id || m.Owner != p.Actor || m.Snapshot != source || m.Revision != 1 || m.Goal != p.Goal ||
			m.Mode != core.Local || m.Publish || m.Deliverable != "change" || m.LocalModel != p.Profile ||
			m.Binding != core.DeviceBinding(p.Checker) || m.TeamOnly != p.TeamOnly || m.Forum != p.TeamOnly || len(m.Follow) > 0 {
			return zero, errors.New("the mission differs from the approved request. Review the mission in the console")
		}
		if m.State != "running" {
			return m, nil
		}
		select {
		case <-ctx.Done():
			return zero, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func (c apiClient) solve(ctx context.Context, args []string, out, diagnostics io.Writer) error {
	flags := flag.NewFlagSet("solve", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dir := flags.String("repo", "", "")
	commit := flags.String("commit", "", "")
	plan := flags.String("plan", "", "")
	portfolio := flags.String("portfolio", "", "")
	dest := flags.String("out", "", "")
	holdout := holdoutFlag(flags)
	var extra string
	flags.Func("fleet", "", func(s string) error {
		if extra != "" || strings.TrimSpace(s) == "" {
			return solveUsage
		}
		extra = s
		return nil
	})
	team := flags.Bool("team-only", false, "")
	approval := flags.String("approve", "", "")
	runID := flags.String("run-id", "first", "")
	if flags.Parse(args) != nil || *dir == "" || (*plan == "") == (*portfolio == "") || *dest == "" || !core.ValidID(*runID) {
		return solveUsage
	}
	invalid := false
	flags.Visit(func(f *flag.Flag) {
		// Each file callback validates its own input. Go's flag.Func
		// has no printable value, even after a successful parse.
		if f.Name != "holdout" && f.Name != "fleet" && f.Value.String() == "" {
			invalid = true
		}
	})
	for _, word := range flags.Args() {
		name, _, _ := strings.Cut(word, "=")
		if name == "--holdout" || name == "-holdout" || name == "--fleet" || name == "-fleet" {
			return solveUsage
		}
	}
	goal := strings.TrimSpace(strings.Join(flags.Args(), " "))
	if invalid || goal == "" || !project.SafeText(goal, 4000) {
		return solveUsage
	}
	source, data, err := solveSource(ctx, *dir, *commit, *plan, *portfolio, *dest, nil)
	if err != nil {
		return err
	}
	if source.Action == "no_change" {
		if *approval != "" {
			return errors.New("no qualifying change. No upload attempted")
		}
		return json.NewEncoder(out).Encode(source)
	}
	p, err := c.previewSolve(ctx, source, goal, *runID, *team)
	if err != nil {
		return err
	}
	// Keep local acceptance inputs and even their digest out of service
	// idempotency keys. A fresh owner check can review the same delivery.
	commands := p
	var h *ownerHoldout
	if *holdout != "" {
		h, err = holdoutForInput(ctx, *holdout, data, p.Checker, nil)
		if err != nil {
			return err
		}
		p.Holdout = &h.report
	}
	var fleet *deliveryRun
	if extra != "" {
		if !p.deliveryChecks {
			return errors.New("start the local demo with the on-device model and matching evaluation checker")
		}
		fleet, err = prepareDelivery(extra, data, h, diagnostics)
		if err != nil {
			return err
		}
		m := fleet.approval.Manifest
		if m.Matrix != "" {
			if !p.deliveryLimits.Permits(m) {
				return errors.New("the local workspace does not allow this delivery matrix, job length or total worker time")
			}
			fleet.approval.WorkerSeconds = (m.Jobs + m.Retries) * m.JobSeconds
		}
		p.Fleet = &fleet.approval
	}
	if p.Holdout != nil || p.Fleet != nil {
		p.Approval = ""
		raw, err := json.Marshal(p)
		if err != nil {
			return err
		}
		p.Approval = core.Digest(raw)
	}
	if *approval == "" {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(p)
	}
	if p.Approval != *approval {
		return errors.New("the current preview differs from the approval. No upload attempted")
	}
	id, snapshot, err := c.startSolve(ctx, commands, data)
	if err != nil {
		return err
	}
	fmt.Fprintln(diagnostics, "Follow the mission at", c.origin+"/#mission/"+id)
	m, err := c.awaitSolve(ctx, p, id, snapshot)
	if err != nil {
		return err
	}
	if m.State != "delivered" {
		return errors.New("the team stopped before delivery. Inspect the mission in the console")
	}
	return c.reviewInput(ctx, *dir, *dest, id, data, &reviewSelection{source: snapshot, checker: p.Checker, revision: 1, selection: source.Selection, fleet: fleet, scope: commands}, h, out)
}
