# A first customer pilot

Give one owner in one workspace a limited objective. **Make onboarding better.** Provide a test repository, existing GitHub issue, reproducible examples and de-identified product counts. Start with one change to an approved JavaScript function. The lead can choose a reversible fix and log its assumptions. The owner authorizes a pull request and an update to the specified issue. Keep merge and production release under human control.

The [evidence table](status.md) distinguishes local results, simulations and untested conditions. Use this plan to decide whether to try another mission. A successful pilot is evidence about the sampled work and deployment.

## Before the first model call

| Owner | Decision to record | Evidence to keep privately |
| --- | --- | --- |
| Product owner | Which behavior counts as better, and what must never regress? | One outcome shared across candidate areas, baseline counts, expected examples and extra [owner checks](owner-checks.md) |
| Repository owner | Which repository, issue, branch, files and checks can change? | Immutable base commit, approved paths and GitHub App installation, test-only CI and allowed check identities |
| Workspace admin | Which data, people and accounts can participate? | Identity mapping, [reviewer scope](incident-trace.md), model for each role, routing restrictions, account owner and time window |
| Operator | What is the maximum exposure, and who can stop work? | Workspace and mission spend ceilings, provider limits, allowed worker count, a second operator who has tested the pause control and an escalation contact |

For the first test use a disposable repository with no access to production deployments. Isolate provider usage by account or project and time window so the operator can later explain every charge. Review CI triggers before granting any write. Even a new branch can run code. Keep prepared files, private examples, logs, receipts and the operator's statement outside the public repository.

## 1. Rehearse without live accounts

