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

## Letting a builder report that a file looks correct

A builder who has inspected a file can send its parent a finding instead of changing that file. The parent may revisit the suggestion. No finding counts as an edit or a passing independent verdict. The experiment kept the same sources, two thread settings, task permissions, testing rules and spending limits. A different set of model decisions is possible whenever the team runs again.

The [exploratory run](results/community/review/report.json) retained every earlier success from both baselines. It solved `enroll_4_alone` and `orient_2_team` for the first time and recovered `orient_2_alone`, lost on the repeat. All nine deliveries touched exactly the faulty paths. Nine others stopped, eight after invalid edits and one for missing information. No changes were withheld. Both healthy controls remained untouched.

| Setting | One fault | Two faults | Four faults | Stopped | All turns | Invalidated | Turns per acceptance |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| No thread | 2/3 | 1/3 | 2/3 | 4 | 211 | 0 | 42.20 |
| Team thread | 2/3 | 1/3 | 1/3 | 5 | 221 | 1 | 55.25 |
| Combined | 4/6 | 2/6 | 3/6 | 9 | 432 | 1 | 48.00 |

The only disagreement between thread settings was the four-fault enrollment case. The [ledger](results/community/review/usage.json) shows 431 metered turns, 406,657 input and 28,546 output tokens. Team missions made 17 posts with 278 references. One invalidated call without a token count remains in the total. The archived replay verified 648 protected and 648 owner checks on the accepted deliveries.

The local traces recorded **one** accepted builder finding, for an unchanged `hasMatch.js` in `orient_2_alone`. Both new successes happened elsewhere. The result met the numerical rule against both earlier runs. It cannot establish how much the new choice helped.

## Confirmation on a media editor

The confirmation uses a separate [media editor](../scripts/media_journeys.py) with Import, Canvas and Export paths and different functions. Each of the nine pairs has one, three or four faulty files. The protected and owner suites have 72 disjoint inputs apiece. The selected path has 180 non-completions out of 600. A higher-rate path has 100 out of 160 and the healthy path has 480 out of 1,000. Run `make media-controls` and `make media-plan` before any dispatch. The first checks all nine reference repairs and 21 deliberate omissions on both suites. The second confirms the decisions on all 20 questions. Use `make pilot-media` for each frozen condition, with the same 96-turn and two-worker limits. Keep these missions out of candidate selection until a change clears the community threshold. Require the same gain and safeguards on the new product before changing a default.

### Decision on 1 January 2027

**Keep the current builder.** The [candidate](results/review-first.patch) cleared both learning community comparisons, then gained one repair on the separate product when the requirement was two. Three deliveries changed files outside the known fault set. All changes stayed within the approved paths. Both healthy controls remained untouched in each run.

| Run | Setting | One fault | Three faults | Four faults | Stopped | Withheld | All turns | Invalidated | Turns per acceptance |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| [Original](results/community/media/report.json) | No thread | 2/3 | 0/3 | 0/3 | 7 | 0 | 214 | 1 | 107.00 |
| Original | Team thread | 2/3 | 0/3 | 0/3 | 7 | 0 | 317 | 0 | 158.50 |
| [Candidate](results/community/media-review/report.json) | No thread | 2/3 | 1/3 | 0/3 | 6 | 0 | 216 | 0 | 72.00 |
| Candidate | Team thread | 2/3 | 0/3 | 0/3 | 7 | 0 | 285 | 2 | 142.50 |

The first run accepted **4/18** with 531 turns, or 132.75 per delivery. The second accepted **5/18** with 501 turns, or 100.20 per delivery. It retained all four earlier successes. Only two retained patches were identical. The original team stopped nine times on invalid edits, three times with a safety reason and twice after hitting its retry limit. The candidate had nine invalid edit stops, two safety stops and two retry limit stops. Neither completed an Export repair or a four-file repair.

The [original ledger](results/community/media/usage.json) records 595,867 input and 32,994 output tokens across 530 metered calls. The [candidate ledger](results/community/media-review/usage.json) records 523,111 input and 32,666 output tokens across 499 metered calls. The remaining turns were invalidated without token counts. The team threads produced 18 posts in each run, with 498 and 432 references respectively. All 36 mission ledgers matched the requests and no external effect was requested.

