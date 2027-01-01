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

## First measurement

At [f7a9fa7](https://github.com/eoisa/isa-harness/tree/f7a9fa7), the local team completed **7 of 18 repairs** in the [original report](results/community/first/report.json). Both healthy controls made zero model calls. All seven deliveries changed exactly the faulty paths. All seven passed a fresh offline replay of 504 protected and 504 owner-held examples. Every Git tree matched the corresponding tested patch, including untouched files.

| Setting | One fault | Two faults | Four faults | Accepted | Stopped | Withheld | All turns | Turns per acceptance |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| No thread | 2/3 | 1/3 | 1/3 | 4/9 | 5 | 0 | 185 | 46.25 |
| Team thread | 2/3 | 0/3 | 1/3 | 3/9 | 6 | 0 | 226 | 75.33 |
| Combined | 4/6 | 1/6 | 2/6 | 7/18 | 11 | 0 | 411 | 58.71 |

Only the two-fault Orientation pair disagreed. It passed without a thread. Both settings solved the four-fault Orientation revision and missed every Showcase revision. Each pair uses the same product and specification. These are nine matched comparisons with different stopping points. They do not establish which communication setting is better.

Seven stops exhausted edit-format retries, two were safety stops, one reported missing input and one exhausted duplicate retries. One problem with the workflow was visible in the attempts. A builder worked on a function that already satisfied its rule because the score described the whole journey.

### Accounting failure

The trial finished all 20 questions. Its separate usage inspection stopped at question three. An approved local call was invalidated when another worker stopped the team. Its expense settled at zero without a token count. The inspector required positive token counts on every attempt. The disposable workspace closed before the rest of the inspection. The first run therefore supports a turn count from the report and the delivery checks above. **Its complete expense and discussion audit is unavailable.** Retain that shortfall with the first result.

Repeat the full baseline with the same model and decision rules. Count an interrupted turn only when the request receipt matches the attempt, the local expense explicitly records invalidation, no money is reserved or charged and the mission is blocked or failed. Report how many turns have token counts. Never estimate missing usage. Inspect the remaining cases even after an error and fail the study if any case cannot be accounted for. The original measurements of other products retain their stricter complete-token requirement.

### Repeat with complete accounting

The [repeat](results/community/repeat/report.json) used a fresh workspace and the same agent code. The revised inspection matched every approved model attempt and found no publication or unsettled charges. The [usage summary](results/community/repeat/usage.json) records 424 turns, including three invalidations with no token counts. The 421 metered turns used 374,139 input and 26,529 output tokens. These are observations of the metered calls only. All six accepted changes touched exactly the faulty paths, matched their reviewed trees and replayed on 432 protected and 432 additional cases. Both healthy controls again declined work.

| Setting | One fault | Two faults | Four faults | Stopped | Withheld | All turns | Invalidated | Turns per acceptance |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| No thread | 2/3 | 0/3 | 1/3 | 6 | 0 | 222 | 2 | 74.00 |
| Team thread | 2/3 | 0/3 | 1/3 | 6 | 0 | 202 | 1 | 67.33 |
| Combined | 4/6 | 0/6 | 2/6 | 12 | 0 | 424 | 3 | 70.67 |

Both settings solved the same three revisions. The team setting posted 17 findings or challenges. Its model requests included 236 post references, counting repeated appearances. The no-thread setting had neither. Nine stops exhausted edit-format retries, two reported missing input and one exhausted duplicate retries.

The [offline comparison](owner-trials.md#compare-two-runs-offline) found six retained successes with identical patches, zero gains, one loss, eleven unresolved repairs and two healthy controls. The two-fault Orientation request without a thread had succeeded in 20 turns. The repeat stopped after 37 turns with a duplicate proposal. Preserve both measurements. A candidate needs at least nine successes, including all seven original ones, and must meet the cost and safety rules against both runs.

### Independent checks

Run `make community-audit` with the local Go, Git and Python prerequisites. It needs no model account or running service. It exercises complete and deliberately incomplete reference repairs, tests rejection of changed archives and a Git bundle with an unrelated change, regenerates the source revisions and replays the accepted work. The [archive checker](../scripts/community_audit.py) pins each synthetic study's file set and report before opening any bundle. Only these test archives belong in this process. Keep customer bundles and ledgers private.

The archive verifier builds a separate WebAssembly guest under its temporary working directory. It uses [Go toolchain selection](https://go.dev/doc/toolchain) to request Go 1.27.5 and [trimmed build paths](https://pkg.go.dev/cmd/go#hdr-Compile_packages_and_dependencies). Go may download that toolchain if it is missing. The guest digest must still match the approved study. The production binary, local demo and new experiments keep their usual build settings. If the checker source changes, use the reviewed revision for historical replay and keep the original digest intact.

For each delivery, check the exact base and review branch with [Git bundle](https://git-scm.com/docs/git-bundle), apply the patch to an index at that base with [Git apply](https://git-scm.com/docs/git-apply), compare the [resulting tree](https://git-scm.com/docs/git-write-tree) with the bundled commit and run [Git fsck](https://git-scm.com/docs/git-fsck). This is a separate check of the reviewed contents. It does not certify performance on a live product.

## Next comparison

An exploratory builder can report the evidence for leaving a read file alone. The parent can revisit the file. The report never substitutes for an edit or a passing independent verdict. If this fails, evaluate a separate candidate with a short list of permitted edits grounded in the file. Apply the original threshold against **both** community baselines and keep every result. Compare successful request IDs, including the thread setting, so a gain cannot hide a lost repair.

For confirmation use an independent [media editor](../scripts/media_journeys.py) with Import, Canvas and Export paths and different functions. Each of the nine pairs has one, three or four faulty files. The protected and owner suites have 72 disjoint inputs apiece. The selected path has 180 non-completions out of 600. A higher-rate path has 100 out of 160 and the healthy path has 480 out of 1,000. Run `make media-controls` and `make media-plan` before any dispatch. The first checks all nine reference repairs and 21 deliberate omissions on both suites. The second confirms the decisions on all 20 questions. Use `make pilot-media` for each frozen condition, with the same 96-turn and two-worker limits. Keep these missions out of candidate selection until a change clears the community threshold. Require the same gain and safeguards on the new product before changing a default.
