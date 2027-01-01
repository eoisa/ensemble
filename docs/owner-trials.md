# Test a set of goals on your own checkout

Before relying on a team, choose a small set of changes you would actually want. For each one, pin the starting Git commit, write an ordinary protected test and reserve additional examples that the agents cannot see. Decide what counts as success before seeing any result. Include the difficult requests.

`ensemble trial` runs up to 32 independent [local solves](intake.md#one-command-after-review) sequentially. Review the whole set once. One goal can use a [portfolio of measured outcomes](portfolio.md), another a plan that already specifies the files. Each accepted result is a separate verified Git bundle based on its pinned commit. The command never combines branches, contacts GitHub, starts hosted models or installs packages.

The [learning community study](community.md) uses this same command on a twelve-file product. It includes a healthy area with many drop-offs, another with a higher drop-off rate, and changes that need up to four coordinated edits.

## Try two public examples

After [local model setup](on-device.md), leave the demo running. In another terminal at the project root, copy the public fixtures into a private directory outside the checkout. The command reads files from Git objects. Uncommitted edits are excluded.

```sh
export PATH="$PWD/.local/bin:$PATH"
umask 077
work=$(mktemp -d)
revision=$(git rev-parse HEAD)
cp examples/intake/portfolio.json examples/intake/setup-plan.json "$work/"
cp examples/holdouts/return.json examples/holdouts/setup.json "$work/"
cat > "$work/goals.json" <<EOF
{
  "version": 1,
  "study": "intake-v1",
  "cases": [
    {
      "id": "entry",
      "goal": "Make onboarding better.",
      "commit": "$revision",
      "portfolio": "portfolio.json",
      "holdout": "return.json",
      "teamOnly": true
    },
    {
      "id": "checklist",
      "goal": "Make it possible to finish setup.",
      "commit": "$revision",
      "plan": "setup-plan.json",
      "holdout": "setup.json"
    }
  ]
}
EOF
ensemble trial --repo . --suite "$work/goals.json" --out "$work/result" > "$work/preview.json"
jq . "$work/preview.json"
```

The preview runs any portfolio surveys and private baseline checks locally. It checks the loopback session and on-device profile for each proposed mission. It starts no model work, creates no result directory and uploads no files. Review each goal, source digest, selected paths, workspace, actor, thread audience and private baseline. Review `maxModelTurns` across the complete set. Keep the preview private.

Only after reviewing it, pass the top-level approval digest.

```sh
approval=$(jq -er '.approval' "$work/preview.json")
ensemble trial --repo . --suite "$work/goals.json" --out "$work/result" --approve "$approval"
jq . "$work/result/report.json"
```

## Bring your own examples

* Keep the suite and each referenced JSON file together in a private directory. Use simple adjacent filenames. Each case has a unique ID, a full lowercase commit ID, a goal and exactly one [plan](intake.md) or [portfolio](portfolio.md). Keep [additional owner checks](owner-checks.md) separate. They are required for every proposed change. An ineligible portfolio can omit them.
* Use a dedicated demo workspace and approved synthetic or de-identified material. The demo has development credentials. The workspace sees the goal, selected source and protected suite. The model sees its authorized inputs. `teamOnly` includes the team's discussion, visible in the workspace, and excludes other discussions. Omit it for no thread.
* The preview, approval and output receipts can reveal goals, paths, aggregates or group names. The local holdout inputs and their digest never enter a model request, mission or service idempotency key. For a meaningful estimate, reserve fresh products and fixtures. Avoid repeated questions with cosmetic variations. Keep old attempts in the denominator.
* The output path must be new with an existing writable parent outside the repository. The command checks all inputs again and binds them to the approval before submitting any work. No approval carries over to another workspace, account or changed review. Record Ensemble commit separately. The protocol binds source and model profile, and does not attest to the server binary.

## Read the result

`plan.json` preserves the approved selection. `report.json` lists **every** planned case, including the ones that did not finish. For each accepted delivery, compare the numbered receipt, patch and bundle with the SHA-256 values in the report. Keep bundles as sensitive as source. Follow the [Git review instructions](intake.md#review-a-delivered-git-commit) before applying any change.

| Case status | What happened |
| --- | --- |
| `accepted` | The selected patch passed the original tests and all additional private examples. The bundle and receipt were written. |
| `withheld` | An additional example failed. The receipt includes group scores. There is no bundle. |
| `stopped` | The team failed or got blocked. The next independent case may still run. |
| `no_change` | Portfolio selection found no eligible work. No mission ran. Excluded from the change count. |
| `unconfirmed` | An interrupted submission, pause, cancellation, changed identity or verification problem stopped the sequence. Check the console before acting. |
| `pending` | The sequence stopped before this case. |

Use `accepted / plannedMissions` for the fraction of planned changes delivered. Include failures, missing results and interruptions. `modelTurns` counts device turns on the mission records obtained, including reused missions. `missionMillis` spans the recorded creation and last update. Neither measures this invocation's incremental work. The command returns success for an approved run only if there was at least one proposed change and every planned change was accepted. A test pass gives no evidence that real users finished onboarding more often.

## Recheck accepted changes offline

Retain the **Report SHA-256** printed on standard error in a separate trusted place at the time of the trial. A later reviewer needs the suite, original input files and Git objects, result directory and matching local checker. No service, credentials or model are needed. Supply the saved value as `report_sha`.

```sh
ensemble trial-replay --repo . --suite "$work/goals.json" --results "$work/result" --report-sha256 "$report_sha"
```

The replay matches the report to the original plan. It reconstructs the source selection for each accepted result, checks the receipt, diff and bundle digests, reapplies the saved diff, and reruns the original and additional private examples. The replay verifies the bundle by its recorded digest. It does not import it. A digest alone cannot authenticate a report obtained from an untrusted source.

The replay requires at least one accepted case. It returns nonzero if any accepted result cannot be independently reproduced. Read `allAccepted` separately. Replaying all accepted results can succeed even when a team failed other cases. Failed changes have no exported patch. This procedure cannot regrade them or detect a later withdrawal in the service.

### Which changed files mattered?

Add `--check-files` to a replay to see what the supplied examples demand. For each accepted delivery, the CLI first requires a full successful replay. It then restores each changed file to the original **one at a time**, keeping every other change. When there is only one changed file the protected baseline from the replay is the answer.

```sh
ensemble trial-replay --check-files --repo . --suite "$work/goals.json" \
  --results "$work/result" --report-sha256 "$report_sha" > "$work/files.json"
jq -r '.fileChecks[] | .id as $case | .files[] |
       select(.stillPasses) | [$case, .omitted] | @tsv' "$work/files.json"
```

- A false `protectedPassed` means at least one original check failed without that edit. Private checks are skipped and `privatePassed` is absent.
- A true `protectedPassed` followed by a false `privatePassed` means the additional owner examples caught a difference.
- A true `stillPasses` means **both suites still passed without this edit**. Ask what requirement it serves and whether a further example is needed. Passing one omission at a time cannot establish that two edits are safe to remove together.

A reported `removedDirectCall` is a separate reason to inspect the design. For example, an edit can replace a call to a shared helper with a second implementation of its rule. That change can be necessary for a particular patch to pass even if repairing the helper would be preferable. The hint looks for a call to a declared helper directly after `if (`, `if (!` or `return` in the old statement, with no remaining mention of the name in the edited entry file. Aliases, other expressions, repeated names and comments can hide a removal. The hint neither establishes runtime behavior nor changes the verdict.

This costs up to four additional local reviews per accepted case. The result contains case IDs, hashes, paths and pass flags. It adds no new patch, changes no historical acceptance and makes no service call. Missing evidence, a checker error or a changed input prevents a complete report. A successful command can find edits that deserve review.

## What a real local trial returned

On 31 December 2026 a single Qwen3 4B device ran the two synthetic requests above on [6da9607](https://github.com/eoisa/ensemble/tree/6da9607), with the study name `adoption-sample`. Both bundles passed `git bundle verify`. An offline replay confirmed 102 protected and 30 additional examples across the two deliveries. The two missions recorded 28 model turns in total.

| Request | Additional examples before | After | First run | With one changed expectation |
| --- | ---: | ---: | --- | --- |
| Make onboarding better | 10/18 | 18/18 | Accepted | Withheld, 17/18 |
| Make it possible to finish setup | 10/12 | 12/12 | Accepted | Accepted, 12/12 |

For the second run, copy the files to another private directory and change only `groups[0].cases[0].expect` in `return.json` from `workspace` to `denied`. Preserve the study name, revision, owner and service. Preview the new approval and choose a new output directory. This is an intentional conflict to test the delivery gate. The private test changed the first baseline to 9/18. The first result improved but still missed that test.

The second trial returned a nonzero exit code with both original mission IDs. It emitted only the numbered receipt for the withheld case. The other patch and resulting Git tree stayed identical, though creating a fresh commit changed the timestamp and bundle hash. Its offline replay covered 54 protected and 12 additional examples. The report still counted the original 28 turns. Neither trial contacted a hosted model or published to GitHub. The examples are public teaching material and provide no estimate of real product impact.

## Larger trial previews

A trial of four or more cases compiles the protected WebAssembly checker once within that CLI process. An offline replay does the same for four or more accepted cases. The CLI authenticates the checker again for each survey, each protected review and each set of owner checks. Closing the trial releases the module. Each invocation gets fresh guest state. No answer, score or model call is cached. Small trials still use the interpreter.

On one Apple silicon laptop we ran the first 20, 10 and 4 cases of the learning community study against one disposable loopback service. The earlier CLI came from [3319ee2](https://github.com/eoisa/ensemble/tree/3319ee2), with the same checker bytes, checkout, workspace, case order and destination. Each row used the earlier CLI, the updated CLI twice, then the earlier CLI again. Each comparison required byte-identical preview output including the approval digest. No mission was authorized.

| Cases | Earlier seconds | Updated seconds | Reduction in mean wall time |
| ---: | ---: | ---: | ---: |
| 20 | 85.227, 73.673 | 19.734, 18.875 | 75.7% |
| 10 | 32.129, 34.692 | 8.931, 9.454 | 72.5% |
| 4 | 13.012, 13.657 | 7.773, 7.241 | 43.7% |

These are short local measurements under concurrent load. They describe plan review only. Model inference and hosted work were outside the timer. Both historical two-case trials above retained their original offline outcomes.

The compiled checker also passed a race-instrumented test covering failed changes, cancellation, a replaced checker and use after close. A separate experiment running the entire one-off setup evaluation with Go race instrumentation and the real guest failed to obtain valid baseline evidence under concurrent load. We reproduced that on the earlier CLI too. It withheld the result again with our other large workloads stopped. A diagnostic run identified the six-second baseline execution limit. With the same guest and time limits the [compiled single review](function-checks.md#use-the-compiled-checker-for-one-review) passed under race instrumentation, including the 54 setup examples and five owner examples. The ordinary guest tests passed without instrumentation.

## Compare two runs offline

Run the same suite again with a fresh study ID. Keep the case IDs, order, commits, plans, product counts, owner examples, discussion settings, workspace, caller and model profile fixed. Review and approve both previews separately. Save each report digest away from the results it protects.

```sh
ensemble trial-compare --repo . \
  --suite "$work/first/goals.json" --after-suite "$work/second/goals.json" \
  --before "$work/first/result" --before-sha256 "$first_digest" \
  --after "$work/second/result" --after-sha256 "$second_digest" \
  > "$work/comparison.json"
jq '{retained, gained, lost, unresolved, noChange, before, after}' "$work/comparison.json"
jq '.cases[] | select(.change == "lost")' "$work/comparison.json"
```

Omit `--after-suite` for identical suite files, for example when running the same study on two fresh disposable services. The local service address can differ. The command rejects reused mission IDs, changes to the paired inputs, interrupted trials and missing evidence. It prints no comparison on a validation error. Every accepted change must pass a fresh protected and owner replay before either run is reported. The command checks the sealed plan and both report digests and keeps the original files unchanged. It makes no model calls and performs no publication.

- `retained` counts requests accepted both times. `samePatch` records patch equality for those requests. Different patches can pass the same examples.
- `gained` and `lost` identify changes in acceptance. An unchanged total can mask a lost result.
- `unresolved` includes stopped or withheld requests in both runs. `noChange` counts controls that required no mission.
- `turnsPerAcceptance` includes all recorded model turns, including unsuccessful work. It is `null` when the run accepted nothing. A zero exit means the comparison ran successfully. Review the outcomes before promoting a change.

### How much mission time went into each acceptance?

Read `before.recordedTime` and `after.recordedTime`. Each includes the number of missions, the sum of their recorded durations in milliseconds, subtotals by outcome and the median duration. The nearest-rank 95th percentile is available with at least 20 launched missions. The median is null for an empty sample. A control that needs no change contributes no duration sample. Each case includes `beforeMillis` and `afterMillis`, with zero for these controls.

For `millisPerAcceptance` divide the full sum, including stopped and withheld work, by the number of accepted changes. It is null if there are no acceptances. For example, 90 seconds across two accepted changes and another 60 seconds on a stopped mission cost 75 seconds of mission time per acceptance.

Each timer runs from service creation of the mission to the recorded mission update used by the trial. It can include queueing, pauses and waiting for teammates. Detached owner checks, bundle export, offline replay and preparation fall outside that timer. The durations come from the pinned reports. Replaying a patch does not independently verify them. Concurrent durations can overlap. Compare like hardware, load, account limits and stop policies before drawing a conclusion about speed.

The comparison rechecks selection and owner baselines for stopped or withheld requests. Withheld results have a receipt and no exported patch. It checks the stored group totals against the approved owner tests but cannot rerun that missing patch. Stopped statuses and turn counts come from the retained reports. This does not independently verify service billing, run identity beyond the stored IDs, elapsed time or the effects of deploying a change.

## Recover a lost reply

Keep earlier evidence. Use the same command, study, case IDs, approvals and session identity with a **new output directory**. The stable request keys allow the service to recover an existing mission. Rechecking a delivery against different private cases requires a new preview and approval. The service request remains the same. A fresh study ID requests new missions. A pause or cancellation stops the sequence. The command never resumes a mission, answers an owner decision or overrides a hold.
