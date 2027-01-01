# Review one connected pilot from selection to statement

Use these commands for a [first pilot](first-pilot.md) with detached JavaScript checks. The review joins the chosen Git revision, allowed files, baseline, model routes, GitHub destination, delivered change and settled model charges. Both comparison commands work offline. A workspace administrator exports the delivery from the service.

**Keep the evidence private.** Use a trusted directory outside the source checkout. Give the reviewer the reviewed deployment configuration via `ENSEMBLE_CONFIG` and access to the named reports. Keep credentials, private examples, raw invoices and the publisher's key on their respective systems. A digest helps detect a mix-up. It cannot prove who created a report. Retain the original reports and the two expected digests through an independent, trusted channel.

## Limit a workspace to one pilot

For a fresh, dedicated customer trial, the operator can set `"singlePilot": true` inside that workspace's `policy` object before provisioning. The default is off. Leave the existing identity, spending, source and destination checks in place. The setting requires a connected lead and builder, a pinned detached function verifier and an isolated GitHub check environment for the same snapshot. Use a separate rehearsal workspace for practice.

1. Choose a workspace budget that already bounds the full pilot. Add the approved source and verify the customer, worker and publication settings.
2. Enter the goal and select the pull request and issue update. **Check limits** creates a preview. Review the launch receipt and the [offline evidence](#before-launch) before starting.
3. **Start checked mission** uses the one start. The browser keeps the request ID for a retry of the same draft. If the result is uncertain, first look for the mission in this workspace. Keep its ID. Do not start another workspace to repeat an uncertain external write.

Previewing and rejected submissions do not spend a start. The first accepted mission uses it even if cancelled, stopped immediately or archived. A second request with a different key fails, including one sent to another API replica by another administrator. The original actor can replay the original request with its original key to recover the same receipt, subject to current authentication and access. A standalone evaluation, scripted example or unchecked start cannot consume the launch.

For an opted-in run, verify that `singlePilot` is `true` in the saved launch receipt, offline plan, delivery record and final comparison. The launch, plan and comparison must agree. The receipt reflects the rule when the operator started this mission. It cannot certify that an operator kept the rule enabled afterward. Older exports without this field carry no evidence of a single-launch restriction. Keep the original CLI and evidence for those trials.

The service checks the existing mission rows while holding the workspace writer lock. The mission and command receipt commit in the same transaction. An operator cannot enable the setting on an already used workspace. Reapplying the same deployment preserves the limit. Deliberately changing the deployment to remove it requires the [normal change procedure](connected.md#change-an-existing-deployment).

This limits **mission starts in one database**. It does not validate the contents of an offline plan, freeze the goal after launch, change existing control permissions, cap an individual external charge or deduplicate work in another workspace. Pausing, resuming, approved corrections and normal steering of that mission remain available. A revised goal or changed budget can still fail the original pilot review. Preserve the recovery fence on a restored database and compare with the external accounts before admitting work.

The two-server test uses separate database pools, a local identity provider and two administrator sessions in one configured workspace. On 1 January 2027, 24 consecutive races with Go's race detector each allowed one start. The other administrator could neither reuse the winner's preview nor launch a second mission. Replaying the winning command returned the original mission before and after a stop. The test runs no task workers and contacts no model or GitHub account.

The five local process tests on 1 January 2027 used the same limit. They checked rejected, changed and accepted owner checks, a model process crash and a publisher crash after a simulated issue edit. Each run recovered the original launch receipt on retry and refused a fresh preview and start. These tests use simulated vendor accounts. A live pilot still needs a statement review and an independent read of GitHub.

## Before launch

Use `umask 077`. The following files have fixed names. Each must be a regular file of at most 4 MiB. Keep an unmodified copy of the exact JSON used for each inspection.

| File under `$work` | How to obtain it |
| --- | --- |
| `selection.json` | The successful `snapshot prepare --out` receipt used by the GitHub inspection, including the selected area for a portfolio. A matching `snapshot check` receipt also works if used for that inspection. |
| `receipt.json` | The [snapshot split receipt](connected-portfolio.md#prepare-a-real-handoff) for those exact bytes. Keep the work area's source and verifier files outside the evidence directory. |
| `models.json` | The authorized [model metadata inspection](model-check.md) from the worker. |
| `destination.json` | The authorized [GitHub destination inspection](github-check.md) from the publisher. |
| `launch.json` | On the connected administrator's **Check limits** screen for this change, choose **Save launch receipt**. Keep the dialog open until review is complete. |

The receipt appears for connected publication drafts with detached checks and no owner hold. It contains the preview ID and time, workspace and snapshot IDs, deployment and source digests, mission budget and owner-check requirement. The preview ID binds the original goal, human account, routes and publication terms without exporting the goal text or person's identity. Review the goal on the screen. A receipt cannot prove a person read it or authorize a write.

An offline preview cannot substitute for either external observation. The reviewer regenerates the expected model roles and GitHub plan without their credentials. Use the same reviewed configuration throughout. The following example sets a ceiling of one US dollar, in microdollars. Replace it with the agreed maximum.

```sh
umask 077
scope=acme/product
ensemble pilot-plan "$scope" "$work" 1000000 >"$work/plan.json"
jq . "$work/plan.json"
```

Read the result, including `ownerChecksRequired` and `unresolvedModelAliases`. The optional [file omission policy](connected-portfolio.md#require-an-observable-contribution-from-every-file) also sets `requireEachFile` in both the launch receipt and the plan. The latter counts lookups where metadata only resolved a requested alias. Check the actual receipt IDs in that case. Record `planSHA256` before launch. The plan does not run a mission, make a budget reservation, change any enforcement or contact a provider. The budget shown in **Check limits** must be within this ceiling. Confirm which repository, issue, product measure, account limits and stop conditions are authorized separately.

Start with **Start checked mission** in that same dialog. Keep the returned mission ID separately. The service recomputes the preview ID before accepting a checked submission. The review requires that same ID, the first goal revision and the same exact mission budget on delivery. A different draft, direct submission, revised goal or later budget increase cannot earn a match. If the run changes, preserve it for investigation. The check does not stop another authorized administrator from starting work independently. Identical previews can share an ID, so check the intended mission ID and account history for additional launches.

## After delivery

Use the approved [terminal login](connected.md#terminal-sign-in) for the pilot workspace. Capture one delivery and its ledger in the same service transaction. Keep the `pilotSHA256` from this administrator export independently.

```sh
ensemble pilot-record "$mission" >"$work/pilot.json"
jq '{pilotSHA256, github, checks, ownerChecksPassed, usage}' "$work/pilot.json"
jq '.github' "$work/pilot.json" >"$work/published.json"
```

The export requires a delivered connected change, a visible verified patch and four confirmed publication effects. The GitHub lineage includes earlier correction rounds. A held or uncertain bill can appear in the export and still prevent the final comparison. Use the recorded `usage.ledgerSHA256` and `usage.accounts` to select the reporting scope for the [independent statement](statements.md). Preserve charges for failed attempts and superseded revisions.

On the authorized publisher, use `published.json` for a [post-delivery GitHub check](github-audit.md#compare-current-state). Save the live result as `audit.json`. Supply a separate `statement.json` with gross USD microdollars and token totals from each provider. Do not copy charges from Ensemble into this file.

## Compare

On the review machine, supply the independently stored identifiers. The expected mission comes from the original run. The two SHA-256 values come from the trusted plan and administrator export. Do not derive all three from the directory being checked.

```sh
ensemble pilot-review "$scope" "$work" "$mission" "$plan_sha" "$pilot_sha" \
  >"$work/comparison.json"
```

A successful report has `comparison` set to `matched`. It includes the preview ID, selected commit, final head, pull request, issue comment, protected scores, owner-check status, approved ceiling, mission budget, recorded spend and statement digest. The two earlier inspections must precede the mission. The GitHub audit must follow the delivery. Keep the service, worker, publisher and reviewer clocks synchronized. If an updated deployment, corrected ledger or new publication invalidates the original evidence, investigate and keep both versions.

For a plan with `requireEachFile`, the delivery record and successful comparison must include `eachFileChecked` set to `true`. The receipt covers the selected change and the configured tests. It carries no per-file scores. The field is absent if the workspace did not require the test.

A mismatch returns a nonzero exit status without a positive report. Inspect the [statement difference](statements.md#independent-comparison), the [publication trace](publication-trace.md) or the original approval before continuing. The command cannot repair a record, repeat publication, prove a report's origin or guarantee the current external state. A passing result says nothing about a live change in customer behavior. Measure that separately after normal review and release.

## Add a product follow-up

For a portfolio pilot, keep the exact original portfolio along with the launch evidence. Save the normal comparison at delivery. Once a repository owner has released the change and a later measurement period has closed, repeat the review with two more files.

```sh
ensemble pilot-review "$scope" "$work" "$mission" "$plan_sha" "$pilot_sha" \
  --outcomes "$original_portfolio" "$later_observations" \
  >"$work/after-release.json"
jq '.outcomes.groups' "$work/after-release.json"
```

Use the [follow-up format and interpretation](portfolio.md#measure-the-result-after-release). Put the final checked PR `head` from the saved comparison in `reviewedCommit`. Confirm the release independently. If the deployed behavior differs, investigate before attributing any observations to this review. The original observation window must close by mission creation, and the reported rollout cannot predate the delivery record's final update.

The command repeats every offline check above. It binds the survey to the approved plan, compares the original protected scores and attaches a separate `outcomes` object to the report. The later counts do not enter the mission record, provider statements or GitHub. Missing evidence, a different head or an invalid comparison returns no positive report. Keep both versions privately. A `matched` review means the delivery evidence agrees. The product metric can still decline.

## Local rehearsal

`make hosted-portfolio` builds the source, splits out the private checks and runs a two-customer rehearsal through the CLI and the local HTTPS service. It compares the final record with simulated model metadata, an instrumented GitHub substitute and a statement derived from the fixture's charges. It then changes a charge by one microdollar and requires rejection. `make hosted-split` covers a separate publisher and private owner checks. Neither test sends source to a hosted model, pays a provider or writes to GitHub.
