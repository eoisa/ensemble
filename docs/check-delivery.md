# Verify the delivered file with a second team

An owner asks “Make onboarding better.” The local team changes a checklist so completing the last required step reaches Ready. The first 54 examples pass, along with 12 private examples on the reviewing machine. Should the owner accept the change?

With `isa solve --fleet`, a separate evaluation runs against the **exact selected file**. The reviewer replays every job on the local checker. A single disagreement blocks that command from exporting a Git bundle.

![Two additional evaluations of one change](screenshots/delivery-checks.png)

[Phone view](screenshots/delivery-checks-mobile.png) · [Receipt for the withheld bundle](results/check-delivery/rejected.json) · [Receipt for the exported bundle](results/check-delivery/accepted.json)

## Replay the example without a model

From a [prepared checkout](../README.md#run-locally), run `make delivery-audit`. No account, server or database is needed for this target. It builds the local WASI guest and [tests the recorded handoff](../cmd/isa/delivery_archive_test.go). It reconstructs the original selection, applies the one-line edit, checks the receipt and input digests, recounts each assignment, and executes all 96 jobs. If your local build has a different identity, the audit reports that difference and checks the synthetic data with your build. A live review still requires the approved checker byte for byte.

| Run | Original checks | Private owner examples | Additional jobs | Additional examples | Local Git bundle |
| --- | ---: | ---: | ---: | ---: | --- |
| [First](results/check-delivery/rejected-trace.ndjson) | 54/54 | 12/12 | 47/48 | 287/288 | Withheld |
| [Second](results/check-delivery/accepted-trace.ndjson) | 54/54 | 12/12 | 48/48 | 288/288 | Exported |

These two runs on 31 December 2026 share one delivery, one verdict and one program. The local Qwen3 4B team replaced `completed <= required` with `completed < required` in [setup.js](../examples/intake/setup.js). Eight original failures became passes. Each additional job checked six distinct inputs. The [first test package](results/check-delivery/rejected.ndjson) deliberately expected `ready` after 2,048 completions of 2,047 required steps. The [second](results/check-delivery/accepted.ndjson) expected `invalid`, as required in the [original brief](../examples/intake/setup-plan.json). The model never edited the tests. The test driver supplied a separately reviewed package and a new approval. Retrying that approval reused the second mission. The source checkout stayed at its initial commit.

The screenshot also records an incorrect working assumption. The lead suggested that `setupStatus` was the wrong target. The team subsequently changed that function. Only the exact edit and independent test results establish what happened. The run did not measure live onboarding.

This exercise shows the effect of a bad expectation. A disagreement requires the owner to investigate the requirement, input and implementation. The harness must never automatically replace a failing answer key. Neither a passing grade nor the number of assigned jobs establishes business impact or concurrent capacity.

The [new review view](assumptions.md#compare-the-plan-with-the-result) puts that statement next to the file, tested function and passing counts in a fresh run. The screenshot above preserves what the owner saw in the first run.

## Try it on a fresh delivery

Use `make pilot-delivery-checks` on a [supported Mac](on-device.md). The optional `make pilot-delivery-browser` also needs Playwright Chromium and verifies both directions of the links at 1,440 and 390 pixels. Each uses a disposable demo database and Git repository. The model can also stop without producing a change.

For a run in your own local demo, start `make start-device`. Use a second terminal in the same checkout with the account configured for a demo administrator. Run the following in Bash, from a commit containing the original examples.

```sh
export PATH="$PWD/.local/bin:$PATH"
umask 077
work=$(mktemp -d)
python3 -B scripts/delivery_trial.py --jobs 48 > "$work/additional.ndjson"
isa corpus check "$work/additional.ndjson"
args=(--repo . --commit "$(git rev-parse HEAD)" --plan examples/intake/setup-plan.json
      --team-only --holdout examples/holdouts/setup.json
      --fleet "$work/additional.ndjson" --out "$work/setup.bundle")
isa solve "${args[@]}" "Make onboarding better." > "$work/preview.json"
jq '{source,actor,workspace,goal,checker,fleet,holdout,approval}' "$work/preview.json"
```

Read the selected file and all three sets of requirements. The [sample additional file](results/check-delivery/additional.ndjson) is also available for inspection. After reviewing the exact local file, approval and workspace, run the same request.

```sh
approval=$(jq -er .approval "$work/preview.json")
isa solve "${args[@]}" --approve "$approval" "Make onboarding better." > "$work/receipt.json" &&
  jq -e '.verified and .holdout.passed and .fleet.passed' "$work/receipt.json" &&
  git bundle verify "$work/setup.bundle"
```

Use the [normal Git review steps](intake.md#review-a-delivered-git-commit) before applying changes. A failed command does not confer acceptance. On a mismatch, inspect the JSON action `withheld`, the evaluation mission ID and grades. With an interrupted response, repeat the same approved command with an unused output path. Do not copy a previous bundle to stand in for the missing result.

## Data and authority

* The [original plan](intake.md) or [portfolio](portfolio.md) fixes the approved source and development tests. The fleet cannot change the priority selection. It supports a single JavaScript file with a named function, including two edits in that file. A plan with imported helper files needs a checker that preserves those files. That case is refused.
* `--holdout` stays on the reviewing computer. `--fleet` **uploads its additional cases and expected answers to the local workspace** only after the selected change passes the original suite and any private holdout. Use [the regular corpus format](evaluations.md#how-to-supply-cases) with the original code, explicit use permission and provenance. Matrix, CEL and multi-file inputs are excluded. Both the reviewer and the API check the exact original path, file bytes and function. Inputs must be distinct across jobs, development examples and private checks. Only the reviewer knows the private checks.
* The [server](../internal/httpapi/corpus.go) accepts this route only in a local demo with the same owner, workspace, device and evaluator. It derives the replacement from the recorded patch. Registration and dispatch happen in one transaction. The new source is reserved for that verification. It cannot be offered to another lead or launched independently.
* No model chooses tests, answers, extra permissions or worker limits. Checkers receive the changed program and assigned cases. They cannot see the development conversation or other workers' inputs. Dispatch, lease renewal, result recording and command retries depend on the original release still being valid. A withdrawn release prevents acceptance. The local reviewer also rechecks the delivery after replay.
* The original mission's **Evidence** tab shows up to six recent runs for that revision. Each evaluation links back to the original. Counts describe the service's grades. Only the local receipt confirms replay and export. The check controls this `solve` command. It does not remove existing workspace access to the original patch or impose a universal publication rule.
* The activity traces contain job identities and digests. No timing target was requested. These receipts can detect changes relative to the published records. They are unsigned and do not authenticate the computer or its clock.

The [separate publication workflow](connected-portfolio.md#require-extra-owner-checks-before-github-contact) can require operator-pinned examples for every authorized GitHub delivery. This local command does not contact GitHub, merge, or deploy.
