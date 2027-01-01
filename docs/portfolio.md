# Choose a reversible onboarding improvement

`ensemble solve --portfolio` accepts a broad goal with a reviewed list of product areas, a common outcome and independent examples. It tests the current behavior before proposing a change. The intake policy makes the priority decision. A local lead and its team then work on the selected defect. The owner can inspect both decisions separately.

For a connected deployment, [detach private tests and publish a verified change](connected-portfolio.md). The workflow below keeps model calls and the resulting Git bundle local.

## Try it on this repository

Use [the on-device setup](on-device.md) and leave `make start-device` or `make start-full` running. From a second terminal in the checkout, preview the [sample portfolio](../examples/intake/portfolio.json).

```sh
export PATH="$PWD/.local/bin:$PATH"
umask 077
review_dir=$(mktemp -d)
revision=$(git rev-parse HEAD)
ensemble solve --repo . --commit "$revision" --portfolio examples/intake/portfolio.json \
  --out "$review_dir/change.bundle" --team-only "Make onboarding better." \
  > "$review_dir/preview.json"
jq '.source.selection // .selection' "$review_dir/preview.json"
```

The preview executes committed JavaScript in the [protected checker](function-checks.md) on this machine. It makes no model calls and uploads no product data. For an eligible choice it reads the local service's account and device configuration to bind the approval. Inspect the portfolio itself, the selected files in the exact commit, the checker, destination, workspace audience and limits.

| Entry cohort | Reached workspace in 24 h | Did not reach it | Tests passing on the base | Decision |
| --- | ---: | ---: | ---: | --- |
| Profile | 600 / 1,400 | 800 | 12 / 12 | No reproduced defect |
| Workspace setup | 387 / 510 | 123 | 46 / 54 | Eligible, second |
| Invitation return | 253 / 405 | 152 | 23 / 48 | Selected |

These are synthetic, disjoint cohorts. The largest observed gap has a passing suite. The policy leaves it alone. The invitation case has 29 more non-completions than the other reproducible defect. Ensemble selects the two related [invitation](../examples/intake/invitation.js) and [destination](../examples/intake/destination.js) functions. The numbers cannot say why users left or how many would return after a fix.

After deciding to grant this exact scope, run the same command with the digest of the preview. Keep the output directory outside the repository.

```sh
ensemble solve --repo . --commit "$revision" --portfolio examples/intake/portfolio.json \
  --out "$review_dir/change.bundle" --team-only \
  --approve "$(jq -er .approval "$review_dir/preview.json")" "Make onboarding better." \
  > "$review_dir/receipt.json"
git bundle verify "$review_dir/change.bundle"
```

The command repeats the local survey. If the approval still matches, the service receives only the chosen files, the associated protected suite, and the chosen brief with a short explanation of the selected counts and baseline. The other areas' files, suites, descriptions and raw measurement rows stay local. The owner gets the full comparison in the local preview and final receipt. Protect both files.

