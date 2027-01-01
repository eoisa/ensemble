# Review a choice the lead made

On an ambiguous request, let the lead choose a reversible path and record why. Open **Working assumption** above the conversation. Read the tentative explanation, the alternative and the proposed check alongside the plan at that point. [Compare the patches](questions.md#compare-the-patches) to see how independent checks turned out. A proposal can be mistaken, change during the work or describe a test the team never ran.

## Compare the plan with the result

After a verified change, open **Plan and outcome** above the conversation. The lead's original statement stays visible under **What the lead assumed**. **What the team delivered** names the changed files, the tested function when the suite identifies one and the passing counts when the independent checker supplied them. Use **Review evidence** to inspect the patch. You can also ask the lead a question.

```sh
ensemble ask "$MISSION" "Did the delivery follow the plan?"
```

In a [second-team rehearsal](check-delivery.md), the lead said `setupStatus` already handled the requirement. The builder changed its boundary condition in `examples/intake/setup.js`. The checker ran `setupStatus` and the number of passing examples rose from 46 to 54 out of 54. The lead's guess was wrong. The answer records both the proposal and the result, with links to the selected patch and independent verdict. It leaves the interpretation to the reader. These examples cannot tell us whether more people finished onboarding.

![A working theory contradicted by the checked setup change](screenshots/plan-outcome.png)

[See the narrow layout](screenshots/plan-outcome-mobile.png). Run `make pilot-delivery-browser` with [local inference](on-device.md) to check both sizes against a fresh repair. The model's words can vary. The test compares them with the stored assumption.

The pairing uses `planOutcome` in the mission detail. The service rechecks the same selection as patch export in the current transaction, including the base snapshot and file edits. A partial page of evidence cannot change which patch it selects. The comparison disappears if identity, revision, source eligibility, incident status or verification prevents a fresh export. Older assumptions retain their own attribution and never inherit the current result. The counts come from the original checker. Subsequent [owner checks](check-delivery.md) have separate records under **Evidence**.

## Ask without changing direction

```sh
ensemble ask "$MISSION" "What assumption and alternative guided the plan?"
ensemble status "$MISSION" | jq '.workingAssumption | {revision, attempt, task, assumption, evidence, observationNote}'
```

The answer uses the current revision and adds a question and answer to the conversation. This takes no model turn. It does not restart a task, change the budget or grant permission. The latest structured entry stays available even if it is outside the visible page. Open **Review earlier assumption** in the conversation to inspect a previous choice. A changed direction starts a new revision without carrying the earlier proposal forward. Quarantining a shared source withdraws the affected current record along with the other affected work.

## Compare the observations

A pilot confused two outcomes. It treated zero correct returns after sign-in in six tests as evidence about activation. On this exercise, activation means opening a first project within 24 hours. The supplied records show 140 of 400 invited signups and 390 of 600 direct signups did so. The routing tests cover a different population and outcome. Even passing all six cannot establish an effect on activation.

Open **Working assumption** or **Plan and outcome** and select **Compare 2 observations** when the lead has both records. The service supplies the links and the explanation under **What the records show**. The assumption, alternative and proposed check come from the lead. A link means the lead’s approved request included the complete record. It says nothing about whether the lead interpreted that record correctly.

The system checks the exact request for the planning turn. A later report has to [establish its own sources](measurements.md#sources-behind-a-local-report). A later read, a copied note and an earlier report cannot supply a missing link. Plans without complete observations remain visible without those links. A hold or change of revision can remove access.

## Follow it to the worker

An authorized reviewer can choose **Inspect inputs** or run `ensemble inputs ATTEMPT_ID`. Compare the returned task, revision and mission to the recorded plan. The attempt lists the material issued to the worker. A [model request receipt](incident-trace.md#model-requests) gives a digest, byte count and selected input ranges for a prepared request. The worker could receive more than the model saw. Neither record establishes what influenced the model.

For the supplied onboarding example, open **Complete local observations** in the request receipt. Compare the artifact IDs with the links and inspect the lengths and digests. The decision rehearsal verifies the two bodies against the underlying records and asks about the lead’s choice again after delivery. Two runs returned the same sources in opposite orders as the workers finished. The comparison uses IDs.

Only the root lead can attach this record to a plan (`fork`) or progress update (`note`). The server binds the message to the live task and attempt. It records `assumption.recorded` only after validating the action. A stale completion, an invalid team assignment and a subordinate cannot post or supersede the record. Each of `premise`, `alternative` and `check` must be a distinct single line of up to 320 characters. The controller does not judge the explanatory quality of a sentence or give it verification credit.

This feature is optional for connected leads. The on-device model uses it for general change assignments. A specialized handoff, report or older mission can still have only a text plan. In that case the lead can answer from the available plan.

## Trial with an ambiguous request

Run `make pilot-decisions` on a supported [on-device installation](on-device.md). It uses disposable local workspaces, synthetic data and a team-only discussion. It checks the launch twice with one request key, follows the original lead attempt, verifies protected results and asks about the revised assumption after delivery.

In one run of “Make onboarding better.” the lead began with a broad idea about retention. Once its team had inspected the product, the lead suspected that valid invitations lost the destination after sign-in. It selected a comparison with the product brief as its fallback and proposed reproducing the flow on another path. The verifier measured 78/84 before and 84/84 afterward, including 60/60 denials. That establishes the result on the supplied tests. Changes in customer activation remain unmeasured.

- The launch preview created no work. Repeating the start returned one mission. Its six accepted assignments used 14 local Qwen3 4B model calls. The four delivery receipts were local simulations.
- The second assignment plan had the first plan, completed children and measurements in its worker context. Its recorded attempt matched the settled ledger entry. Asking for the choice added no model turn or publication.
- In the standard six-mission pilot, all four code changes passed the same fixture in 12, 15, 16 and 17 model calls. The other two missions returned reports for review in 10 and 9 calls. The reports distinguished proposed checks from existing observations. These repeated examples cannot establish a general completion rate.

Earlier prompts sometimes produced an engagement experiment unrelated to a code failure, repeated the first guess as an alternative, or cut a sentence short. For a general repair assignment after research, the local adapter now offers four possible next steps if the diagnosis is wrong. The model can choose to compare a passing example, trace the input, check the brief or try another path. These choices do not trigger work. Descriptions can still be generic or wrong. Review the actual plan, tests and patch even when the form is complete.
