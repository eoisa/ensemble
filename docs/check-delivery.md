# Verify the delivered code with a second team

An owner asks “Make onboarding better.” The local team changes a checklist so completing the last required step reaches Ready. The first 54 examples pass, along with 12 private examples on the reviewing machine. Should the owner accept the change?

With `ensemble solve --fleet`, a separate evaluation runs against the **exact selected files**. The reviewer replays every job on the local checker. A single disagreement blocks that command from exporting a Git bundle.

The archived [desktop](screenshots/delivery-checks.png) and [phone](screenshots/delivery-checks-mobile.png) views show both evaluations as the owner saw them on 31 December 2026. Compare the receipts for the [withheld bundle](results/check-delivery/rejected.json) and the [exported bundle](results/check-delivery/accepted.json).

## Replay the example without a model

From a [prepared checkout](../README.md#run-locally), run `make delivery-audit`. No account, server or database is needed for this target. It builds the local WASI guest and [tests the recorded handoff](../cmd/ensemble/delivery_archive_test.go). It reconstructs the original selection, applies the one-line edit, checks the receipt and input digests, recounts each assignment, and executes all 96 checklist jobs. It also checks the [invitation flow](#check-a-change-across-two-files) across two files and 72 jobs. If your local build has a different identity, the audit reports that difference and checks the synthetic data with your build. A live review still requires the approved checker byte for byte.

| Run | Original checks | Private owner examples | Additional jobs | Additional examples | Local Git bundle |
| --- | ---: | ---: | ---: | ---: | --- |
| [First](results/check-delivery/rejected-trace.ndjson) | 54/54 | 12/12 | 47/48 | 287/288 | Withheld |
| [Second](results/check-delivery/accepted-trace.ndjson) | 54/54 | 12/12 | 48/48 | 288/288 | Exported |

These two runs on 31 December 2026 share one delivery, one verdict and one program. The local Qwen3 4B team replaced `completed <= required` with `completed < required` in [setup.js](../examples/intake/setup.js). Eight original failures became passes. Each additional job checked six distinct inputs. The [first test package](results/check-delivery/rejected.ndjson) deliberately expected `ready` after 2,048 completions of 2,047 required steps. The [second](results/check-delivery/accepted.ndjson) expected `invalid`, as required in the [original brief](../examples/intake/setup-plan.json). The model never edited the tests. The test driver supplied a separately reviewed package and a new approval. Retrying that approval reused the second mission. The source checkout stayed at its initial commit.

The archived desktop view also records an incorrect working assumption. The lead suggested that `setupStatus` was the wrong target. The team subsequently changed that function. Only the exact edit and independent test results establish what happened. The run did not measure live onboarding.

This exercise shows the effect of a bad expectation. A disagreement requires the owner to investigate the requirement, input and implementation. Ensemble must never automatically replace a failing answer key. Neither a passing grade nor the number of assigned jobs establishes business impact or concurrent capacity.

In Ensemble, [Plan and outcome](assumptions.md#compare-the-plan-with-the-result) puts that statement next to the file, tested function and passing counts in a fresh run.

## Try it on a fresh delivery

Use `make pilot-delivery-checks` on a [supported Mac](on-device.md). The optional `make pilot-delivery-browser` also needs Playwright Chromium and verifies both directions of the links at 1,440 and 390 pixels. Each uses a disposable demo database and Git repository. The model can also stop without producing a change.

For a run in your own local demo, start `make start-device`. Use a second terminal in the same checkout with the account configured for a demo administrator. Run the following in Bash, from a commit containing the original examples.

```sh
export PATH="$PWD/.local/bin:$PATH"
umask 077
work=$(mktemp -d)
python3 -B scripts/delivery_trial.py --jobs 48 > "$work/additional.ndjson"
ensemble corpus check "$work/additional.ndjson"
args=(--repo . --commit "$(git rev-parse HEAD)" --plan examples/intake/setup-plan.json
      --team-only --holdout examples/holdouts/setup.json
      --fleet "$work/additional.ndjson" --out "$work/setup.bundle")
ensemble solve "${args[@]}" "Make onboarding better." > "$work/preview.json"
jq '{source,actor,workspace,goal,checker,fleet,holdout,approval}' "$work/preview.json"
```

Read the selected file and all three sets of requirements. The [sample additional file](results/check-delivery/additional.ndjson) is also available for inspection. After reviewing the exact local file, approval and workspace, run the same request.

```sh
approval=$(jq -er .approval "$work/preview.json")
ensemble solve "${args[@]}" --approve "$approval" "Make onboarding better." > "$work/receipt.json" &&
  jq -e '.verified and .holdout.passed and .fleet.passed' "$work/receipt.json" &&
  git bundle verify "$work/setup.bundle"
```

Use the [normal Git review steps](intake.md#review-a-delivered-git-commit) before applying changes. A failed command does not confer acceptance. On a mismatch, inspect the JSON action `withheld`, the evaluation mission ID and grades. With an interrupted response, repeat the same approved command with an unused output path. Do not copy a previous bundle to stand in for the missing result.

## Check a change across two files

For the [portfolio example](portfolio.md), the local model team chose the invitation flow and edited both `destination.js` and `invitation.js`. The entry function decides where a visitor goes after login. Its helper decides whether an invitation is still current. The selected check improved from 23/48 to 48/48. Another 18 checks passed on the reviewer's machine.

The owner supplied 36 jobs, each covering all eight combinations of invitation, membership and consent at one additional invitation age. The first run deliberately expected a visitor without membership or consent to reach the workspace in one case. The checker disagreed. Changing the answer required fresh approval of the additional file. The programming mission and selected patch stayed the same.

| Additional suite | Matched | Independently replayed | Git bundle |
| --- | ---: | ---: | --- |
| [One wrong answer](results/check-invitation/rejected.json) | 287/288 | 36/36 jobs | Withheld |
| [Corrected](results/check-invitation/accepted.json) | 288/288 | 36/36 jobs | Exported |

The retry returned the same evaluation and verdict. Git verified the bundle, its parent and both changed files. The original checkout stayed clean. The [mobile review](screenshots/two-file-checks.png) shows both results. A disagreement warrants inspection of the expectation as well as the program.

**Replay** with `make delivery-audit`. This runs the original checklist and this two-file example. **Run again with a model** using `make pilot-delivery-portfolio`. This also needs Playwright Chromium and checks the links between the programming mission, plan and additional tests at 1,440 and 390 pixels.

To try the two-file case from your own local service, use the same local setup and administrator profile as above. From the repository root, preview the corrected [extra checks](results/check-invitation/additional.ndjson).

```sh
umask 077
work=$(mktemp -d)
python3 -B scripts/delivery_trial.py --return-flow --jobs 36 > "$work/additional.ndjson"
ensemble corpus check "$work/additional.ndjson"
args=(--repo . --commit "$(git rev-parse HEAD)" --portfolio examples/intake/portfolio.json
      --team-only --holdout examples/holdouts/return.json
      --fleet "$work/additional.ndjson" --out "$work/invitation.bundle")
ensemble solve "${args[@]}" "Make onboarding better." > "$work/preview.json"
jq '{source,actor,workspace,goal,checker,fleet,holdout,approval}' "$work/preview.json"
```

Review the selected product area, exact sources, checks and recipients. Verify `fleet.helpers` names `examples/intake/invitation.js` and `currentInvitation`. Approve using the [same steps as the checklist](#try-it-on-a-fresh-delivery), substituting `invitation.bundle` for `setup.bundle`. Keep the approved source unchanged.

## Check every combination after a repair

On 1 January 2027 the on-device team received “Make onboarding better.” The [portfolio](../examples/intake/finish-portfolio.json) supplied a profile step and a getting-started checklist, each with examples and two weeks of synthetic counts. The intake policy selected **Getting started**. A verified user who completed exactly the required number of steps could not finish.

The team changed `completed > required` to `completed >= required` in [one function](../examples/intake/finish.js). The original score went from 30 to 36 of 36. A [separate local suite](../examples/holdouts/finish.json) went from 10 to 12 of 12. Each of the following two checks used that same change and verifier decision.

| Owner's rule | Examples matched | Replayed jobs | Local bundle |
| --- | ---: | ---: | --- |
| [One intentional disagreement](results/check-finish/rejected.json) | 32,767 of 32,768 | 64 | Withheld |
| [Corrected rule](results/check-finish/accepted.json) | 32,768 of 32,768 | 64 | Exported |

The [approved matrix](results/check-finish/additional.ndjson) checks both verification states, 0 to 127 completed steps and 32 to 159 required steps. The first version changes one expected answer. It lets an unverified person who completed none of 32 steps finish. This is a deliberately incorrect expectation. The rehearsal fixes the expectation after inspecting the disagreement. The service never revises an owner's rule. Changing the rule needs a new approval.

Run `make delivery-audit` to reconstruct the selected change and check the recorded results without using a model. The replay derives the expected answer separately for each tuple, requires exactly the one injected difference, and checks traces and grades against a freshly built checker. The recorded bundles from repeated exports had identical trees and different commit times. The recorded approval and manifest identify this historical run.

In a second local run on 1 January 2027, the same incorrect expectation withheld the export and the corrected rule passed all 32,768 examples. A retry produced identical JSON and Git bundle bytes. The retry test uses the [recorded verdict time](intake.md#review-a-delivered-git-commit) for the review commit. Earlier exports could produce different commits for the same tested tree when the command ran in a later second.

On a prepared Mac, `make pilot-delivery-matrix` starts a fresh local trial. For an interactive run with `make start-device` and the demo administrator, use Bash.

```sh
export PATH="$PWD/.local/bin:$PATH"
umask 077
work=$(mktemp -d)
python3 -B scripts/delivery_trial.py --finish-matrix --jobs 64 > "$work/additional.ndjson"
ensemble corpus check "$work/additional.ndjson"
args=(--repo . --commit "$(git rev-parse HEAD)" --portfolio examples/intake/finish-portfolio.json
      --team-only --holdout examples/holdouts/finish.json
      --fleet "$work/additional.ndjson" --out "$work/checklist.bundle")
ensemble solve "${args[@]}" "Make onboarding better." > "$work/preview.json"
jq '{source,actor,workspace,goal,checker,fleet,holdout,approval}' "$work/preview.json"
```

Read the input ranges and rules. Compare `fleet.template.digest` to the original manifest and `fleet.fileSHA256` to the file. The 64 jobs cover 512 cases each. With one retry at 45 seconds, `fleet.maximumWorkerSeconds` is 2,925. The demo allows 3,600. The rehearsal also confirms that changing the duration to 60 seconds would exceed this allowance before asking a model to start. Local verification and replay take additional computer time. To authorize the reviewed preview, use the [same steps as the checklist](#try-it-on-a-fresh-delivery) with `checklist.bundle`.

The CLI checks workspace limits before launch. The API independently checks those limits, the original matrix digest and the digest of the substituted program and tests. The complete matrix must be disjoint from development and private inputs. The reviewer can test each input for membership by checking its arguments against the corresponding ranges. The additional checker only needs one page of cases at a time. This trial measures whether a real edit passed 32,768 examples. It makes no claim about concurrent workers or customer behavior.

## Test a delivered event handler

For [an object argument](function-checks.md#test-an-event-object), supply the same `objectFields` list on the definition line of an explicit workset. For a JavaScript decision matrix, use `matrix.objectInput` and give each axis the matching property name. The approval preview shows the names in order. A different order, missing field or change from object to positional arguments stops the submission. The replacement program must keep the original calling convention and all test inputs.

Run `make pilot-delivery-event` to exercise this path with a checklist. The original cases and private checks use smaller checklist sizes. The additional matrix covers verified and unverified users, 0 to 127 completed steps and 32 to 159 required steps. The first run deliberately marks an unverified visitor with no completed steps as ready. It must withhold the bundle. After correcting that expectation, the rehearsal requires all 32,768 cases in 64 jobs to pass and replay. A separate Node comparison executes only the two fixed reference functions.

## Data and authority

* The [original plan](intake.md) or [portfolio](portfolio.md) fixes the approved source and development tests. The fleet cannot change the priority selection. It supports one JavaScript entry file and up to three declared helpers. The change can affect just a helper, both the entry point and a helper, or two approved statements in one file.
* `--holdout` stays on the reviewing computer. `--fleet` **uploads its additional cases and expected answers to the local workspace** only after the selected change passes the original suite and any private holdout. Use [the regular corpus format](evaluations.md#how-to-supply-cases) with the original code, explicit use permission and provenance. Use explicit groups for one or more files, or a [decision matrix](matrices.md) for a single JavaScript file with a Boolean result. CEL policies cannot replace a delivered JavaScript program. Both the reviewer and the API check the original file bytes, entry point and ordered helper list. The service substitutes the matching files from the selected delivery. Extra files, missing helpers, changes to their order or names, and repeated example inputs are rejected. Inputs must be distinct across jobs, development examples and private checks. Only the reviewer knows the private checks.
* The [server](../internal/httpapi/corpus.go) accepts this route only in a local demo with the same owner, workspace, device and evaluator. It derives the replacement from the recorded patch. Registration and dispatch happen in one transaction. The new source is reserved for that verification. It cannot be offered to another lead or launched independently.
* No model chooses tests, answers, extra permissions or worker limits. Checkers receive the changed program and assigned cases. They cannot see the development conversation or other workers' inputs. Dispatch, lease renewal, result recording and command retries depend on the original release still being valid. A withdrawn release prevents acceptance. The local reviewer also rechecks the delivery after replay.
* The original mission's **Evidence** tab shows up to six recent runs for that revision. Each evaluation links back to the original. Counts describe the service's grades. Only the local receipt confirms replay and export. The check controls this `solve` command. It does not remove existing workspace access to the original patch or impose a universal publication rule.
* The activity traces contain job identities and digests. No timing target was requested. These receipts can detect changes relative to the published records. They are unsigned and do not authenticate the computer or its clock.

The [separate publication workflow](connected-portfolio.md#require-extra-owner-checks-before-github-contact) can require operator-pinned examples for every authorized GitHub delivery. This local command does not contact GitHub, merge, or deploy.
