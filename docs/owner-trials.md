# Test a set of goals on your own checkout

Before relying on a team, choose a small set of changes you would actually want. For each one, pin the starting Git commit, write an ordinary protected test and reserve additional examples that the agents cannot see. Decide what counts as success before seeing any result. Include the difficult requests.

`isa trial` runs up to 32 independent [local solves](intake.md#one-command-after-review) sequentially. Review the whole set once. One goal can use a [portfolio of measured outcomes](portfolio.md), another a plan that already specifies the files. Each accepted result is a separate verified Git bundle based on its pinned commit. The command never combines branches, contacts GitHub, starts hosted models or installs packages.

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
isa trial --repo . --suite "$work/goals.json" --out "$work/result" > "$work/preview.json"
jq . "$work/preview.json"
```

The preview runs any portfolio surveys and private baseline checks locally. It checks the loopback session and on-device profile for each proposed mission. It starts no model work, creates no result directory and uploads no files. Review each goal, source digest, selected paths, workspace, actor, thread audience and private baseline. Review `maxModelTurns` across the complete set. Keep the preview private.

Only after reviewing it, pass the top-level approval digest.

```sh
approval=$(jq -er '.approval' "$work/preview.json")
isa trial --repo . --suite "$work/goals.json" --out "$work/result" --approve "$approval"
jq . "$work/result/report.json"
```

## Bring your own examples

* Keep the suite and each referenced JSON file together in a private directory. Use simple adjacent filenames. Each case has a unique ID, a full lowercase commit ID, a goal and exactly one [plan](intake.md) or [portfolio](portfolio.md). Keep [additional owner checks](owner-checks.md) separate. They are required for every proposed change. An ineligible portfolio can omit them.
* Use a dedicated demo workspace and approved synthetic or de-identified material. The demo has development credentials. The workspace sees the goal, selected source and protected suite. The model sees its authorized inputs. `teamOnly` includes the team's discussion, visible in the workspace, and excludes other discussions. Omit it for no thread.
* The preview, approval and output receipts can reveal goals, paths, aggregates or group names. The local holdout inputs and their digest never enter a model request, mission or service idempotency key. For a meaningful estimate, reserve fresh products and fixtures. Avoid repeated questions with cosmetic variations. Keep old attempts in the denominator.
* The output path must be new with an existing writable parent outside the repository. The command checks all inputs again and binds them to the approval before submitting any work. No approval carries over to another workspace, account or changed review. Record the harness commit separately. The protocol binds source and model profile, and does not attest to the server binary.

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
isa trial-replay --repo . --suite "$work/goals.json" --results "$work/result" --report-sha256 "$report_sha"
```

The replay matches the report to the original plan. It reconstructs the source selection for each accepted result, checks the receipt, diff and bundle digests, reapplies the saved diff, and reruns the original and additional private examples. The replay verifies the bundle by its recorded digest. It does not import it. A digest alone cannot authenticate a report obtained from an untrusted source.

The replay requires at least one accepted case. It returns nonzero if any accepted result cannot be independently reproduced. Read `allAccepted` separately. Replaying all accepted results can succeed even when a team failed other cases. Failed changes have no exported patch. This procedure cannot regrade them or detect a later withdrawal in the service.

## Recover a lost reply

Keep earlier evidence. Use the same command, study, case IDs, approvals and session identity with a **new output directory**. The stable request keys allow the service to recover an existing mission. Rechecking a delivery against different private cases requires a new preview and approval. The service request remains the same. A fresh study ID requests new missions. A pause or cancellation stops the sequence. The command never resumes a mission, answers an owner decision or overrides a hold.