[The usual retry and export rules](intake.md#one-command-after-review) apply. The service must verify the combined change. Before writing the bundle, the client checks the original commit, the current mission and patch, the independent checker identity, the selected suite, its original passing count and the corrected result. No checkout, branch, remote or issue changes.

## Measure the result after release

For a connected pilot, use [`pilot-review --outcomes`](pilot-review.md#add-a-product-follow-up) with the GitHub evidence. For a local review bundle, use the steps below.

A passing change settles the protected examples. To find out whether the chosen step changed for visitors, keep the exact `receipt.json`, `change.bundle` and input portfolio from this run. Record `shasum -a 256 "$review_dir/receipt.json"` separately when you accept the delivery. Keep the receipt digest in the owner's trusted record. Computing it anew from an untrusted export would let someone replace the evidence.

After the owner releases the reviewed change and the observation window closes, fill out a copy of [followup.json](../examples/intake/followup.json) and run this command from the checkout.

```sh
ensemble outcomes compare --receipt-sha256 "$saved_receipt_digest" \
  "$review_dir/receipt.json" "$review_dir/change.bundle" \
  "$original_portfolio" "$later_observations" > "$review_dir/comparison.json"
```

- Set `reviewedCommit` to the review commit in the receipt. Confirm independently which change actually went live. A squash, merge or further edit may make that a separate review.
- Use timestamped windows that include `from` and exclude `until`. The baseline must close by `effectiveAt` and the next window must start at or after it. Use offsets or UTC. Include enough time for each cohort to complete the metric. When the receipt records a verdict time, the baseline must close by that verdict and the reported rollout must follow it or coincide with it.
- Reuse the same CSV columns, order, definitions, filter and groups. Enter aggregate counts for new, disjoint cohorts. Specify `periodColumn` when the data has a separate cohort label. The comparator checks for one selected row per group and label within each window, and rejects any selected label shared between windows. Without this optional field it cannot check labels.
- Review every group, including those outside the change. Rates use total successes divided by total trials across the chosen rows. The difference in percentage points uses the exact fractions before rounding. A tiny change may display as zero. `direction` retains the sign.

The command runs offline. It binds the four input files by digest, reproduces the original group choice from the protected scores and rejects an unverified handoff. It does not execute the change or rerun Git, models or checks. Keep the report private. It includes group names, dates, counts and digests. It omits CSV rows and period labels. Confirm visitor identity, exposure, missing data, comparable conditions and other simultaneous changes independently. The report describes an observation. It cannot identify a cause or authorize the next change.

### Try it with the saved handoff

The [archived invitation repair](results/portfolio/return.json) predates recorded verdict times. The observation dates and later counts in this exercise are fictional. No deployment took place. From the repository root with `ensemble` and `jq` available, extract the receipt as compact JSON with one trailing newline.

```sh
dir=$(mktemp -d)
jq -c '.receipt' docs/results/portfolio/return.json > "$dir/receipt.json"
ensemble outcomes compare \
  --receipt-sha256 bb665e760824d9ef9ffa393386af67e31e703b71e1023e19db410577b8eb8a71 \
  "$dir/receipt.json" docs/results/portfolio/return.bundle \
  examples/intake/portfolio.json examples/intake/followup.json \
  | jq '.groups[] | [.group, .before.percent, .after.percent, .percentagePointChange]'
```

| Step | Before | Later | Change in percentage points |
| --- | ---: | ---: | ---: |
| Invitation return (selected) | 253 / 405 | 294 / 420 | +7.5309 |
| Workspace setup | 387 / 510 | 387 / 510 | 0.0000 |
| Profile | 600 / 1,400 | 574 / 1,400 | −1.8571 |

The invitation rate rose from 62.47% to 70.00%. The profile rate fell. Investigate the decline before deciding to expand.

## Check additional examples privately

Add [`--holdout examples/holdouts/return.json`](owner-checks.md) before the goal in both commands. The local export then requires every extra case to pass. The selected area and the service verdict stay the same. To have a second team check both files together after that, see [the additional delivery checks](check-delivery.md#check-a-change-across-two-files).

## Find the files for known product behavior

Before the [protected comparison](#compare-without-starting-a-mission), an operator can supply the owner’s expected outcomes and the names of the entry points without looking up every file. This local command does not launch a mission. You can skip it when you already know the paths.

In a trusted checkout, start with the regular portfolio format. In each area and helper, supply a function name, a path or both. Omit the field you need to find. The operator must approve one specific folder for reading and a full Git commit. All entries must be inside that folder. This example removes all four file paths from the sample. It uses `jq` only to prepare the example and compare the results.

```sh
set -eu
umask 077
private_dir=$(mktemp -d)
revision=$(git rev-parse HEAD)
jq 'del(.areas[].checks.path,.areas[].checks.helpers[]?.path)' \
  examples/intake/portfolio.json >"$private_dir/goals.json"

ensemble snapshot locate --repo . --commit "$revision" --under examples/intake \
  --out "$private_dir/portfolio.json" "$private_dir/goals.json" \
  >"$private_dir/paths.json"
jq '.matches' "$private_dir/paths.json"
jq -e --slurpfile original examples/intake/portfolio.json \
  '. == $original[0]' "$private_dir/portfolio.json"
```

Omit `--out` for a preview. The receipt gives the commit, folder, count of files inspected and skipped, input and resolved portfolio digests, and one match per requested function in plan order. Areas and helpers start at one. `located` is `path`, `function` or `confirmed`. Treat the receipt as private because it identifies files. The full resolved portfolio contains the original data and protected answers. Review it locally and run `snapshot prepare --portfolio` on it **at the same commit**. Compare `selection.portfolioSHA256` with `portfolioSHA256` on the receipt. Use the same portfolio for any later outcome comparison.

* The reader uses [literal path arguments](https://git-scm.com/docs/git), a [recursive tree listing](https://git-scm.com/docs/git-ls-tree) and [local object reads](https://git-scm.com/docs/git-cat-file). Uncommitted files, symlinks, executable files, disallowed paths and non-JavaScript files cannot be selected. Directory metadata is limited to 512 KiB. Choose a smaller directory if it has more than 256 eligible nonempty `.js` files of at most 3,200 bytes. The local reader rejects disallowed content even in another candidate. Approve only a directory you can inspect.
* Only the first `function name(` or `export function name(` after whitespace is recognized. Files with more than 100 line breaks are ineligible. This is a conservative name lookup. It never evaluates JavaScript, discovers dependencies, writes expected answers or changes an existing file. An ambiguous name needs an explicit path. For files with introductory comments use the normal exact-path workflow.
* An entry or helper mismatch, duplicate file, missing group or invalid set of examples stops the lookup. The next comparison still checks each area independently before any data is submitted.

## Compare without starting a mission

After bootstrap, `make checker` builds the local checker. No database, credentials, inference or running service are needed to prepare or verify this input. Use a private fresh output directory.

```sh
export PATH="$PWD/.local/bin:$PATH"
make build checker
umask 077
survey_dir=$(mktemp -d)
revision=$(git rev-parse HEAD)
ensemble snapshot prepare --portfolio --commit "$revision" \
  --out "$survey_dir/chosen.json" examples/intake/portfolio.json > "$survey_dir/survey.json"
jq '{action,sha256,selection}' "$survey_dir/survey.json"
ensemble snapshot check --portfolio --commit "$revision" \
  examples/intake/portfolio.json "$survey_dir/chosen.json" > "$survey_dir/repeated.json"
```

An all-clear survey produces `action: "no_change"` and leaves the output file absent. In that case stop after reading the survey. For a selected change, `snapshot check` runs the survey again and compares the exact prepared upload. Compare the two `selection` objects too if reviewing all losing areas and the original input digest. `solve` binds both to its approval. A regular [reviewed import](intake.md#import-and-use) still needs an authorized destination and receipt digest. The local selection confers no right to send work to a hosted model.

## Start from a browser review

On an administrator account in the local [Qwen console](on-device.md), open **Workspace** and choose **Import JSON snapshot**. Select `chosen.json` from the two-file comparison above. Use **Add portfolio survey** in the preview to attach `survey.json`. A no-change survey has no selected source to launch.

The browser checks that the survey names the same commit, source digest, byte length, selected file paths, file hashes, check count and local checker. It recalculates the order using the supplied counts, baseline results and the tie rules below. A mismatch stops the review. The comparison and unselected areas stay in the tab. A consistent survey is still a claim by the preparer. Use `ensemble snapshot check --portfolio` on the trusted checkout to reproduce it.

Review the selected brief and goal, then choose **Start or resume mission**. The browser sends the goal, the exact selected JSON bytes, their digest and the device profile. The [local endpoint](../internal/httpapi/local_solve.go) requires a fresh administrator in the displayed account. It rechecks the model binding, imports the source, starts one team-only mission and records its receipt in a single transaction. Losing the response is recoverable. Repeat the same review, goal and account on the same checker to reopen that mission. The team can make up to 96 local model calls and must pass protected verification. It cannot publish a change.

The combined command takes a selected snapshot up to 3,140,000 bytes to leave room for base64 and the goal within the 4 MiB HTTP limit. The regular snapshot import retains its usual limit. Use `ensemble solve` for a local Git review bundle or for a distinct run with a new run ID. A [connected portfolio](connected-portfolio.md) uses a separate review process with private checks held by the verifier.

### Browser delivery check

A desktop session and a separate 375-pixel session opened the same local mission using a created and a matched survey for commit `73f442d75536619dc3660a2b78cf087ba984b7a4`. Only the selected invitation snapshot was in the request body alongside its digest, checker binding and goal. The two requests shared one execution with 20 local model calls and 12 accepted tasks. Four proposals fell short with 24, 23, 24 and 47 of 48 checks. The combined change passed 48/48, up from 23/48. A separate 48-case check rose from 24 to 48. Applying the patch to an independent Git index reproduced tree `2ce78b81fbfe9efbe243333c6bac7198c1327cbd` from the local review bundle.

The [browser tests](../web/tests/intake.spec.ts) exercise launch and retry without requiring inference. The [recorded command-line runs](#both-recorded-runs) below supply separate replayable Git evidence.

## Supply a portfolio

* Give `name`, one `outcome` using the [aggregate measurement format](measurements.md), and 2–12 `areas`. Use comparable, mutually exclusive groups over the same observation period and exposure definition. The owner is responsible for those assumptions. The supplied counts alone cannot detect overlap, missing records or confounding.
* Each area has one exact `group`, a `brief` and [protected function checks](function-checks.md#write-a-small-contract). Every measured group after filtering must have one area. The entry and helper paths select the files directly. The paths must be disjoint across areas. Ensemble reads one immutable commit, ignores working files and validates every suite before exercising any area.
* The rule first excludes areas with no recorded gap or no failing test. Among the rest it maximizes total recorded non-completions. A tie favors the lower completion rate, then ascending group name. The rule compares integer counts before rounding. Use this mode only if that rule matches the goal. Use [a single plan](intake.md#one-command-after-review) for a mandatory target.
* A missing file, inconclusive check or invalid measurement stops the comparison. If all areas are ineligible, the command returns `action: "no_change"` locally, with no approval, service request or output bundle. An old approval cannot override that decision. An unrelated area changing also invalidates the approval, even when the selected files are unchanged.
* The command authorizes work on one area. It cannot broaden its editing rights to another area when a fix fails. The normal call and repair limits still apply. The preflight surveys are local work outside the mission ledger and earn no simultaneous-worker credit.

## Test the choice

`make checker` runs the real guest on this example. The test changes one supplied count from 187 to 87, keeping all code and checks identical. Setup now has 223 non-completions and should replace invitation return. It also checks the no-change response, a changed losing brief, dirty working files and the boundary of the selected upload. `go test ./internal/intake` covers exact ties, rounding, reversed order, an interrupted survey and invalid or overlapping areas.

## Both recorded runs

Two real local Qwen3 missions started from the [same product commit](https://github.com/eoisa/ensemble/tree/577e8d44419529e6f054c9bdd21f2f020bf35885). Each had the goal **Make onboarding better.** The command's intake policy chose the area. The lead used its team and the protected checker to produce the change. These were synthetic exercises with no remote publication.

| Original counts | Changed one setup count |
| --- | --- |
| [Invitation return receipt and patch](results/portfolio/return.json) | [Workspace setup receipt and patch](results/portfolio/setup.json) |
| The team corrected the eligibility condition and treated a 30-minute invitation as expired. | The team corrected the last-step comparison so a completed setup reaches the ready state. |
| 20 model calls, 12 accepted tasks | 14 model calls, six accepted tasks |
| Original tests 23/48 → 48/48 | Original tests 46/54 → 54/54 |
| Other inputs 24/48 → 48/48 | Other inputs 36/48 → 48/48 |
| [Two-file Git bundle](results/portfolio/return.bundle) | [One-file Git bundle](results/portfolio/setup.bundle) |

Run `make portfolio-report` from a checkout containing the recorded parent commit. This works with the normal clone in the [quick start](../README.md#run-locally). It creates a private temporary clone, rebuilds both comparisons, checks the exact source SHA-256, runs each protected suite, generates 48 additional disjoint input tuples per change and compares the **entire** tree from the verified patch with the corresponding Git bundle. Both parents and the review and candidate digests in each commit must match. No branch or checkout in the source repository changes.

The report prints any difference between the recorded and current checker builds. Every repeated grade must use the current build. Model calls and task counts come from the original records and are not independently reproduced. The examples share fixtures with development. They demonstrate that the policy responds to the supplied evidence and the two changes passed testing. They cannot establish general model accuracy or an increase in live activation.

## Try the same visit on both versions

After [installing the project and Chromium](../README.md#verify), run `make first-day` from the repository root. Open `.local/first-day/index.html` in a browser. The file is self-contained and works offline.

Choose **Return from sign-in** and move the invitation age between 29 and 30 minutes. Try withdrawing consent. **Finish setup** lets you change how many steps are required and how many have been completed. Expand **Compare the running code** for the functions that produced the two screens. The page renders two separate proposed changes, each beside the original. It never combines them into a new release.

The build first repeats the full two-bundle check above. It reads exactly three source blobs at the original commit and the corresponding three from the reviewed commits. Independent SHA-256 pins in [the builder](../scripts/first_day.py) restrict the page to these six short public examples. The page includes no owner input, network services or arbitrary patch loader. Do not use a browser as an evaluator for unreviewed output.

[The Chromium test](../web/first-day.mjs) exercises the presets, keyboard and screen layouts, then changes actual page inputs and compares the resulting decisions with a separate rule. It covers every whole minute from 0 to 60 for all eight combinations of invitation, membership and consent, plus every pair of completed and required counts from 0 to 8. This evenly weighted grid includes many intentionally invalid cases. It measures the example's boundary behavior. Customer activation needs a separate live measurement.

The first local run in Chromium passed 243/488 invitation visits on the original code and 488/488 on the proposal. Of the 245 corrected cases, 244 were missing exactly one eligibility condition and one had a valid member with consent right at expiration. The setup proposal passed 81/81 versus 73/81 on the original. It fixed all eight instances where completed and required counts were equal and positive. The test also checks widths from 320 to 1,440 pixels and rejects unexpected requests or browser errors.