### What the passing checks missed

The additional success, `ingest_3_alone`, was the only disagreement between discussion settings. It improved from 32/72 to 72/72 on the owner's examples. The [patch](results/community/media-review/case-04.patch) corrected three files. It also clamped remaining slots to zero in `spaceLeft.js`. The caller already rejected every value below one. [Rechecking one file at a time](owner-trials.md#which-changed-files-mattered) confirmed that restoring that helper still passed both suites. The team made that edit even with the option to report a finding instead.

On Canvas, both the [team patch](results/community/media-review/case-07.patch) and [patch without a thread](results/community/media-review/case-08.patch) replaced the caller's use of `fits` with a direct width comparison. Both passed. The defect remained in the shared helper, and a different caller could still encounter it. Removing the only change would restore the failing version. The review therefore records the removed call separately. The output cannot certify which file a person would prefer to maintain.

In two other Canvas missions, a builder reported that `totalErrors.js` was correct when it ignored missing references. These immediate findings occurred on questions 9 and 12. Both missions stopped. The report could inform the parent but could never satisfy a required grade. Across both products we have too little evidence to attribute a gain to the new action. Repeat variability, the small set of business rules and a single local model limit the result.

Run `make community-audit` to recheck the archived evidence. It verifies every accepted delivery, including the 31 in these first five reports. The audit includes patch-to-tree comparisons and 72 protected plus 72 owner examples per acceptance. It also repeats the media file review and checks the failed admission criteria. The source change is preserved as an experiment against [f7a9fa7](https://github.com/eoisa/isa-harness/tree/f7a9fa7). It is outside the running builder.

## Recorded mission time

The [offline comparison](owner-trials.md#how-much-mission-time-went-into-each-acceptance) includes the time spent on unsuccessful missions. Each run has 18 mission durations and two controls. The 95th percentile is omitted for samples this small.

| Trial | Sum of mission times | Median | Sum for stopped work | Sum per acceptance |
| --- | ---: | ---: | ---: | ---: |
| Community first | 520.47 s | 28.97 s | 323.72 s | 74.35 s |
| Community repeat | 593.20 s | 33.47 s | 414.40 s | 98.87 s |
| Community with review | 682.55 s | 37.06 s | 394.14 s | 75.84 s |
| Media | 933.47 s | 42.66 s | 754.56 s | 233.37 s |
| Media with review | 705.97 s | 31.64 s | 572.48 s | 141.19 s |

The review candidate took more total time on Community than the repeat and completed more requests. On Media, the original team spent about 81% of its recorded time on stopped work. Machine load varied between runs. Keep time separate from the decision to adopt a candidate. The same report can establish local results and still tell us little about a future customer's wait.

## When an unfinished file stops the whole team

Across the four trials with complete accounting, **40 of 48 stopped missions** had at least one builder at the [three-failure limit](../internal/core/scheduler.go). In 25 of those missions a proposal had already improved the protected score. Two had a full protected pass. Neither had a delivery. A proposal can pass while a sibling is still working. Publication requires a final choice, the remaining checks and a completed mission.

| Run | Stopped | At limit | At limit with improvement | At limit with 72/72 | All turns in the at-limit missions |
| --- | ---: | ---: | ---: | ---: | ---: |
| [Community repeat](results/community-repeat-diagnostics.json) | 12 | 10 | 7 | 0 | 276 |
| [Community with review](results/community-review-diagnostics.json) | 9 | 8 | 6 | 0 | 223 |
| [Media](results/community-media-diagnostics.json) | 14 | 11 | 6 | 1 | 286 |
| [Media with review](results/community-media-review-diagnostics.json) | 13 | 11 | 6 | 1 | 292 |

The two full passes were the **same request** in the two media runs. The 1,077 turns include all roles on these missions. The sample cannot tell us how many calls a different policy would save or how many private checks would pass. The first community run lacks the complete capture and is excluded here.

The [collector](../scripts/journey_diagnostics.py) reads the matching mission status for each active test case. It retains the case index, the number of builders at each failure count from zero to three, and scored pairs of baseline and proposed results. It binds those observations to the report digest and omits messages, paths and source. Run `python3 -B scripts/journey_diagnostics.py RUN_DIR new.json` on a local study to regenerate a file. `make community-audit` verifies the pins, case order, counts, limits and scores. The public checks cannot recover unpublished status snapshots.

The next experiment asks a builder to report an unresolved file to the lead after two failed actions. The lead can review existing evidence and assign more work. This would give the lead a chance to finish without bypassing the independent checker or increasing the failure limit.

## Offering edits on the first review

We tried the [first development change](calendar.md#development-trials) on the same product. The [frozen patch](results/review-choices-frozen.patch) applies to [f7a9fa7](https://github.com/eoisa/isa-harness/tree/f7a9fa7). Workers could compare a small set of possible edits immediately or give a finding. The team kept every acceptance from both original runs, with four additional deliveries over the first run and five over the repeat. **One delivery included an unnecessary change.** The candidate misses the scope requirement and cannot advance to the calendar trial.

| Setting | One fault | Two faults | Four faults | Stopped | All turns | Invalidated | Turns per acceptance |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| No thread | 3/3 | 1/3 | 1/3 | 4 | 199 | 0 | 39.80 |
| Team thread | 3/3 | 2/3 | 1/3 | 3 | 216 | 1 | 36.00 |
| Combined | 6/6 | 3/6 | 2/6 | 7 | 415 | 1 | 37.73 |

The [report](results/community/choices/report.json) records 11 acceptances and both clean controls. All 11 Git trees matched the tested changes. The owner replay verified 792 protected and 792 private examples. Ten patches changed exactly the faulty files. In [one patch](results/community/choices/case-10.patch) the builder repaired a role condition and an hour boundary, then passed four unnecessary arguments to the role helper. Both suites still passed after removing just the edit to `src/showcase/showcase.js`. No delivery removed a detected direct helper call. The extra edit is visible only after checking the actual files.

The [usage ledger](results/community/choices/usage.json) records 379,207 input and 29,029 output tokens across 414 metered calls. The one invalidated turn is included in the turn totals. The seven stopped missions consumed 179 turns. The [six that reached the builder failure limit](results/community-choices-diagnostics.json) accounted for 159 of those turns. Each of the six included a proposal improving the protected score. None reached 72/72. Results are on the development product, where the design was informed by previous failures.

## Giving the lead a stalled file

The [handback experiment](results/handback.patch) gave a builder one way to explain a specific obstacle on its final chance after two failed actions. The supervisor could still assign that file again. This did not improve delivery on the community product. Keep this option out of the default team.

| Run | Accepted of 18 | All model turns | Turns per acceptance |
| --- | ---: | ---: | ---: |
| Original | 7 | 411 | 58.7 |
| Original repeat | 6 | 424 | 70.7 |
| Return stalled files | 7 | 681 | 97.3 |

The [report](results/community/handback/report.json) records both clean controls and seven exact file sets. One previously successful enrollment variant failed and the two-file orientation with a team thread passed. The independent replays matched all seven full Git trees. Every file omission broke at least one check. The checker identified no removed direct calls. The [ledger](results/community/handback/usage.json) records 801,186 input and 40,831 output tokens. We matched all 681 turns to the saved request and expense records to add the metered and invalidated counts to the original ledger. None was invalidated.

Eleven stopped missions used 515 turns. The [assignment history](results/community-handback-assignments.json) shows 139 individual assignments, including 60 accepted findings after two failures. Eight missions had at least one repeat. In total, **42 later assignments used 168 turns** and all 42 returned another such finding. In one mission the lead reassigned the same file eight times. The recorded repeat of the original team had 86 assignments, two such reports and no repeats. The oldest trial lacks the required ledger. The figures describe work observed in this run. They cannot establish that all 168 turns could have been saved or that different instructions would have helped.

### Recounting file assignments

Run `make community-audit`. The [counter](../scripts/journey_returns.py) groups tasks by the same parent and file within a mission revision. Each row gives the start order, anonymous group, builder turns, recorded failures and report order (zero when absent). Times are replaced with ranks and simultaneous events share a rank. A report has to come from the accepted attempt after at least two failures. Count each assignment once if its start strictly follows any such report for that group. The replay checks the report digest, complete set of 18 cases, failure histogram and turn bounds. It cannot authenticate the original private events from these reduced records. The [lead question](questions.md#are-builders-repeating-themselves) uses the same rule directly on a visible mission.

## Trying a smaller set of changes first

When a four-file mission has several tested edits, the [smaller-assembly candidate](results/smaller-assembly.patch) can test just the edits that improved the score on their own before it tries adding a neutral one. The full assembly is still available. Keep the current team. This candidate gained one acceptance over the first run, short of the required two.

The [trial](results/community/lean/report.json) delivered **8 of 18** using 414 model turns and left both controls alone. It retained every acceptance from both original runs and added the two-file orientation with a team thread. Against the repeat it also gained the two-file orientation without a thread. Independent review matched the eight Git trees. Every file omission broke a check and the checker reported no removed direct calls.

All eight accepted changes had the expected file set. The result averages 51.75 model turns per delivered change, including the ten stopped missions. A [partial export](calendar.md#exporting-incomplete-attempts) rules out a claim about total token usage, assignments or repeated work. We did not proceed to the media editor or calendar.

## Combining first-review choices with a smaller assembly

The [combined patch](results/narrow-choices.patch) joins the two earlier changes. A builder sees plausible edits at the first review and can still supply an alternative. The team can then test a smaller set of changes before combining everything. Neither decision can unlock delivery. The ordinary independent checker and the owner's private examples still have to pass.

| Community test | Delivered | Turns including stops | Turns per delivery |
| --- | ---: | ---: | ---: |
| Original | 7 of 18 | 411 | 58.7 |
| Original repeat | 6 of 18 | 424 | 70.7 |
| Combined | 11 of 18 | 403 | 36.6 |

The [combined report](results/community/narrow/report.json) retained every earlier acceptance from both original runs. It gained the two-file enrollment without a thread, both one-file showcase variants and the two-file showcase with a thread against the first run. Against the repeat it also gained the two-file orientation without a thread. Both clean controls stopped before model work.

All 11 accepted changes touched exactly the faulty files. The full Git trees matched the tested changes. Independent replay passed 792 protected and 792 private examples. Every omission of a changed file broke at least one check and the checker reported no removed direct calls. The [ledger](results/community/narrow/usage.json) matches all 403 attempted turns, including one invalidated turn. The other 402 recorded 367,303 input and 28,342 output tokens. Seven stops used 170 turns. Of 78 [file assignments](results/community-narrow-assignments.json), two returned findings after repeated failures and neither led to a repeat.

The combined change passed the first development gate. The equal headline result of 11 from the earlier edit menu hid a difference in scope. That version included a removable file. The two versions also succeeded on different tasks. Their results cannot be pooled. This product alone is insufficient to adopt the change.

### Applying the same change to the media editor

The [unchanged candidate](results/narrow-choices.patch) improved the [media baseline](results/community/media/report.json) by **one** accepted request. The [new report](results/community/media-narrow/report.json) retained all four previous successes and added the three-fault import without a thread. Both healthy products still stopped before any model calls.

| Team | Delivered | Turns on all missions | Turns per delivery |
| --- | ---: | ---: | ---: |
| Original | 4 of 18 | 531 | 132.75 |
| Combined | 5 of 18 | 473 | 94.60 |

One additional delivery falls short of the predeclared requirement of two. Keep the current default. Do not use the [calendar product](calendar.md) to tune this approach.

The [stopped cases](results/community-media-narrow-diagnostics.json) accounted for 359 turns. All 13 had a builder at the failure limit. Nine included an improved candidate. Questions 13 and 14 each had a candidate passing all 72 protected examples. A successful check alone cannot deliver a change while a required assignment is still open. Neither case has an accepted Git tree or owner result.

All five accepted Git trees matched the changes the owner tested. Replay matched 360 protected examples and 360 separate private examples. Every changed file was necessary on at least one of the two suites. No direct helper call was removed. The [ledger](results/community/media-narrow/usage.json) records 488,673 input and 33,645 output tokens, plus one invalidated turn included in the turn count. There were 99 individual builder assignments and nine reports after two failures. None of those reports led to another assignment of the same file.

## Letting a builder report an obstacle once

The [one-report change](results/one-report.patch) starts with the smaller assembly and the first-review edit menu. After two failed actions on a file it has read, a builder can use its last opportunity to report a concrete obstacle. The team still needs independent verification of the full change. We froze the approach and the [decision rule](calendar.md#one-report-after-two-failed-actions) before the run.

### A missing usage export

The [first attempt](results/community/once-partial/report.json) delivered **13 of 18** requests in 501 turns and left both healthy cases alone. Independent replay reproduced all 13 Git trees. Every file omission broke a check and the call review found no removed helper call. The trial retained all earlier deliveries from both community baselines.

The old usage collector rejected an argument from the newer exporter. The temporary service shut down before we could recover the missing token counts or a complete assignment history. Do not treat those counts as zero. We kept the results, checked both export signatures and committed to [one complete rerun](calendar.md#correcting-the-usage-export-for-the-one-report-run) for the decision. The trial runner now checks these call signatures before sending a task to a model.

### The complete rerun

The [complete report](results/community/once/report.json) records **12 of 18 deliveries** in 494 turns. All 12 changed only the intended files. Replay matched 864 protected examples and 864 private examples. Every accepted Git tree matched the tested patch. Removing any one changed file failed at least one check. No direct helper call was removed. Neither healthy control dispatched a model.

| Community run | Delivered | Turns on all requests | Turns per delivery |
| --- | ---: | ---: | ---: |
| Original | 7 of 18 | 411 | 58.7 |
| Original repeat | 6 of 18 | 424 | 70.7 |
| One report, incomplete export | 13 of 18 | 501 | 38.5 |
| One report, complete export | 12 of 18 | 494 | 41.2 |

The complete rerun retained all previously accepted baseline questions. It added five against the first run and six against the second. It passed both registered cost comparisons. Compared with [the earlier combination](#combining-first-review-choices-with-a-smaller-assembly) on the community, it accepted one additional request and used 91 more turns. Results varied across two attempts with identical agent code. These observations cannot isolate the effect of any one instruction.

The [usage report](results/community/once/usage.json) shows 523,153 input tokens and 33,404 output tokens. The [assignment history](results/community-once-assignments.json) records 97 builder assignments and 23 reports after two failures. No file was assigned again after that report. Twenty reports came from five of the six stopped requests. The [six stops](results/community-once-diagnostics.json) used 230 turns. Two reached 71 of 72 on the visible checks. None reached 72. The team still needed a better repair for the incomplete changes.

We kept the same code for [the next media trial](calendar.md#applying-one-report-to-the-media-editor).

### The unchanged team on a media editor

The [media result](results/community/media-once/report.json) retained all four earlier deliveries and added three. It repaired the three-file ingest without a discussion and both one-file rendering requests. All seven deliveries changed exactly the faulty files. Both healthy controls stopped before model dispatch.

| Media run | Delivered | Turns on all requests | Turns per delivery |
| --- | ---: | ---: | ---: |
| Original | 4 of 18 | 531 | 132.8 |
| One report | 7 of 18 | 629 | 89.9 |

The seven Git trees matched the tested changes. Independent replay checked 504 original examples and 504 private examples. Omitting any changed file broke at least one check. The call review found no removed direct helper calls.

The [usage report](results/community/media-once/usage.json) records 812,436 input tokens and 44,015 output tokens. The [assignment history](results/community-media-once-assignments.json) shows 132 builder assignments and 35 reports. No file was assigned again after such a report. [Eleven requests stopped](results/community-media-once-diagnostics.json) after 471 turns in total. The lower average cost per delivery still means 98 more model calls across the same questions. A report can stop repeated work. It does not show the team how to repair the remaining files.

The candidate passed all three development comparisons. In [confirmation on a separate calendar product](calendar.md#calendar-results-on-1-january-2027) the revision delivered 10 of 18, retaining all five earlier successes. We adopted the tested revision for local four-file repairs. The calendar run still left eight requests unfinished.
