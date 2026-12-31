# What did the team deliver?

This experiment begins with a product request. The lead plans work, builders submit changes, independent checkers grade them, and the lead either delivers or stops. A second run starts from the same material with the opposite discussion setting. Both teams still have a lead, specialists and shared artifacts. The only starting difference is the permission to use a mission discussion.

[24 synthetic requests](../scripts/mission_cases.py) · [First run](results/missions-first.ndjson) · [Replay code](../scripts/mission_bench.py) · [Earlier selection study](comparison.md)

## First comparison

The first run used the local Qwen3 4B adapter at `399fd8c`. The lead had two model slots and the ordinary ceiling of 96 model calls. All 44 model-backed attempts ran in a disposable local workspace on an Apple Silicon Mac. Each attempt had its own mission and, where enabled, its own thread. The two remaining jobs required no model.

| Result | Without discussion | With team discussion |
| --- | ---: | ---: |
| Single-statement changes | 5 / 6 | 3 / 6 |
| Two-defect changes | 4 / 6 | 4 / 6 |
| Research recommendations | 6 / 6 | 6 / 6 |
| Product selection through a local Git handoff | 3 / 4 | 2 / 4 |
| Total meeting the criterion | 18 / 22 | 15 / 22 |
| Blocked | 4 | 7 |
| Model calls, including failures | 262 | 325 |
| Input tokens | 154,229 | 233,728 |
| Output tokens | 16,841 | 23,515 |
| Total tokens per success, rounded | 9,504 | 17,150 |
| Agent posts | 0 | 41 |
| Post excerpts in approved model requests | 0 | 292 |

Only the teams without a discussion solved `trial`, `practice` and `tie`. The board added no unique successes on this run. Both groups stopped on `gallery`, `referrals`, `course` and `shift`. These are related synthetic exercises with one attempt per setting. They do not establish which setting will help a new customer. The trial alternates the order of the two settings. Background work on this host also varied. Elapsed times include local CLI observation and Git operations where applicable. Token counts exclude hardware, oversight and other service costs.

**Operating choice.** Start small. Leave a cross-mission feed off until there is a specific reason to follow a topic. For a useful comparison, score successful outcomes and total cost, including failed attempts. A larger number of posts or a successful handoff between workers cannot by itself establish an improvement.

## How a job earns credit

* For each ordinary edit, only a brief, source and protected suite enter the service. The model sees source and sample behavior through the normal adapter. The protected verifier must show an improvement to a perfect score. After delivery, export the patch and run it against the original inputs and a second set of disjoint tuples that never entered the service. Both results must pass.
* For work in one file with two defects, the same rules apply. When the lead combines patches, each component must already have an independent verdict and the combined result needs a fresh verdict. Replay checks that the exported file is exactly the union of the proposals. No test cases from one set appear in that job’s other set.
* For each research question the reference choice is fixed before launch. The report must choose it and cite the two complete records in the lead’s approved request. This evaluates the proposed **measurement**. It cannot establish that the experiment would succeed or that every sentence of an interpretation is accurate.
* Six jobs have the same goal, “Make onboarding better.” The local [portfolio survey](portfolio.md) must select the expected area. It checks observed non-completions, reproduces the defects and breaks ties by completion rate and then name. Only the chosen source can enter the mission. A successful handoff requires a verified local Git bundle. A second copy must reproduce the whole tree and parent from the exported patch, including an excluded file. No branch or issue is changed remotely.
* Two survey controls have no eligible work. In `complete` every measured person completed onboarding. In `passing` both areas already pass their example checks. Each control runs once and requires no approval key, upload file, mission, model call or bundle. Both passed. They stay outside the success rates.

Independent replay reproduced all 21 delivered changes across 956 protected cases and 960 reserve cases. Eight of these deliveries combined two earlier proposals. All 16 component grades reproduced individually. These totals count executions, including repeated examples in the two settings.

The [reference changes](../scripts/mission_witnesses.py) passed all 618 protected and 624 reserve examples across the 16 editable cases. The controls run offline. The model receives neither the reference implementation nor a failed reserve example. The reserve set is public and serves as a check for these trials. It cannot serve as a secret holdout for future development.

## Repeating the original work after development