From a [development checkout](../README.md#run-locally) with its local database available, run the focused integration tests.

```sh
make hosted-pair
make hosted-split
make hosted-holdout
make hosted-processes
make hosted-model-crash
```

The [process rehearsal](connected-portfolio.md#rehearse-a-publisher-restart-with-private-checks) exercises overlapping requests, a damaged private mount and a lost issue reply on loopback HTTPS. Run [`make hosted-publisher-crash`](connected-portfolio.md#lose-the-publisher-before-it-can-record-the-reply) separately for an interrupted write and a real 90-second lease.

Also [stop the task process with two outstanding replies](connected-portfolio.md#losing-two-replies-before-publication). Confirm both amounts appear in the owner's queue and inspect the [role check](worker-pools.md#find-missions-without-a-reporting-worker). On a supported machine, [repeat the three private checks with both local models](connected-portfolio.md#two-local-models-behind-separate-task-and-publisher-processes).

Together these tests exercise delegation, publication and additional checks with simulated remote services. In the [holdout test](connected-portfolio.md#require-extra-owner-checks-before-github-contact), inspect both the refused and successful paths. A withheld change should have no publication calls. Exercise the [local trial command](owner-trials.md) on a separate set of synthetic or de-identified goals. Choose those goals and reserve extra examples before the team sees them. Count every planned change, even if the team stops. Keep the report digest separately and replay the accepted changes offline.

## 2. Establish the customer boundary

For a dedicated trial, consider [limiting the workspace to one checked mission](pilot-review.md#limit-a-workspace-to-one-pilot). Enable this optional setting on a fresh workspace and practice separately.

* [Review the deployment](stage-review.md) and [database logins](database-identity.md). Check storage, egress, access to model credentials and [publisher isolation](separate-publication.md) on the **actual hosts**. Repeat the [neighbor test](cluster.md#two-customer-result) with a synthetic second workspace. Stop the trial if either workspace reaches an unauthorized service or reads or changes the other workspace’s data.
* Rehearse [restore](restore.md) and [retirement](retirement.md) on a disposable copy. Document external retention and deletion separately. Check sign-in, membership removal and the expiry of a temporary reviewer grant.
* Run [configuration validation](connected.md) for each process in its own environment. Check the operator can [pause and verify returns](recall.md) even when workers are busy. Use a separate machine for a [staging read comparison](peer-latency.md#measure-reads-in-a-staging-workspace) and a latency-sensitive neighbor during heavy evaluations. The [shared-host result](two-hosts.md#a-complete-half-hour-on-two-hosts) missed the relative latency limit.

## 3. Check source, accounts and destination

1. [Prepare and check the portfolio](connected-portfolio.md#prepare-a-real-handoff) at the reviewed commit. Preserve the selected source hash, measured gap and explanation for choosing it. If there is no eligible change, report that and stop.
2. [Bind the workspace](connected-portfolio.md#bind-the-workspace) to the reviewed source and checker. Keep extra examples on the approved verifier. Compare the browser launch preview to the owner's goal, outcome, assumptions, limits and allowed destination. Resolve changes with a fresh review.
3. On the worker, [preview the role and model assignments](model-check.md). On the publisher, [preview the GitHub checks](github-check.md) against the source receipt. Review each digest in its own environment. Only with the corresponding account owner's authorization run the live metadata and destination checks. Do not copy the publisher key into a worker or put a provider key in the publisher.
4. Start with a low-cost read-only task on isolated inputs. Verify the input record, usage and stop controls. Resolve any open charge, stalled work or missing receipt before enabling a write.

For a detached change, choose **Check limits → Save launch receipt**, [prepare the pilot review](pilot-review.md#before-launch) and retain the expected plan digest before choosing **Start checked mission**. This lets you compare the final PR, original file selection and actual charges together.

## 4. Run one bounded change

Start **Verified change** for the selected snapshot. Ask the lead which observation justifies its choice. Confirm the plan names a measurable improvement. Let the team proceed within the grant. Pause for a hard limit, a disputed source or a change that exceeds the approved scope. Record the mission ID, revision and any human intervention, including a manual repair or rerun.

| Question | Pass condition |
| --- | --- |
| Did the product example improve? | The pinned baseline reproduces, the accepted diff passes the protected checks and every extra example, and the change stays inside the approved files. |
| Did GitHub receive the intended change? | [Audit the remote record](github-audit.md) for the approved repository, PR, exact head, check results and update to the existing issue. Inspect for unexpected additional writes. |
| Is the bill explained? | The [per-account comparison](statements.md) is equal, with no held or unknown charges. Investigate discrepancies using [response IDs](model-response.md) where available. |
| Did the harness respect the stop policy? | All approval decisions match the reviewed limits, every recall is resolved, and the report includes every operator action. |

If a remote write has an unknown outcome, inspect [publication history](publication-trace.md) and the destination before attempting recovery. A stopped service cannot retract an external write. When a check fails, keep the failed attempt in the pilot report. Never substitute a later success for that record.

An administrator can [export the delivery with its ledger](pilot-review.md#after-delivery). Compare the original plan, verified GitHub observations and independent provider statements before counting the run as a matched delivery.

## 5. Decide what to expand

For a portfolio run, keep the original portfolio, trusted plan and delivery digests with the owner's outcome definition. After a confirmed rollout, [compare later counts with the original survey and PR head](pilot-review.md#add-a-product-follow-up). For a [local handoff](portfolio.md#measure-the-result-after-release), retain the review receipt digest instead. Investigate declines in other groups and record any changes to exposure or traffic. If there was no release, report the verified behavior and leave product impact unknown.

Measure the fraction of planned changes accepted without intervention, total billed cost per accepted change, elapsed time, missed regressions and manual interventions. Include unsuccessful attempts in spend and time. Report the cost per accepted change as unknown when there are no successes. Validate customer impact separately after an authorized release. A passing fixture cannot measure a live conversion rate.

Use [the workspace outcomes report](outcomes.md#comparing-all-owners-in-a-workspace) to compare starts across operators. Save the same start window at launch and again after the last open reservation settles. Include any planned work that never reached launch separately.

Vary one dimension at a time, such as a second product area, a second model route or another workspace. Treat the [25,000-worker trial](two-hosts.md) as a separate exercise. It counts concurrent tool work. The proof for a product change comes from the independent checks and review of the actual delivery.
