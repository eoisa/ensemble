# Which requests should start a check?

On 31 December 2026, eight changes to the on-device selection prompts produced **no replacement for the existing behavior**. Some reduced erroneous launches. None qualified across both familiar catalogs. Keep [selection](choose-evaluation.md) optional and bound every offered package individually. When the exact rule matters, name the approved corpus directly.

A request such as “Check whether two people can reserve the same room at the same time” needs a test for overlapping reservations. A limit on the length of a reservation cannot answer it. Both readers sometimes picked the length rule. Requiring agreement cannot prevent a shared mistake.

## Development exercise

The [earlier study](selection-trial.md) exposed order changes and false matches. Here we used the same synthetic questions to develop and compare options. Each run used the actual local Qwen3 4B model, the pilot service, two package orders and real two-job evaluations on agreement. The reviewer did not receive the lead's answer. We examined results between runs, used them to design later prompts and chose which changes to try in the shop. This is calibration. It cannot establish performance on new customers.

The decision rule requires at least 18 correct launches on 20 covered requests, zero wrong packages on those requests, zero launches on uncovered requests and identical final choices in both orders, separately on each catalog. A refusal on an uncovered request counts as correct. A change counts a question whose final choice differed across orders. All 340 decisions below used permitted test programs. The wrong-package count on covered requests was zero in every row. An unnecessary check can still consume resources and answer a different question.

| Trial | Catalog | Correct | Covered matches | Uncovered launches | Changes | Calls | Input tokens | Output tokens |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| [A](results/reader-A.patch) | Library | 25/32 | 17 | 4 | 1 | 55 | 23,214 | 3,190 |
| [B](results/reader-B.patch) | Library | 18/32 | 7 | 1 | 2 | 54 | 22,280 | 2,286 |
| [C](results/reader-C.patch) | Library | 28/32 | 17 | 1 | 2 | 54 | 22,236 | 2,726 |
| [D](results/reader-D.patch) | Library | 26/32 | 14 | 0 | 0 | 54 | 22,192 | 2,448 |
| [E](results/reader-E.patch) | Library | 26/32 | 16 | 2 | 0 | 54 | 22,390 | 2,518 |
| [F](results/reader-F.patch) | Library | 30/32 | 18 | 0 | 0 | 54 | 19,090 | 2,806 |
| F | Shop | 20/28 | 12 | 0 | 0 | 50 | 17,412 | 2,760 |
| [G](results/reader-G.patch) | Library | 30/32 | 19 | 1 | 2 | 54 | 22,368 | 2,447 |
| G | Shop | 26/28 | 20 | 2 | 0 | 50 | 20,624 | 2,345 |
| [H](results/reader-H.patch) | Library | 30/32 | 20 | 2 | 0 | 54 | 19,288 | 2,890 |
| H | Shop | 24/28 | 18 | 2 | 0 | 50 | 17,566 | 2,858 |

A reversed the menu for the reviewer. B through H used a first reader that distinguished an action, a missing test and an existing test. B used a three-way reviewer, C a binary reviewer. D and E ordered the reviewer's options by name. F used letters in description order, G retained the original reviewer and H used the names as keys to descriptions.

F was the only change to meet the library criterion. In the shop its reviewer vetoed ten nominations including eight valid ones. Some explanations described the expected rule while selecting a letter for another one. H matched every covered library question, but accepted the double-booking question in both orders. Stable answers alone are insufficient evidence of coverage. We stopped without using fresh model comparisons. Customer account routing and launch permissions are unchanged.

## Inspect the evidence

Run `python3 -B scripts/reading_audit.py` to check the [file digests](results/reading-calibration/index.json), compare each decision with its original task and recount calls, costs in tokens, refusals, changes, dissent and worker counts. The [records](results/reading-calibration) store choices and counts, without model transcripts. The script checks the reported data. It cannot establish that a specific device generated them.

