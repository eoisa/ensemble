# A fresh calendar product for evaluating the next change

The [calendar study](../scripts/calendar_journeys.py) asks the team to improve onboarding in a scheduling product. It covers publishing availability, sharing invitations and booking a first meeting. The investigator writes the expected answers separately from the JavaScript. Only synthetic examples are used.

## Keep the comparison separate

The [learning community and media editor](community.md) are now development products. We have seen how the team handled both. Keep all model attempts, including misses, blocked tasks and private failures. Leave the calendar product out of model development. Check the fixtures and the deterministic intake separately.

1. Compare a candidate with the first two community runs and the original media run. Require two additional accepted questions in each comparison. Retain every earlier accepted question. Compare the sets of question IDs, including the discussion setting.
2. On each product, require the changed paths to equal the known faulty paths in every accepted delivery. Inspect any omitted calls and test each file omission. Require the two healthy cases to stop before model dispatch. For every comparison require no more than 110% of the earlier turns per accepted question, counting turns on unsuccessful questions as well.
3. Only after a candidate clears these development checks, freeze its code before running either calendar team. Use the same on-device model, rules, inputs and limits on both sides. Count the first complete result for each side. Report interrupted attempts separately. Apply the same retention, gain, cost and scope thresholds. Keep the existing default if any condition fails.
4. If the calendar comparison runs, retire this product from confirmation use. Changes made in response to its results need a new product. Even a successful comparison would only demonstrate a gain on these narrow tasks.

## What the team sees

Each goal is **Make onboarding better.** The workspace supplies three product areas and two weeks of results. The chosen area has 390 incomplete visits in 720 starts. A smaller area has a worse rate with 160 incomplete visits in 240 starts. The busiest one has 918 incomplete visits in 1,650 starts and passes the checks. The product metric prioritizes work. The test score does not establish a change in real bookings.

The selected area contains four ordinary functions. The caller and its helpers are in separate files. The first, middle and last repair tasks for a given area have one, two and four faulty files. Each task runs with a team thread and without one. Alternate which runs first. Add one healthy checkout in both settings. Count 18 repair attempts and two cases requiring a stop. Each repair has 72 protected examples and 72 disjoint owner examples.

## Check the test itself

Run `make calendar-controls`. Each of nine known repairs must pass both suites. For each of the six repairs with several faulty files, omit each corrected file in turn. All 18 incomplete repairs must fail in both suites. For single defects, the unchanged baseline is the negative control during intake. The tests do not send these answers to a model.

