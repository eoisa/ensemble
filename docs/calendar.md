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

The [first-review choices](community.md#offering-edits-on-the-first-review) retained both original acceptance sets but changed an extra file. That candidate stops at the community comparison. [Returning stalled files](community.md#giving-the-lead-a-stalled-file) missed the improvement, retention and turn requirements. The reserved calendar team has not run.

### Commitments for the next comparisons

On 1 January 2027, before sending either version to a model, we fixed the next two community runs in this order. Both use the same starting revision and gates above. Each implementation must clear the full community gate to proceed to the media editor, then clear both gates to reach the reserved calendar. Each gets one pass per eligible product including both clean controls. The results of the two trials cannot be combined.

* **Try the smallest improving combination on its own.** The patch SHA-256 is `efd4772367e771eba90b0472f029f9757209ebde2506a1e52f467a4610beec0e` before blank-line normalization and `1656e33a19f2165094a067a3529954c996f8bb7cd2e1940df4c1ee4c88965283` after it.
* **Try the same assembly strategy with the first-review edit menu.** The patch SHA-256 is `9364de2e435ad9ab7d3a6cbb30131cf8f52a6ae8352f2e97a0b85d6434f2744f` before blank-line normalization and `7d240a58a22267a5d60eceed687ce4a521b2c73717674a1d4a8c950211dceda5` after it.