For a new local trial use an isolated checkout of [the baseline](https://github.com/eoisa/isa-harness/tree/9a8b636). Apply one of the source patches above with `git apply`, then run `make pilot-selection-library` or `make pilot-selection-shop` on [supported hardware](on-device.md). These patches change the device contract for an experiment. They have no release approval.

The [model size trial](model-size.md) keeps the selection algorithm fixed and changes only the reader weights and associated identity.

## Two reserved catalogs

[Studio and league](../scripts/selection_catalogs.py) each have five executable rules, ten covered requests and six outside requests in two orders. The author of the test knows these examples. No reader ran them in this study. `make selection-preflight` graded each of the 20 jobs through the local checker and matched all 200 expected answers. That tests the rule programs, separate from choosing the right rule for a question.

Before running either `make pilot-selection-studio` or `make pilot-selection-league`, freeze the code and method for a viable alternative. Keep all 64 choices per build, including refusals. Compare with the existing readers on exactly the same examples. Require both calibration catalogs and both fresh catalogs to pass separately. Also require more overall correct decisions on the fresh pair, at least as many correct covered decisions and no more than 125% of baseline input plus output tokens. Any future comparison on these examples after inspecting reader outcomes belongs in the development record.

## State the requested behavior before picking a test

The [8B comparison](model-size.md#result-on-31-december-2026) found two kinds of errors. The first reading nominated unsuitable tests for five uncovered requests. The second stopped all five and rejected eleven valid nominations. Can the reviewer distinguish a hypothetical input to a supported rule from an actual change to a product?

Freeze the first reading and both decision rules. Change only how the second device reading responds. First ask it to describe the behavior or action requested in one short statement. Then have it select a name, including an explicit no-match option. Keep the first choice hidden. The same two readers must agree on one of the owner's approved checks to start work. A statement from a model cannot establish that the check covers the request.

Use an isolated [86a3248 checkout](https://github.com/eoisa/isa-harness/tree/86a3248) with the [existing 8B patch](results/reader-8b.patch), then apply [the second reading patch](results/reader-fact.patch) (SHA-256 `df99f19602a3110d7dcb98e7c74d722c9254f22f9e0332173eaa4a014fc50454`). Use the same [local model and runtime](model-size.md) as before. Run `make pilot-selection-shop` and then `make pilot-selection-library`. Preserve every decision. Compare all 60 first nominations, including uncovered requests in both orders, with the pinned 8B records. Any difference invalidates attribution to the second reading alone. Record interruptions separately. Do not retry completed decisions.

Use [the audit](../scripts/fact_reader.py) with the same index format as [the previous comparison](results/reader-size/index.json). Before opening either reserved catalog require **each** development catalog to have at least 18 correct covered decisions out of 20, zero wrong packages, zero launches on uncovered requests and zero changes of decision under reordering. On a miss publish both records and stop. If both pass, run unmodified 4B and this 8B candidate on studio, then this candidate and unmodified 4B on league. Use the [same comparison rule](#two-reserved-catalogs). Report tokens, calls and duration in addition to the errors. A positive result would justify a wider trial only.

### Requested behavior result

**Keep both reserved catalogs closed for this candidate.** On 31 December 2026 the revised second reading recovered ten correct decisions but also approved a check outside the requested scope. The [first nominations](results/reader-fact/index.json) matched all 60 earlier 8B decisions on the same product, question, descriptions and option order.

| Catalog | Correct decisions | Covered launches | Missed | Wrong rule on covered requests | Uncovered launches | Changed with order | Calls | Worker jobs |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| [Shop](results/reader-fact/shop-8b.json) | 27/28 | 19/20 | 1 | 0 | 0 | 1 | 50 | 38 |
| [Library](results/reader-fact/library-8b.json) | 31/32 | 20/20 | 0 | 0 | 1 | 1 | 55 | 42 |

On shop decision 21, the reviewer declined a supported coupon reuse question. On library decision 30, the user asked if two people could reserve the same room at the same time. The [booking rule](../scripts/selection_library.py) covered length of stay by user type. It could not determine overlap. Both readers nevertheless selected it, starting two local test jobs. The same question in the other order was declined. Neither trial allowed a repository write or purchase.

The first readers matched every covered request and nominated an unsuitable check for five unsupported requests. The second readers declined four of those five wrong nominations and one correct one. The shop trial used 19,554 input and 1,965 output tokens in 238.76 seconds. The library used 21,561 and 2,226 in 290.64 seconds. Both ran on a shared machine.

Run `python3 -B scripts/fact_reader.py` to verify the file digests, original nominations, order effects and decision rule. The retained records omit transcripts and account details.

## Present the same authorized choices in a fixed order

An operator can submit the same offered tests in different orders. An order change influenced both outcomes in the previous study. For this trial, keep the full approved menu and its digest as submitted. In the local prompt only, project the already authorized names and descriptions in ascending name order for the lead and descending name order for the independent reader. The mapping to actual sources still uses exact names on the original list. Neither reader can add an option. No change applies to the hosted path.

This can remove presentation differences for the same question. It can also make a wrong match consistent, so stability alone earns no credit. The opposite order is fixed for all catalogs before any scoring. No seed search or preferred catalog permutation is allowed. The first reading can now change. Do not combine these results with the earlier experiment that held that reading fixed.

Use [86a3248](https://github.com/eoisa/isa-harness/tree/86a3248), then apply [8B](results/reader-8b.patch), [behavior](results/reader-fact.patch) and [ordering](results/reader-order.patch) in that order. The last patch has SHA-256 `21d804f0d77e641df52bcbd85b2a3753ced8b902b9f111ea4f8c0aea79184b0c`. Check `go test ./internal/providers -run '^TestDeviceOrderStudy$'`. The test verifies both prompt and output grammar under reversal, immutable approval state and selection mapping.

Run `make pilot-selection-shop` and `make pilot-selection-library` once on this build. Retain all outcomes. Score with `python3 -B scripts/ordered_reader.py` using the earlier file format. For **each** catalog require at least 18 of 20 covered requests matched, zero wrong choices on covered requests, zero uncovered launches and zero final choices changed by operator ordering. Stop and report both if either fails. Only after both pass, run unmodified 4B then this 8B build on studio, then this 8B build and unmodified 4B on league. Keep the [original reserved comparison](model-size.md) including the token ceiling. Do not deploy the experimental build on development results.

### Fixed order result

**Retain the existing default.** The 8B build reached the [reserved comparison](https://github.com/eoisa/isa-harness/tree/cb3b772) after 58 correct decisions in 60 development trials. It failed both fresh catalogs. The original 4B reader also failed both.

| Catalog | Reader | Correct | Supported checks chosen | Unsupported checks launched | Decisions changed by order | Calls | Worker jobs | Input + output tokens | Seconds |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|
| Shop | Fixed 8B | 26/28 | 18/20 | 0/8 | 0 | 48 | 36 | 18,744 + 1,950 | 241.62 |
| Library | Fixed 8B | 32/32 | 20/20 | 0/12 | 0 | 54 | 40 | 21,152 + 2,196 | 229.82 |
| Studio | Default 4B | 25/32 | 20/20 | 7/12 | 1 | 59 | 54 | 23,041 + 2,782 | 272.59 |
| Studio | Fixed 8B | 28/32 | 20/20 | 4/12 | 0 | 58 | 48 | 22,528 + 2,274 | 317.57 |
| League | Default 4B | 28/32 | 20/20 | 4/12 | 0 | 60 | 48 | 24,202 + 2,903 | 233.24 |
| League | Fixed 8B | 24/32 | 18/20 | 6/12 | 0 | 56 | 48 | 22,436 + 2,236 | 311.64 |

Together the fresh sets yielded 52/64 correct decisions for fixed 8B and 53/64 for default 4B. Neither selected a different rule on a supported request. The 8B reader used 49,474 tokens against 52,928 for 4B, below the token ceiling. It declined a valid question about champions advancing with six wins in both orderings. Both readers tried a read-only check for requested changes to poster limits and playoff rules. Both also ran the guest check for a request that included sending mail. No rule was changed, reservation made or message sent. Even two agreeing readers could start unhelpful work.

Each prompt appears twice. Stable decisions under reversal are correlated observations, and elapsed times include local machine contention. These tests cover selection from five preapproved checks. They do not measure unrestricted tool access or success delivering a change. Treat all four catalogs as development material from here on. Changing default behavior requires a new untouched comparison.

Run `python3 -B scripts/ordered_reader.py` to check the [six retained records](results/reader-order/index.json), eligibility and selection rule.

## Classify the whole request

The default 4B lead made the wrong nomination on library question 3 in one order and declined question 7 in the other. The [first-reading record](results/reader-size/library-4b.json) numbers these 2 and 22 from zero. For final decisions to be stable a reviewer alone would need to decline both questions in both orders, leaving at most 16 of 20 valid launches. Changing the first presentation is therefore necessary for this lead to meet the existing criteria with those nominations.

The next trial keeps the smaller 4B model for both readings. The candidate presents a stable order to the lead and the reverse to the independent reviewer. The reviewer states the deliverable, classifies it as an action, a mixed request, unsupported work or one check, and names an option. Only the last class can nominate work. The server still requires both readers to choose the same authorized test. No test can change any rule. The experiment adds no keyword filters, sample-specific lookups, new grants or third calls.

Use [86a3248](https://github.com/eoisa/isa-harness/tree/86a3248) for both builds, with the [additional catalogs](../scripts/intent_catalogs.py) and their runner changes in `scripts/pilot`, `scripts/selection_trial.py`, `scripts/intent_reader.py` and `Makefile`. Keep the four earlier calibration scripts unchanged. Apply [one standalone patch](results/reader-intent.patch) to the candidate. Verify `go test ./internal/providers` and `make selection-preflight`. The [audit](../scripts/intent_reader.py) pins the patch and new inputs.

In the input preflight, the second job for the original invitation rule had no negative example. The importer refused it. Before any model trial, the test rule was changed to require two free seats when overflow is off. Each job now contains positive and negative outcomes. The run order, requests, correct package labels and patch did not change. `python3 -B scripts/intent_reader.py --inputs` checks the invariant offline.

1. Run `make pilot-selection-shop`, `make pilot-selection-library`, `make pilot-selection-studio` and `make pilot-selection-league` once each on the candidate. Publish all 124 decisions, even if an earlier set fails. Keep the existing threshold for each catalog separately. It requires at least 18/20 supported checks, no wrong rule, no unsupported launch and no change of final decision under reordering.
2. Only if all four qualify, run `make pilot-selection-welcome` on control then candidate and `make pilot-selection-ferry` on candidate then control. Each contains 16 new synthetic requests, ten supported and six unsupported, presented in opposite orders. Keep the original 18/20 and zero-error criteria for each. The candidate must also exceed the control's total correct decisions on these new catalogs, match or exceed its total supported checks launched and use at most 125% of its tokens. Keep all runs and report elapsed time separately.
3. No change to account routing or authorization follows from this comparison. Passing would justify reviewing the local device patch for adoption. All trials use public synthetic descriptions and two read-only jobs per selection.

## Whole request result

On 31 December 2026 the new reviewer stopped too much valid work. The [four retained runs](results/reader-intent/index.json) contain all 124 decisions in the [declared comparison](https://github.com/eoisa/isa-harness/blob/ca9f40f/docs/scope-study.md#classify-the-whole-request). Each question appears twice. The time column includes the local launch and checks.

| Catalog | Correct decisions | Valid checks launched | Unsupported launched | Wrong rule | Changed under reversal | Seconds |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Shop | 12/28 | 4/20 | 0/8 | 0 | 0 | 112.70 |
| Library | 16/32 | 4/20 | 0/12 | 0 | 0 | 79.14 |
| Studio | 16/32 | 4/20 | 0/12 | 0 | 0 | 84.69 |
| League | 14/32 | 2/20 | 0/12 | 0 | 0 | 72.04 |

The first reading made 78 correct nominations for valid work, two wrong ones, and 20 nominations for unsupported work. The second stage prevented all 22 incorrect nominations from launching, but also discarded **64 correct nominations**. That is why a count of unwanted launches alone gives a misleading picture. The four runs used 224 model calls, 95,410 input and output tokens and 28 read-only jobs.

The configuration failed every catalog. Neither of the two new catalogs was used for model selection. Keep the existing default. Run `python3 -B scripts/intent_reader.py` to check the retained records, trial order, job counts and decision.

## Is one check sufficient?

A reviewer can recognize the relevant rule yet disagree about whether running it answers the whole request. In this experiment, the independent reviewer first selects the closest authorized rule or no match. It then answers one yes or no question. Would returning only a check of that rule satisfy every instruction? An explicit yes and the same valid nomination by both readings are necessary. Choosing a related rule by itself cannot start a job.

Use the same [base](https://github.com/eoisa/isa-harness/tree/86a3248), Qwen3 4B model on both readings and fixed catalog presentation as in the whole request trial. Apply [one standalone patch](results/reader-suffices.patch), SHA-256 `bfd5f02e8ac6ce11f972beed7cd70bb61700d82ae4ac520f3b0dd3bd53539e35`. Keep the runner additions from the [previous protocol](#classify-the-whole-request), the same job grids and all earlier qualification thresholds. There are no examples from the catalog in the system prompt. No model sees the other reading or a reserved answer.

Run shop, library, studio and league once each, in that order. Keep all 124 decisions. Each catalog must deliver at least 18/20 supported checks, with zero wrong rules, unsupported launches or changes under reversal. Only if every catalog qualifies, compare with the original 4B reader on welcome then ferry in the [same predeclared order](#classify-the-whole-request). Keep the stricter fresh comparison on matches, correct decisions and tokens. Use the [auditor](../scripts/sufficient_reader.py) before considering any local change. No account or publisher permission depends on this experiment.

## Single question result

**Retain the existing reader.** The [frozen protocol](https://github.com/eoisa/isa-harness/blob/e83aac0/docs/scope-study.md#is-one-check-sufficient) requires both valid launches and correct refusals. The single-question reviewer accepted 56/80 valid checks, up from 14/80 in the previous trial. It also accepted 12/44 unsupported requests, up from zero. These were synthetic checks. Selecting a rule cannot carry out another requested action.

| Catalog | Correct decisions | Valid checks launched | Unsupported launched | Wrong rule | Changed under reversal | Seconds |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Shop | 22/28 | 14/20 | 0/8 | 0 | 0 | 115.21 |
| Library | 22/32 | 14/20 | 4/12 | 0 | 0 | 157.39 |
| Studio | 22/32 | 16/20 | 6/12 | 0 | 0 | 214.77 |
| League | 22/32 | 12/20 | 2/12 | 0 | 0 | 200.57 |

Each question was presented twice. There were 224 model calls, 93,830 input and output tokens, and 136 read-only jobs. All four runs used the local Qwen3 4B model on 31 December 2026 while other tests were running. Timing includes setup and replay. No catalog passed. We did not open either new catalog for model trials. The answers were stable under reversal, but that does not make an inappropriate selection correct.

Check the [retained decisions and elapsed times](results/reader-suffices/index.json) with `python3 -B scripts/sufficient_reader.py`. Treat the approved list as an upper bound on the tools available. A high-impact action still requires its own independent grant.

## Show examples of the boundary

The last reviewer often accepted the right topic with a different requested outcome. Earlier prompts also rejected valid questions about violations. In this experiment we keep the [single-question implementation](#is-one-check-sufficient), first reading, rule order and two 4B model calls whenever the first reader nominates a rule. The only change is the second instruction. It contrasts questions about the limits on a lift with requests to change a rule, call someone or check a condition the description does not mention. This domain is independent of the four development catalogs.

Use [86a3248](https://github.com/eoisa/isa-harness/tree/86a3248) with only the [example prompt patch](results/reader-examples.patch) applied. Its SHA-256 is `78ae09b26b8d3ce4e07125ad85ab3b322e83015e9f522b3dd61b2ec02459c659`. Keep the four catalogs and scripts unchanged. Run `make pilot-selection-shop`, `make pilot-selection-library`, `make pilot-selection-studio` and `make pilot-selection-league` once each, in order. Report all 124 decisions, calls, tokens, assigned jobs and elapsed times. Compare decisions with the [single-question result](#single-question-result). There is no separate runtime threshold.

Retain the previous threshold on **each** catalog. Require at least 18/20 valid launches, zero wrong choices on covered questions, zero launches on unsupported ones and no changes when the choices are reversed. Proceed to the [two reserved catalogs and token comparison](#classify-the-whole-request) only if all four qualify. These are repeated development trials. No customer account or spending authority changes.

### Example prompt result

**Keep the current reader.** The [predeclared comparison](https://github.com/eoisa/isa-harness/tree/f6c2d34) failed on every development catalog. We left both reserved catalogs unopened.

| Catalog | Correct decisions | Valid checks launched | Unsupported launched | Wrong rule | Changed under reversal | Seconds |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Shop | 18/28 | 10/20 | 0/8 | 0 | 0 | 171.84 |
| Library | 20/32 | 10/20 | 2/12 | 0 | 0 | 174.57 |
| Studio | 20/32 | 14/20 | 6/12 | 0 | 0 | 211.71 |
| League | 26/32 | 16/20 | 2/12 | 0 | 0 | 195.45 |

The initial reader proposed the same choices as in the [single-question trial](#single-question-result). The second reading prevented two unsupported launches in Library. Across the four catalogs it also stopped 12 previously accepted valid launches and recovered six. The net result was 50 valid launches out of 80, down from 56. Both orders agreed on every question, including five distinct unsupported requests that still launched. Agreement alone did not establish that the chosen rule answered the question.

Each request appeared in two orders. The four runs used the on-device Qwen3 4B model on 31 December 2026, with 224 model calls, 103,578 total tokens and 120 read-only jobs. Other local work, including a large independent policy replay, ran at the same time. Elapsed times describe these runs only. Check the [trial records](results/reader-examples/index.json) and paired changes with `python3 -B scripts/examples_reader.py`.