The first run exposed repeated arithmetic mistakes and builders trying the same edit after another builder had already received a partial score. I added [bounded repair suggestions](function-checks.md#how-a-builder-retries-a-failed-statement) to the device adapter and recorded which suggestions reached each request. The checker, questions and grades stayed fixed. The same 46 jobs then ran again. This is a development result on familiar tasks.

| Result | Without discussion | With team discussion |
| --- | ---: | ---: |
| Single-statement changes | 6 / 6 | 6 / 6 |
| Two-defect changes | 6 / 6 | 6 / 6 |
| Research recommendations | 5 / 6 | 6 / 6 |
| Product selection through a local Git handoff | 4 / 4 | 4 / 4 |
| Total meeting the criterion | 21 / 22 | 22 / 22 |
| Model calls, including failures | 268 | 320 |
| Calls with repair suggestions | 14 | 16 |
| Input tokens | 165,343 | 235,071 |
| Output tokens | 17,472 | 22,850 |

The [second record](results/missions-retry.ndjson) retains the one wrong recommendation. Asked for the orientation completion rate across all periods, the team without a board chose the latest period. The lead received both tables. Improving builders did not directly address how a lead interprets the requested population. The two no-change controls ran once apiece without invoking a model. Neither produced a change.

Independent replay checked 32 deliveries against 1,236 original and 1,248 additional examples. It also checked the 24 component patches separately. All 30 calls with suggestions produced patch proposals. This count includes earlier rules that already handled some comparisons. A receipt establishes which options the adapter offered. It cannot say which option caused an improvement or whether a model could have solved the job unaided. Both team settings used the tools. The relative ranking of the two settings reversed across the runs, and the forum still used more tokens.

## A separate set after freezing both builds

I saved both executable files and the same WASI checker before preparing [12 further requests](../scripts/new_products.py). The generator fixes the questions, cases, extra examples, discussion setting and order. The original build went first for six requests, followed by the revised build on all twelve, then the original on the remaining six. Each group started with a fresh service. Each job had a separate mission and, if enabled, a separate thread. The tests cover eight single edits and four two-statement changes.

The same job used the same discussion setting on both builds. This comparison asks whether the revised adapter helps on fresh tasks. It does not estimate the effect of discussion. The examples share patterns with the development set, the developer knew the rules and there was one attempt per build. Treat the results as diagnostic. No offline check can prove why two model runs diverged.

[Original results](results/products-before.ndjson) · [Revised results](results/products-after.ndjson)

| Outcome on the same job | Number | Requests |
| --- | ---: | --- |
| Improved | 5 | averages, changes, banner, batch, credits |
| Regressed | 2 | themes, regionlabel |
| Passed both | 2 | tips, awards |
| Blocked on both | 3 | checkpoints, milestones, quota |

The original build passed **4 of 12** with 201 calls and 185,069 tokens. The revised build passed **7 of 12** with 186 calls and 141,699 tokens. For batch sizing, three duplicate proposals preceded the original stop at 39 calls. The revision finished in 19. For theme selection both runs advanced from 28/64 to 60/64. Only the original finished the second statement. The revised lead raised a consent concern absent from the task. On folder labeling, the revised team produced an unsuccessful proposal and tried a duplicate. Keeping both regressions matters when deciding whether to rely on the new rules.

The sample has 401 protected and 397 additional examples. Reference changes passed all 798 before the first run. Their code, along with the additional cases, stayed out of the service. In both sets a patch earns credit only after the extra checks pass. The original comparison driver did not export suggestion counts on the new sample.

The SHA-256 identity of the ordered input is `eca854ad83540761fb9db260e5fef8e86af289e4fec06cead9301fce0245bf37`. The original and revised macOS executables had digests `9e11e996ca7e745b33db5941cb02c70e8e544ed1973f235804ab5e95ddc33b82` and `312f2d9c64809ee510e148347b25e06fa139d00d4fc6841631fd287dee6edefd`. Both used the checker with digest `f63a2a13f41b2a4a4b25d0d8dcf3156c1c44cd4444676840e9433733e63e279d`. Executable digests identify the tested copies. They can differ after a rebuild.

## When to shorten a builder's context

After seeing both sets, we reused them to develop two retry policies. These are **development results**. A gain on these requests cannot establish that the policy will help on an unfamiliar product. There is one attempt per build and setting. Small model choices and the order in which teammates finish can change a result.

Both experimental builds remind a lead handling a failed two-statement change to use the brief and verified scores when evaluating a teammate's concern. A builder without a suggested repair can get a shorter request if it has already read the complete authorized file. The request keeps the goal, brief excerpt, numbered original, up to four recent patch or verdict entries, and a one-statement action. It omits the conversation. A required read or check still takes priority. The **early** variant can do this after the first rejection. The **late** variant waits until the final retry. The ordinary adapter uses the existing repair suggestions and standard builder context.

| Set | Policy | Passed | Model calls | Tokens | Tokens per success |
| --- | --- | ---: | ---: | ---: | ---: |
| 44 missions | [Ordinary](results/missions-retry.ndjson) | 43 | 588 | 440,736 | 10,250 |
| 44 missions | [Early](results/missions-early.ndjson) | 39 | 589 | 433,346 | 11,111 |
| 44 missions | [Late](results/missions-late.ndjson) | 43 | 591 | 452,370 | 10,520 |
| 12 products | [Ordinary](results/products-after.ndjson) | 7 | 186 | 141,699 | 20,243 |
| 12 products | [Early](results/products-early.ndjson) | 10 | 192 | 148,203 | 14,820 |
| 12 products | [Late](results/products-late.ndjson) | 9 | 194 | 149,196 | 16,577 |

The early policy recovered themes, region labels and milestones, then lost both reminders runs and the board runs for storage and referrals. Counting each setting once gives three gains and four losses. The late policy recovered themes and region labels. It preserved all 43 previous successes on the larger set. Its only miss there was the same pooled recommendation. Independent replay checked all 32 deliveries against 1,236 original and 1,248 additional examples and reran 24 partial changes. The late policy is a candidate for another test. Its extra calls and the small, familiar samples warrant a new comparison on unseen products before adopting it.

The [early](results/retry-early.patch) and [late](results/retry-late.patch) patches are separate alternatives for [the tested revision](https://github.com/eoisa/isa-harness/tree/3cd645b), before the [population rule](recommendations.md#specify-the-population-for-a-repeat-measurement). In a clean, disposable checkout of that revision, use `git apply --index --unidiff-zero /path/to/retry-late.patch` or its early counterpart. Each patch has zero lines of context and names the exact input blob. Both were applied independently and compared to the tested provider source. Run `go test -race ./internal/providers -run '^TestShortRepair'`. The tested macOS binary digests were `67e093942e01f8f2a53566d28b092a2bc3045153b8c42b272757fe1c74c2930e` for early and `d7e3a35502f03a3d22e039c9abe260d24183c0d55d9b4b9627885626d11ad42f` for late.

On the current revision, `make mission-report` verifies the data and source patch digests and compares the paired outcomes. Two no-change controls are checked separately in each 46-row run. `make retry-replay` repeats the independent protected and additional grades for the four experimental samples, including partial components. It never needs a provider account.

## Testing the frozen policies on 24 further requests

This comparison is specified before running either model build on this set. [The synthetic cases](../scripts/retry_cases.py) use 24 new product names and new function inputs. Twelve require one statement change and twelve require two. The problem types overlap with earlier work. Treat this as a test of transfer within a narrow family of functions.

The manifest hash covers the goals, source, original and reserve tests, board settings and order of both halves. Its SHA-256 is `59fd64dbd84637b72b2a1f929d21aba5136b51e1564969e384a7b503196c0391`. Each request gets the same board setting and the same inputs on both builds. Every combination of single or paired work, board on or off, and ordinary or late policy first gets three requests. Before inference, `make validation-controls` checks reference edits using the same evaluator. The reference edits and the 1,175 disjoint reserve examples stay outside the mission context.

Run the ordinary policy on the first half, the late policy on all 24 jobs in order, then the ordinary policy on the second half. Each stage uses a fresh database. Use the same frozen binaries, model and checker as the earlier comparison. On a prepared checkout with the corresponding **already built** binary, run `scripts/with-device scripts/pilot --validation first`, `scripts/with-device scripts/pilot --validation` or `scripts/with-device scripts/pilot --validation second`. Concatenate the two ordinary files in that order. `make pilot-validation` is a separate way to try all 24 jobs on the current implementation.

Each request earns one success only for a verified delivery that also passes every reserve example. The comparison includes every model input and output token on unsuccessful requests as well as successful ones. We prefer the late policy only if it delivers more successes overall, reduces total tokens per success, loses no ground in the single and paired totals separately, and introduces no new reserve failure on any request. Use `python3 -B scripts/retry_study.py --validation BASE.ndjson LATE.ndjson --replay` to compare and regrade the two files. Report the individual gains and losses even if their totals cancel. No time-based tie breaker or reruns to select a better sample. These paired results cannot isolate the effect of the board or estimate a live customer success rate.

### What happened on the 24 requests

The [ordinary policy](results/validation-base.ndjson) solved eight requests and the [late retry policy](results/validation-late.ndjson) solved nine. The late policy met the [predeclared rule](https://github.com/eoisa/isa-harness/blob/8509888/docs/mission-trials.md#testing-the-frozen-policies-on-24-further-requests). The only gain was `pictures` with the board on. There were no losses. Both policies blocked the other 15 requests. All delivered changes passed the separate reserve checks.

| Policy | Single | Paired | With board | Quiet | Calls | Total tokens | Tokens per success |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Ordinary | 5/12 | 3/12 | 5/12 | 3/12 | 411 | 344,502 | 43,063 |
| Late | 6/12 | 3/12 | 6/12 | 3/12 | 423 | 365,146 | 40,572 |

Each request belongs to both a change type and a discussion setting. The two policies used the same setting per request. These counts do not measure a causal effect of the board. Late retries used **6.0% more tokens overall** and **5.8% fewer per success**. One changed outcome in one run per setting is weak evidence of a benefit on other products.

Before inference, the controls ran 1,199 primary and 1,175 disjoint reserve examples. Replay after inference regraded all eight ordinary deliveries on 465 primary and 465 reserve cases. It regraded the nine late deliveries on 497 primary and 489 reserve cases. It checked the six incomplete component patches from each policy separately.

The default local builder now gets the shorter prompt on its final retry when the complete file was read and no higher priority action applies. The current build keeps the newer [removed helper](../internal/providers/coordination.go) safeguard and the measurement population rule. The figures above describe the frozen programs. They do not measure every change since those builds. `make mission-report` verifies both files and recomputes the decision. `make retry-replay` repeats the checks.

## Reproduce the results

```sh
make mission-report
make mission-replay
make mission-controls
```

`make mission-report` needs only Python 3.10 or later. It checks order, case identity, basic accounting, comparison controls and the scores. With the [local toolchain](../README.md#run-locally), `make mission-replay` repeats the original and additional checks on each delivered patch and grades the separately submitted components. It also reproduces the local surveys. `make mission-controls` verifies the reference changes. These commands do not call a model. Replaying a patch does not recreate the model calls or independently attest the reported timings and usage.

On a supported [on-device installation](on-device.md) run `make pilot-missions` for the first 46 jobs or `make pilot-new-products` for the new sample on your current build. Use `python3 -B scripts/mission_bench.py compare docs/results/products-before.ndjson PATH/TO/missions.ndjson` for a fresh comparison on the new sample. The driver prints the private output directory at startup. Inspect `missions.ndjson` there and keep the raw service and attempt files private. A fresh run can differ. The first instrumentation attempt stopped while reading an omitted token field on a verifier. That job made 11 model calls and delivered a patch. The comparison above restarted at the beginning after limiting token accounting to model attempts.

The ordered input set, including expected choices and reserve cases, has SHA-256 `d57628e37dc5072fee6bb4fc32e144530f505e00e2f329939a83a914526ab994`. The first public record has SHA-256 `00a8e5bebce95c44b04dc0cad69257e6927f7cdc84f40f1ea17375f10ca8f824`. It contains aggregate counts, selected keys and synthetic patches. The pilot makes no remote model or GitHub calls.

## Final retry options on 32 additional requests

This protocol was written after examining results on the 24 requests above. Those requests are now **development data**. The two macOS binaries were built before preparing this [new synthetic set](../scripts/alternative_cases.py). Both use the same local Qwen3 4B model, server, private checker and retry limit. No examples from the checker are exposed to the builders.

The comparison uses [65b9af5](https://github.com/eoisa/isa-harness/tree/65b9af5) and that revision with [one adapter patch](results/final-options.patch). Use `git apply --index --unidiff-zero docs/results/final-options.patch` with that patch copied into a disposable checkout of 65b9af5. The candidate proposes bounded, untried edits after two rejections when the builder has read the complete isolated function and no earlier repair tool has a suggestion. The model still selects an option and explains its choice. The service rederives that option, checks the file grant and sends the proposal to the usual independent checker. The experiment changes neither the task budget nor the conditions for reporting success.

| Frozen input | SHA-256 |
| --- | --- |
| Ordinary executable | `da828880430ec98cd7cb34c8259948d87fe31afcad7aa9e42b51856a1e29a801` |
| Options executable | `96c54691ae672c42fde47538478b676931c9ee9afb89c04f72ffe27c422a9abc` |
| Adapter patch | `16ad6247f03885997bb29a3e7b054551832f8acf6abfa8a06c25b3fee135c9c5` |
| WASI checker | `f63a2a13f41b2a4a4b25d0d8dcf3156c1c44cd4444676840e9433733e63e279d` |
| Questions, splits and order | `170ec81cfdb5b0049e424cf76535c128db5215c64c0d5ddc9b5aaf7eb5f8962d` |

Each build gets one attempt per request. Use the same board setting for both. Run the ordinary policy on the first half, the candidate on the whole set and the ordinary policy on the second half. Each half includes four tasks in every combination of discussion setting and one or two required statements. Keep each run's database separate. Count a product only if a verified delivery passes all independent reserve examples as well. A prematurely blocked mission and a failed reserve check both earn zero. Count every token, even on failures. Total tokens per accepted delivery are a local cost proxy. Also report total calls and tokens.

**Decision before running either arm** — adopt the patch only with at least three net additional verified deliveries, at most two losses on previously solved jobs, fewer total tokens per accepted delivery, no new reserve failures, and no decline in either the single- or two-statement group. The [comparison script](../scripts/retry_study.py) implements this rule. This is a small, deliberately mixed engineering test. Repeated patterns, common authorship of the tasks and tools, and variation between model calls limit generalization to customer work. It cannot establish the effect of using a forum.

Use `make alternatives-controls` to check the reference changes and `make pilot-alternatives` for one complete pass on prepared on-device hardware. For the split run, use `scripts/with-device scripts/pilot --alternatives first` or `second` with the respective frozen binary on PATH. Join the two ordinary files in that order. Run `python3 -B scripts/retry_study.py --alternatives BASE.ndjson OPTIONS.ndjson --replay` with the checker prepared. The reference changes passed 1,628 primary and 1,580 disjoint reserve examples before model inference.

### Decision on 31 December 2026

**Adopted for the local builder’s last retry.** The [frozen protocol](https://github.com/eoisa/isa-harness/commit/23fdd65) was applied to the [ordinary run](results/alternatives-base.ndjson) and [candidate run](results/alternatives-options.ndjson). No second try replaced a blocked result. The ordinary executable solved four cases in the first half and six in the second. The candidate solved nine and thirteen respectively.

| Same 32 goals | Ordinary | With options |
| --- | ---: | ---: |
| Accepted after both checks | 10 | 22 |
| One statement, out of 16 | 8 | 12 |
| Two statements, out of 16 | 2 | 10 |
| Forum, out of 16 | 5 | 10 |
| Team only, out of 16 | 5 | 12 |
| Blocked | 22 | 10 |
| Failed reserve examples after delivery | 0 | 0 |
| Calls | 513 | 656 |
| Input + output tokens | 400,918 | 723,024 |
| Tokens per acceptance, including failed attempts | 40,092 | 32,865 |

The candidate gained 13 requests and lost one, `translations`. The other nine misses were `install`, `materials`, `loaners`, `rides`, `welcomeweek`, `arrival`, `summary`, `pacing` and `oncall`. The win comes with **80.3% higher total token consumption** for this batch, alongside 18.0% lower tokens per delivery. These are local token counts. A customer’s charges depend on the input, output and price of each route.

The proposal menu was used 50 times with the new policy and 14 times with the original. Some wins involved a different plan or more attempts. Each policy ran once per goal, so the comparison cannot attribute every flip to the menu. The board and team-only groups used different products and do not estimate the effect of turning on discussion. The numbers describe these small synthetic functions, with no evidence of improved activation among real users.

Independent replay of all ordinary deliveries checked 505 protected and 489 reserve examples. Replay of candidate deliveries checked 1,143 protected and 1,095 reserve examples. Four and twenty component patches respectively were also reconstructed and tested in isolation. `make mission-report` verifies the inputs, result file hashes and decision. `make retry-replay` rechecks the successful changes with the local WASI module.

### Development comparison

The reused 24 goals informed this change. Their results are kept separate from the decision set. On the matched [ordinary build](results/alternatives-development-base.ndjson) and [options build](results/alternatives-development-options.ndjson), acceptance rose from 8 to 16. Nine goals improved and `incentive` regressed. Total tokens rose from 359,377 to 487,193. Tokens per success fell from 44,922 to 30,450. Both sets of deliveries passed replay, including 22 component patches. An earlier build gave 9 successes on these same goals. Treat small differences across runs cautiously.

## Follow-up with two proposals

Read the [frozen three-way comparison](repair-study.md) for the next trial. It separates extra suggestions from a second verified candidate.
