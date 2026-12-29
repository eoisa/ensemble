// Package execution runs agent turns outside database transactions. The local
// policy is deterministic, so recovery and failure cases cost no model tokens.
package execution

import (
	"context"
	"fmt"
	"strings"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/fixture"
)

func LocalPricing(_ core.Scope, m core.Mission, x core.Task) (core.Quote, error) {
	if m.Mode != core.Local {
		return core.Quote{}, core.ErrDenied
	}
	name := map[string]string{"lead": "planner", "coordinator": "planner", "verifier": "sealed-js", "builder": "patch"}[x.Role]
	if name == "" {
		name = "inspector"
	}
	return core.Quote{Provider: "local/" + name, MaxCost: 0}, nil
}
func step(kind, text string) core.Outcome {
	return core.Outcome{Action: core.Action{Kind: kind, Text: text}}
}
func fork(text string, team ...core.Assignment) core.Outcome {
	return core.Outcome{Action: core.Action{Kind: "fork", Text: text, Team: team}}
}
func Local(ctx context.Context, j core.Job) core.Outcome {
	if ctx.Err() != nil {
		return core.Outcome{Failure: "Cancelled"}
	}
	task := j.Task
	lower := strings.ToLower(j.Mission.Goal)
	onboarding := j.Snapshot.ID == fixture.Source().ID && (strings.Contains(lower, "onboard") || strings.Contains(lower, "invit") || strings.Contains(lower, "sign-up") || strings.Contains(lower, "signup"))
	if !onboarding {
		if !(strings.Contains(lower, "inventory") || strings.Contains(lower, "list files") || strings.Contains(lower, "summarize the snapshot")) {
			return step("block", "Local mode supports the onboarding exercise and source inventory. Use an approved provider for open-ended tasks.")
		}
		if task.Role == "lead" && len(j.Children) == 0 {
			return fork("I’ll inventory the supplied files and record their version.", core.Assignment{Name: "Source inventory", Role: "analyst", Goal: "List the project files and immutable source hash."})
		}
		if task.Role == "analyst" {
			return step("report", fmt.Sprintf("%d files · %s\n%s", len(j.Snapshot.Files), j.Snapshot.Hash(), strings.Join(j.Snapshot.Paths(), "\n")))
		}
		if len(j.Children) > 0 {
			return step("deliver", j.Children[0].Output)
		}
		return step("block", "No usable source inventory")
	}
	switch task.Role {
	case "lead":
		switch len(j.Children) {
		case 0:
			return fork("I’ll measure activation, reproduce the invitation journey and check competing explanations before changing code.",
				core.Assignment{Name: "Activation baseline", Role: "analyst", Goal: "Compare first-project rates in the supplied export."},
				core.Assignment{Name: "Reproduce the journey", Role: "researcher", Goal: "Trace invitation returns through sign-in."},
				core.Assignment{Name: "Challenge the hypothesis", Role: "reviewer", Goal: "Identify confounders and guardrails."})
		case 3:
			if j.Mission.Forum && task.Turn == 1 && len(j.Posts) > 0 {
				return core.Outcome{Action: core.Action{Kind: "post", Intent: "challenge", Thread: j.Mission.Topic, Text: "The activation gap alone cannot identify a cause. The reproduced sign-in failure is the reason to intervene."}}
			}
			return fork("I’ll preserve the verified invitation destination. The cohort gap is a clue, so I’ll judge this change on the reproduced defect and protected checks.",
				core.Assignment{Name: "Delivery team", Role: "coordinator", Goal: "Prepare a minimal fix and independent review."})
		default:
			for _, a := range j.Artifacts {
				if a.Kind == "verdict" && a.Passed {
					o := step("deliver", "Returning invitees keep the correct workspace after sign-in. "+a.Body+". Live activation remains unmeasured.")
					o.Action.Artifact = a.Verifies
					return o
				}
			}
			return step("block", "No candidate passed the protected checks.")
		}
	case "analyst":
		text, err := fixture.Baseline(j.Snapshot)
		if err != nil {
			return step("block", err.Error())
		}
		if j.Mission.Forum && task.Turn == 0 {
			return core.Outcome{Action: core.Action{Kind: "post", Intent: "finding", Thread: j.Mission.Topic, Text: text}}
		}
		return step("report", text)
	case "researcher":
		pre, err := fixture.Check(j.Snapshot)
		if err != nil {
			return step("block", err.Error())
		}
		return step("report", pre.String()+". Sign-in sends a valid invitee to the default workspace.")
	case "reviewer":
		if task.Depth == 2 {
			return step("report", "Invitation age, eligibility and account mix may explain part of the gap. Test access denial independently.")
		}
		return step("report", "Keep membership, email and invitation state checks. No change to consent, tracking or access grants.")
	case "coordinator":
		if len(j.Children) == 0 {
			return fork("One builder owns the route. A separate reviewer checks access boundaries.",
				core.Assignment{Name: "Preserve invite destination", Role: "builder", Goal: "Remove the redundant default workspace branch."},
				core.Assignment{Name: "Access review", Role: "reviewer", Goal: "Check access and consent invariants."})
		}
		for _, a := range j.Artifacts {
			if a.Kind == "verdict" && a.Passed {
				return step("report", "The isolated candidate passed protected checks. Candidate "+a.Hash)
			}
		}
		return step("block", "Regression checks failed")
	case "builder":
		return core.Outcome{Action: core.Action{Kind: "patch", Text: "Removed the return path that overrode a validated workspace.", Edits: fixture.Patch()}}
	case "verifier":
		return VerifyFixture(j)
	}
	return step("block", "Unknown local role")
}
func VerifyFixture(j core.Job) core.Outcome {
	if len(j.Artifacts) != 1 || j.Snapshot.ID != fixture.Source().ID {
		return core.Outcome{Failure: "Missing exact fixture candidate"}
	}
	a := j.Artifacts[0]
	candidate, _, err := j.Snapshot.Apply(a.Edits)
	if err != nil || candidate.Hash() != a.Hash || j.Snapshot.Hash() != a.Base {
		return core.Outcome{Failure: "Candidate differs from the submitted patch"}
	}
	before, err := fixture.Check(j.Snapshot)
	if err != nil {
		return core.Outcome{Failure: "Invalid base"}
	}
	after, err := fixture.Check(candidate)
	if err != nil {
		return step("verdict", err.Error())
	}
	o := step("verdict", fmt.Sprintf("Valid invitations improved from %d to %d of 12 · %d/8 denied correctly · %d/8 unaffected journeys", before.Invitations, after.Invitations, after.Denials, after.Regression))
	o.Verified = before.Invitations < after.Invitations && after.Pass()
	return o
}
func LocalPublish(d core.Dispatch) core.Result {
	if d.Mission.Mode != core.Local {
		return core.Result{Failed: true, Detail: "No approved external publisher"}
	}
	prefix := "local://" + d.Mission.ID + "/"
	labels := map[string]string{"1-branch": "Candidate stored", "2-pull-request": "Simulated PR opened", "3-checks": "Protected checks passed", "4-issue": "Simulated issue updated"}
	if !d.Verdict.Passed || d.Verdict.Hash != d.Candidate.Hash {
		return core.Result{Failed: true, Detail: "Verification mismatch"}
	}
	return core.Result{Reference: prefix + d.Effect.Target, Head: d.Candidate.Hash, Detail: labels[d.Effect.Target]}
}