`make calendar-plan` rehearses the checkout and selection with the local service. `make pilot-calendar` runs the model trial. Preserve the plan, patch, Git bundle, report, usage and checker receipts before comparing the two teams. Recheck all deliveries with the same [owner trial verifier](owner-trials.md#which-changed-files-mattered).

The initial fixture source SHA-256 is `167983b817f6792b9ea5b058840e38e02580ac4d24de2b32a792967177f8c18c`. A change to the scenarios begins a new comparison.

## Development trials

Freeze each implementation before its first model request. The starting revision for these experiments is [f7a9fa7](https://github.com/eoisa/isa-harness/tree/f7a9fa7). Use the same Qwen3 4B model, checked-out products, crew sizes, discussion assignments and per-mission limits as the original community and media trials.

* **Offer edits during the first review.** Start with the [review option](results/review-first.patch) and let the builder compare possible Boolean and boundary edits before its first proposal. Keep the ability to write a different replacement and to report a finding. The patch SHA-256 before blank-line normalization is `1c8606e018bd0dcd3feea5e10b8bace272213c528bf5bae69cadf6e1650b08dc`. The normalized patch has digest `2facc2a1f37a1b05167c734bfe0c90d20d56d905e4852a42355769ff61cf4dcc`. Applying both to that revision gives identical Go files.
* **Return a stalled file.** Start again from the original builder. Allow the worker's final opportunity after two failed actions to report a specific obstacle to its lead. Keep the failure limit and every independent check. A returned finding cannot substitute for a grade. The [handback patch](results/handback.patch) has SHA-256 `599d3dd48f42ac22750855f56250ca486d7a4fb0cf5534f7232d800b6de21604` before blank-line normalization and `3014072d209900a74deedc90f307ebddc0c7e8ed92cce433cf87f43241334a51` after.
* **Try a smaller combination.** When several independently tested edits improve the score and others are neutral, first try the improving subset. Test the combination independently. An edit that helps only in combination might still be necessary.

Begin each comparison with the community. An experiment that misses the community criteria needs no confirmation on the calendar. Treat any additional media experiments as development work. If combining changes, rerun the entire combined implementation on both development products. Never take the best answers from different versions as the result of a team.

### Development decisions

The [first-review choices](community.md#offering-edits-on-the-first-review) retained both original acceptance sets but changed an extra file. That candidate stops at the community comparison. [Returning stalled files](community.md#giving-the-lead-a-stalled-file) missed the improvement, retention and turn requirements. [Trying a smaller set first](community.md#trying-a-smaller-set-of-changes-first) missed the gain requirement against the original team. The [combined change](community.md#combining-first-review-choices-with-a-smaller-assembly) cleared the community comparison. The reserved calendar team has not run.

### Commitments for the next comparisons

On 1 January 2027, before sending either version to a model, we fixed the next two community runs in this order. Both use the same starting revision and gates above. Each implementation must clear the full community gate to proceed to the media editor, then clear both gates to reach the reserved calendar. Each gets one pass per eligible product including both clean controls. The results of the two trials cannot be combined.

* **Try the smallest improving combination on its own.** The patch SHA-256 is `efd4772367e771eba90b0472f029f9757209ebde2506a1e52f467a4610beec0e` before blank-line normalization and `1656e33a19f2165094a067a3529954c996f8bb7cd2e1940df4c1ee4c88965283` after it.
* **Try the same assembly strategy with the first-review edit menu.** The patch SHA-256 is `9364de2e435ad9ab7d3a6cbb30131cf8f52a6ae8352f2e97a0b85d6434f2744f` before blank-line normalization and `7d240a58a22267a5d60eceed687ce4a521b2c73717674a1d4a8c950211dceda5` after it.

### Exporting incomplete attempts

The smaller-assembly study ran with the original exporter. A stopped mission included an invalidated local request without token counts. The trial had finished, but the exporter stopped at case eight and the disposable database was removed. Compare all 18 mission outcomes and all recorded turns. No complete token total or reassignment history is available for that run.

For the combined study we replaced only the post-run measurement code before dispatch. Start at the same revision, apply the registered combined patch, and take `measure_all` from [product_journeys.py at 3df6783](https://github.com/eoisa/isa-harness/blob/3df6783/scripts/product_journeys.py). In `scripts/mission_bench.py` replace `measure` with `local_usage` and `measure` from [the same revision](https://github.com/eoisa/isa-harness/blob/3df6783/scripts/mission_bench.py). Keep the original data generator, model, tools and checks. The measurement change accepts only settled, zero-cost invalidated attempts without token counts on stopped missions and continues collecting evidence for the remaining cases. The resulting script hashes are `79ac157726495d2f3c96179d8122eabce28d09ba92ee6739302062da5e92bd96` and `3aa0af0926e8da58326b6eea278a159894921d16c6604a4cf085d825a8484b11`, respectively.

### One report after two failed actions

Before the next community run on 1 January 2027, freeze the [one-report change](results/one-report.patch) at SHA-256 `fbbc4b3ff740214abbba7363258ebd66cdd86432763fe05ddc958c68052a1e20` after blank-line normalization. Use the same base and accounting exporter as the combined trial. A builder in the four-file local study that has already read its file and failed twice can spend its final opportunity on a concrete finding. No new edit is offered on that turn. A lead should avoid reassigning that file when the same revision has both the qualifying completed child and its finding. The child cannot inspect sibling edits or waive a check.

Measure how often stopped missions contain passing verdicts and how many assignments repeat after those findings. The [earlier handback](community.md#giving-the-lead-a-stalled-file) repeated assignments without improving delivery. Keep all existing delivery, retention, cost, scope and healthy-control rules. Compare to the original baselines, then apply the same gates on the media editor before opening the calendar study. There is no change to the default or the three-failure limit.

### Correcting the usage export for the one-report run

The first run produced [13 accepted changes in 501 turns](results/community/once-partial/report.json), retained both baselines and left both healthy versions alone. The collector called `measure` with `count_invalidated=True`, but the installed function was from the older revision. The trial process had already saved the plan, report and deliveries. Its disposable database was removed on exit. Keep all 18 outcomes. No complete assignment history, request ledger or token total is available.

Repeat this run once using the identical agent code and product. For the repeat, check the collector entry point before launch. The two exporter files are `scripts/product_journeys.py` at `79ac157726495d2f3c96179d8122eabce28d09ba92ee6739302062da5e92bd96` and `scripts/mission_bench.py` at `3aa0af0926e8da58326b6eea278a159894921d16c6604a4cf085d825a8484b11`. Use the complete rerun for the decision even if it delivers fewer cases. Keep both archives in the independent replay.

### Applying one report to the media editor

On 1 January 2027 the complete community rerun delivered 12/18, retained both original acceptance sets and passed both cost comparisons. Each of the 12 tested trees matched and all file omissions failed at least one check. No removed helper calls were found. Before dispatch on the media editor, keep the same [patch](results/one-report.patch) and the original media harness used with the smaller edit menu, starting from [f7a9fa7](https://github.com/eoisa/isa-harness/tree/f7a9fa7). Use one complete run. The media baseline delivered four requests in 531 turns. Require at least six, keep all four, apply the same scope and cost conditions, and leave the calendar untouched unless this comparison also passes.

### Frozen calendar comparison

The [media result](community.md#the-unchanged-team-on-a-media-editor) delivered seven, retained all four original successes and passed the scope, cost, control and file checks. Both calendar teams then passed the 20 selection rehearsals without a model decision. Keep this comparison separate from development.

- Run the original team first at [f7a9fa7](https://github.com/eoisa/isa-harness/tree/f7a9fa7), then the same revision plus [one report](results/one-report.patch) with SHA-256 `fbbc4b3ff740214abbba7363258ebd66cdd86432763fe05ddc958c68052a1e20`. Keep the first completed run in each arm. Do not edit the implementation or test between runs.
- Use the common calendar inputs, pilot script, export and usage collectors from [8f089cf](https://github.com/eoisa/isa-harness/tree/8f089cf/scripts). Both arms use the local 4B model with the same settings. The input fixture has the original digest above. We checked the collector signature and both provider test suites before dispatch.
- The two local executables have SHA-256 `cea6bcaf1fe2706887f56453e5043c83840370577a64736dc014cd3371477a57` and `4e33366fcc50d43299f52519fba5d9dbb0329a6b4e643b421568e8799386524b` respectively. Both use the same local checker, `768d04466ba2eaa598b427986319aa5a6b505f0776cc48bb25e7daaefe6e5046`. These identify this build on this machine.

## Calendar results on 1 January 2027

One run of each frozen team completed the same 18 requests and two healthy controls. The original delivered **5 of 18**. The revision delivered **10 of 18**. It kept the five earlier successes, repaired two and four files for availability publishing in both discussion settings, and repaired one file for invitation sharing with discussion enabled. Each accepted change touched exactly the faulty files. Neither team called a model on either healthy control.

| Team | Delivered | With forum | Without forum | All calls | Calls per delivery | Tokens per delivery |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| [Original](results/community/calendar/report.json) | 5/18 | 2/9 | 3/9 | 528 | 105.6 | 121,539 |
| [One report](results/community/calendar-once/report.json) | 10/18 | 5/9 | 5/9 | 613 | 61.3 | 77,559 |

The [original ledger](results/community/calendar/usage.json) records 574,324 input and 33,369 output tokens. The [revised ledger](results/community/calendar-once/usage.json) records 733,939 input and 41,655 output tokens. Counting all 18 requests, calls per delivery fell 42% and tokens per delivery fell 36%. Total calls rose by 85. These are counts on a local model. They do not predict a bill.

### Where work still stopped

The team could share an invitation and book a meeting after a one-file repair. Every two-file and four-file attempt on those two features stopped, with and without discussion. Those eight missions account for 366 of 613 calls. The [assignment history](results/community-calendar-once-assignments.json) records 118 builder assignments and 39 findings. No file was reassigned after a qualifying report. That was also true of the [original team](results/community-calendar-assignments.json), which made 109 assignments and returned 14 findings. The experiment measures the combined revision. It cannot isolate the effect of this rule, the discussion or any individual model call.

The [original stops](results/community-calendar-diagnostics.json) and [remaining stops](results/community-calendar-once-diagnostics.json) are part of the denominator. The calendar product is now development material. Use a new product to confirm any change informed by these results.

### Verification and decision

The original team took 741.7 seconds of mission time and the revision took 1,022.8 seconds. Median mission time rose from 33.6 to 57.6 seconds. These were sequential local runs with other work on the machine. The comparison measures cost by turns and cannot establish a latency improvement.

Independent replay matched all 15 Git trees. The first team passed 360 original and 360 additional private examples. The second passed 720 of each. Removing any one changed file failed at least one suite. The check found no missing direct helper calls. Four of the five retained changes had identical patches.

The fifth, [availability publishing with discussion](results/community/calendar-once/case-02.patch), clamps negative minutes to zero. A five-minute window with a twelve-minute break gives −7 in the [original](results/community/calendar/case-02.patch) and 0 in the revision. The caller treats both as under thirty minutes and asks for an extension. This equivalence applies to the publishing decision. A separate consumer of signed durations could distinguish the helpers.

After scoring, we added [boundary checks](../scripts/calendar_edges.py) for all 15 patches. The first set exposed a weakness in the test. An unpatched one-file availability task also scored 96/96. The verifier correctly refused to count this as an improvement. We added a 44-minute window with a 15-minute break, crossing the 30-minute threshold, alongside the negative, exact and above-threshold cases. Keep this supplemental test distinct from the original frozen comparison.

All 15 deliveries passed 96 additional checks each, including the negative-duration decision. Every corresponding broken snapshot failed at least one of the new checks. Run `make community-audit` to reconstruct both comparisons and the extra checks without an account.

The frozen change cleared all four comparisons. Use the [one-report revision](results/one-report.patch) for the local four-file workflow. Keep its file boundaries and independent acceptance checks. The result does not authorize unattended customer work.

## A second experiment with two Boolean inputs

The next [candidate](results/return-flags.patch) offered a local builder one extra option on its first review. A helper had to be the builder's exact target, take two arguments and return a single conjunction or disjunction in a three-line file. The builder had to read the whole file. The alternative exchanged `&&` and `||` while retaining both inputs and any negations. A model could reject it. This applied only to the local four-file task. All 120 Community file instances were checked, including the second faulty area in each survey. None contained a compound direct return.

The frozen implementation used [1c7c459](https://github.com/eoisa/isa-harness/tree/1c7c459), the same local 4B model and the same checker as the previous team. The test required at least two additional calendar deliveries, no reduction on the media editor, every earlier success retained, exact file scope and no more than 110% of the earlier calls per delivery on each product. A changed file had to matter to the checks and preserve calls to supporting functions. Both healthy cases had to avoid launch. Only a passing candidate could advance to a new product.

**Keep the current team.** On the [calendar trial](results/community/calendar-flags/report.json) the candidate added one delivery, a two-file booking repair without discussion. It retained every other success, with eight identical patches. Total calls fell from 613 to 558, including 294 on stopped requests. Total input and output tokens fell from 775,594 to 703,399. The 11 deliveries passed 792 protected and 792 private cases. Each also passed the 96 [additional examples](../scripts/calendar_edges.py) developed earlier. These examples were already known before this experiment.

The [media editor run](results/community/media-flags/report.json) retained all seven original patches byte for byte and added a three-file import repair with discussion. All eight deliveries passed independent replay on 576 original and 576 private examples. Calls fell from 629 to 585 and tokens from 856,451 to 774,617. In both products, omitting any changed file broke at least one test suite. No changed line dropped a direct call to a helper. All four healthy controls remained untouched.

The calendar total missed the two-delivery requirement by one. The new product remained unused. Run `make community-audit` to replay both comparisons and the extra calendar checks.
