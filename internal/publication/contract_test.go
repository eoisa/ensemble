package publication

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/intake"
	"github.com/eoisa/ensemble/internal/project"
)

func TestHostedPortfolio(t *testing.T) {
	if os.Getenv("ENSEMBLE_HOSTED_PORTFOLIO") != "yes" {
		t.Skip("use make hosted-portfolio")
	}
	hostedTrial(t, "portfolio")
}

func TestHostedPortfolioModel(t *testing.T) {
	if os.Getenv("ENSEMBLE_HOSTED_PORTFOLIO") != "yes" || os.Getenv("ENSEMBLE_HOSTED_INFERENCE") != "yes" {
		t.Skip("use make hosted-portfolio-model")
	}
	hostedTrial(t, "portfolio-model")
}

// Use the original area counts and real, on-device model decisions. Keep
// the provider transports and GitHub endpoints entirely local.
func TestHostedJointModel(t *testing.T) {
	if os.Getenv("ENSEMBLE_HOSTED_PORTFOLIO") != "yes" || os.Getenv("ENSEMBLE_HOSTED_INFERENCE") != "yes" {
		t.Skip("use make hosted-joint-model")
	}
	hostedTrial(t, "joint-model")
}

// Exercise both sides of the CLI boundary. Start in an empty repository
// and allow only the synthetic fixtures to cross into the HTTPS rehearsal.
func stagePortfolio(t *testing.T, model, paired bool) (project.Snapshot, config.Sandbox, *pilotEvidence) {
	t.Helper()
	root := t.TempDir()
	dest := filepath.Join(root, "examples", "intake")
	if err := os.MkdirAll(dest, 0700); err != nil {
		t.Fatal(err)
	}
	read := func(p string) []byte {
		t.Helper()
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for _, name := range []string{"invitation.js", "destination.js", "profile.js", "setup.js", "entry.js"} {
		if err := os.WriteFile(filepath.Join(dest, name), read("../../examples/intake/"+name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(dir, command string, args ...string) []byte {
		t.Helper()
		c := exec.CommandContext(t.Context(), command, args...)
		c.Dir = dir
		c.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "HOME=" + root, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
		b, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("fixture command %s: %v %s", args[0], err, b)
		}
		return b
	}
	run(root, "git", "init", "-q", "--template=", "--object-format=sha1")
	run(root, "git", "add", "examples")
	run(root, "git", "-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "-qm", "Baseline")
	rev := strings.TrimSpace(string(run(root, "git", "rev-parse", "HEAD")))
	output := t.TempDir()
	plan := read("../../examples/intake/portfolio.json")
	if paired {
		var portfolio intake.Portfolio
		var issue project.Submission
		if json.Unmarshal(plan, &portfolio) != nil || json.Unmarshal(read("../../examples/intake/entry-plan.json"), &issue) != nil || issue.Checks == nil {
			t.Fatal("pair fixture")
		}
		for i := range portfolio.Areas {
			a := &portfolio.Areas[i]
			if a.Group == "Invitation return" {
				a.Group, a.Brief, a.Checks = "Workspace entry", issue.Brief, *issue.Checks
			}
		}
		portfolio.Outcome.CSV = strings.ReplaceAll(portfolio.Outcome.CSV, "Invitation return", "Workspace entry")
		b, err := json.Marshal(portfolio)
		if err != nil {
			t.Fatal(err)
		}
		plan = b
	} else if model {
		plan = bytes.Replace(plan, []byte("week1,187,250"), []byte("week1,87,250"), 1)
	}
	input, picked, release := filepath.Join(output, "input.json"), filepath.Join(output, "selected.json"), filepath.Join(output, "split")
	if err := os.WriteFile(input, plan, 0600); err != nil {
		t.Fatal(err)
	}
	cli, module := os.Getenv("ENSEMBLE_TEST_CLI"), os.Getenv("ENSEMBLE_TEST_INVITE_MODULE")
	options := []string{"--portfolio", "--repo", root, "--commit", rev}
	receipt := run("../..", cli, append(append([]string{"snapshot", "prepare"}, options...), "--out", picked, input)...)
	var review struct {
		SHA256    string
		Selection struct {
			Selected string
			Areas    []json.RawMessage
		}
	}
	winner := "Invitation return"
	if paired {
		winner = "Workspace entry"
	} else if model {
		winner = "Workspace setup"
	}
	if json.Unmarshal(receipt, &review) != nil || len(review.Selection.Areas) != 3 || review.Selection.Selected != winner {
		t.Fatal("unexpected choice")
	}
	run("../..", cli, append(append([]string{"snapshot", "check"}, options...), input, picked)...)
	args := []string{"snapshot", "split"}
	if paired {
		args = append(args, "--pair-statements")
	}
	b := run("../..", cli, append(args, "--out", release, picked)...)
	private := filepath.Join(release, "verifier.json")
	source := read(filepath.Join(release, "source.json"))
	var result struct {
		PairStatements                                                        bool
		InputSHA256, SourceSHA256, PrivateSHA256, CheckerSHA256, SourceReview string
		Passed, Total                                                         int
	}
	var s project.Snapshot
	if json.Unmarshal(b, &result) != nil || result.PairStatements != paired || result.InputSHA256 != review.SHA256 || result.InputSHA256 != core.Digest(read(picked)) ||
		result.SourceSHA256 != core.Digest(source) || result.PrivateSHA256 != core.Digest(read(private)) ||
		result.CheckerSHA256 != core.Digest(read(module)) || bytes.Contains(source, []byte(`"checks"`)) ||
		bytes.Contains(source, []byte(`"cases"`)) || json.Unmarshal(source, &s) != nil || s.Base != rev ||
		result.SourceReview != project.ReviewHash(s, project.CheckInfo{}, nil) {
		t.Fatal("invalid source or private handoff")
	}
	t.Logf("Real Git intake · selected %s of three groups · %d/%d before editing · %d source files", winner, result.Passed, result.Total, len(s.Files))
	return s, config.Sandbox{Module: module, TestProgress: true, Digest: result.CheckerSHA256, Function: &config.FunctionPin{PairStatements: result.PairStatements, File: private, SHA256: result.PrivateSHA256, Review: result.SourceReview}}, &pilotEvidence{dir: t.TempDir(), selection: receipt, split: b}
}

func selectedEdit(name string) project.Edit {
	var before, after string
	switch filepath.Base(name) {
	case "invitation.js":
		before, after = "  return ageMinutes <= 30;\n", "  return ageMinutes < 30;\n"
	case "destination.js":
		before, after = "  if (!member && !consent) return \"denied\";\n", "  if (!member || !consent) return \"denied\";\n"
	case "setup.js":
		before, after = "  if (completed <= required) return \"continue\";\n", "  if (completed < required) return \"continue\";\n"
	default:
		before, after = "false", "true"
	}
	return project.Edit{Path: name, Before: before, After: after}
}

func updatedFixture(name, before string) string {
	if name == entryFile {
		for _, rule := range []string{"eligibility", "capacity"} {
			e := entryEdit(rule)
			before = strings.Replace(before, e.Before, e.After, 1)
		}
		return before
	}
	e := selectedEdit(name)
	return strings.Replace(before, e.Before, e.After, 1)
}

func TestHostedOwnerChecks(t *testing.T) {
	if os.Getenv("ENSEMBLE_HOSTED_PORTFOLIO") != "yes" {
		t.Skip("use make hosted-holdout")
	}
	switch scenario := os.Getenv("ENSEMBLE_OWNER_CASE"); scenario {
	case "rejected", "changed", "passed":
		hostedTrial(t, "owner-"+scenario)
	default:
		t.Fatal("use make hosted-holdout")
	}
}

const ownerMarker = "private-owner-group-marker"

func stageOwnerChecks(t *testing.T, scenario string) *config.HoldoutPin {
	t.Helper()
	raw, err := os.ReadFile("../../examples/holdouts/return.json")
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte(`"name": "invitation"`), []byte(`"name": "`+ownerMarker+`"`), 1)
	if !bytes.Contains(raw, []byte(ownerMarker)) {
		t.Fatal("missing canary")
	}
	if scenario == "owner-rejected" {
		// Owner requires an extra outcome that the selected patch cannot deliver.
		raw = bytes.Replace(raw, []byte(`"expect": "workspace"`), []byte(`"expect": "private-expectation-marker"`), 1)
		if !bytes.Contains(raw, []byte("private-expectation-marker")) {
			t.Fatal("missing negative control")
		}
	}
	f := filepath.Join(t.TempDir(), "publisher-holdout.json")
	if err := os.WriteFile(f, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return &config.HoldoutPin{File: f, SHA256: core.Digest(raw), RequireEachFile: scenario == "owner-passed"}
}
func checkOwnerBoundary(t *testing.T, raw []byte, checker config.Sandbox) {
	t.Helper()
	h := checker.Function.Holdout
	for _, secret := range []string{ownerMarker, "private-expectation-marker", h.SHA256, h.File, filepath.Base(h.File)} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatal("private owner examples or mount crossed boundary")
		}
	}
}

// A refused owner check must have evaluated a real, independently verified
// two-part change. A broken or missing proposal cannot pass this rehearsal.
func checkOwnerCandidate(t *testing.T, d core.Detail) {
	t.Helper()
	artifacts := make(map[string]core.Artifact)
	for _, a := range d.Artifacts {
		artifacts[a.ID] = a
	}
	combined, proof := artifacts[d.Mission.Candidate], artifacts[d.Effects[0].Verdict]
	want := core.CheckScores{Baseline: 23, Candidate: 48, Total: 48}
	if combined.Kind != "patch" || len(combined.Parts) != 2 || !proof.Passed || proof.Kind != "verdict" ||
		proof.Verifies != combined.ID || proof.Scores == nil || *proof.Scores != want {
		t.Fatal("missing verified 23/48 to 48/48 integrated candidate")
	}
	for _, e := range d.Effects {
		if e.Verdict != proof.ID {
			t.Fatal("owner check did not cover every effect")
		}
	}
}
