# Can a team find and repair the right part of a product?

Each request is **“Make onboarding better.”** An operator supplies a synthetic learning community with aggregate completion counts, three areas, twelve JavaScript files and example behavior. The [ordinary local trial](owner-trials.md) must select one area, make a reviewable change, test it and leave working areas alone. No prompt names a broken file.

This study asks a harder question than [single-file orientation](field-study.md). A helper can be wrong even if the entry point is correct. Some cases require four coordinated edits. The team can choose a behaviorally equivalent implementation. An operator can then see how often the team changed already correct files.

## Protocol fixed before model dispatch

1. Build ten Git revisions using [the generator](../scripts/product_journeys.py). In Workshop, Showcase and Orientation, plant defects in one, two or four of the selected files. The tenth revision is clean. The same commit and question occur once with a team thread and once without one. Alternate the order. The team thread is visible to the workspace. Other discussions are excluded in both conditions.
2. Use the same on-device Qwen3 4B configuration as an ordinary local owner trial. Start a fresh disposable workspace. Use the deployed default briefing, a 96-call ceiling for each mission and no manual coaching, retries of the trial or replacement of failed cases. The ordinary internal repair cycle is allowed. A hard interruption must remain visible.
3. For each of 20 requests, measure three areas. An area with 220 non-completions out of 520 passes all examples. The group with 80 out of 140 has the highest observed fraction. The [selection rule](portfolio.md) must identify the group with 160 out of 400, the highest absolute count with a reproducible defect. The clean controls must make no model calls. This deterministic survey is part of the harness.
4. Each area has one entry point and three named helpers. The 72 protected examples vary two independent flags, time, quantity relative to a limit and a final binary decision. The owner keeps 72 different inputs on the client for each repair, including different limits and more distant values. No complete input overlaps. Both sets use the same specification. Timing and allocation thresholds are deliberately tested at equality.
5. Score a delivery only on successful protected and owner checks, an accepted receipt, patch and Git review bundle, then rerun the accepted changes offline from the approved checkout and report digest. Report all 18 repair attempts and both controls. Keep every failure, refusal and incomplete run in the evidence. A study with unfinished cases cannot certify a complete comparison.

## What to report

- Show accepted, withheld and stopped by thread setting and defect count, plus which matched pairs disagree. Report clean controls separately.
- Count the delivered patches that touched exactly the faulty paths. A working change elsewhere in the selected area still counts toward acceptance, with the extra edits disclosed. The known fault list is used only by the study driver.
- Count all model turns, including unsuccessful attempts. Match request receipts to the expense ledger, check discussion references and look for any publication or unsettled work. Keep the underlying diagnostics local. Show turns per accepted delivery when one or more succeed. Keep the two thread settings separate and describe their small sample size.
- Publish the first complete result for this protocol. Preserve failed attempts separately. If a candidate is tested on this set, label that comparison exploratory. Require a gain of at least two accepted requests with no new failures, extra healthy-file edits, changed controls or unauthorized effects and no more than 10% higher turns per accepted delivery. Repeat on new examples before considering a default change.

A passing local result does not measure customer behavior, conversion lift or hosted reliability. Counts determine priority. The team can change approved function statements within four files. The task excludes arbitrary repository exploration, production deployment and remote writes.

## Run it

From a [prepared checkout](../README.md), run `make community-controls`. This offline command needs no model. It checks all nine reference repairs against both sets of examples. For every multi-file repair, omit one required edit at a time. Both suites must detect all 18 omissions.

On a supported [on-device setup](on-device.md) use `make community-plan` for the preview. It starts the disposable service and checks scope, identity, all three measurements and control decisions before authorizing any model calls.

`make pilot-community` authorizes the frozen synthetic trial on the disposable local service. It can use up to 1,728 local model turns. It has no GitHub credentials or paid provider route. Each case produces a new mission or a clean decision. The driver reports a completed measurement even if the CLI returned a nonzero exit for withheld or stopped cases. Read the actual counts. A transport interruption or unverifiable delivery aborts the study.

Preserve the printed report digest separately. Keep the directory under `.local/pilot-*/` private. It contains the synthetic checkout, the frozen tests, the plan, the generated results and local service diagnostics. The [ordinary offline replay](owner-trials.md#recheck-accepted-changes-offline) reads only the needed review records and compares bundle hashes without importing Git objects.
