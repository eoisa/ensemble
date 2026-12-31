# A second set of 32 orientation tasks

## Purpose

This is a reserved comparison of two proposed changes to the local team. It tests transfer to different small programs. It does not measure work in a customer repository. Program shapes and failure types recur. We wrote these products after developing the proposals, without changing either proposal or asking a model to solve them. Do not tune a proposal after seeing these scores and then count these cases as fresh.

Use the same [base code](https://github.com/eoisa/isa-harness/tree/86a3248), Qwen3 4B model, budget, checker and goal “Make onboarding better.” in each run. Keep every observed mission, including those that stop. Use the same assignment of the forum flag in each run. Run a candidate only if it meets its own development criteria.

- **Control** uses the unmodified model code.
- **Forum** applies the [team discussion patch](results/forum-local.patch) alone. The goal is to share fewer repeated and truncated findings while preserving team delivery. Use the [same decision rule](forum-study.md#decision-rule) on new cases. Also require at least ten deliveries from the 16 teams with discussion.
- **Brief** applies the [edit proposal patch](results/brief-options.patch) alone. Use the [same repair criteria](brief-study.md#frozen-proposal-trial) against the fresh control. Require at least 20 passes out of 32 as well.

Consider a change for the local default only after it qualifies on development and passes this comparison, including the independent replay. Each result applies to that change alone. If both succeed, test their interaction separately before combining. A failed trial stays recorded.

## Inputs and order

[The question set](../scripts/field_cases.py) includes 16 single faults and 16 pairs. Within each group, eight use a team-only forum and eight do not. Half the examples exercise related concepts such as a recurring event, explicit limit or label separator. Some give a similar signal with different semantics. For example, an interval may include week zero. The other half include changes to eligibility, priorities, stock, rounding and quantities. A productive response can include a direct edit. There is no requirement to use a suggestion.

Each arm has 1,632 protected examples and reserves another 1,632 for offline evaluation of deliveries. The full schedule digest is `9f9c593356806623270a149ee0a619490d48690706b73537117fd7383b578623`. The [reference changes](../scripts/mission_witnesses.py) are positive controls. No model sees those changes or either set of expected results. Each model sees the relevant product file, goal, brief and available task evidence only.

Prepare a separate checkout per arm. Use the base above with the pilot driver, mission benchmark, field cases and reference controls from this protocol. Apply the specified patch in the candidate checkout only. Run `make db build device`, add `.local/bin` to `PATH` and verify the reference controls with `python3 -B scripts/mission_witnesses.py --fieldwork`. Run one inference server at a time for the test. The developer's local service can stay available.

1. Control runs `scripts/with-device scripts/pilot --fieldwork first`.
2. Forum runs the same command with `first`, then Brief with `first` if eligible.
3. Reverse the order of the qualifying candidates for `second`, followed by Control with `second`.
4. Concatenate each pair of `missions.ndjson` exports in first, second order. Report interruptions. Do not retry a completed decision or replace the control.

Using the scoring checkout with the same checker and CLI, capture one compact traffic file per arm. Keep full records local. Replace `forum` with `brief` and use the corresponding files if scoring the other change.

```sh
python3 -B scripts/field_study.py capture control.ndjson control-posts.ndjson "$control_first" "$control_second"
python3 -B scripts/field_study.py capture trial.ndjson trial-posts.ndjson "$trial_first" "$trial_second"
python3 -B scripts/field_study.py score forum control.ndjson control-posts.ndjson trial.ndjson trial-posts.ndjson --replay
```

Report all changed outcomes. A delivery requires all protected and reserve checks to pass. Each arm uses the original setting of one proposal per submission. Elapsed time is descriptive because machine load varies. Post selection counts measure exposure, and a model can still fail to use a post.

## Reserved results

On 31 December 2026 both individual changes passed the [original protocol](https://github.com/eoisa/isa-harness/blob/813d742/docs/field-study.md). The trial ran in the declared order without a restart or replacement. The 96 missions used synthetic inputs and the same 4B model. All 68 deliveries passed a separate replay on 3,642 protected and 3,642 reserve inputs. Each of 60 component patches from two-part solutions was also replayed on its own and fell short.

| Setting | Control | Forum | Brief |
| --- | ---: | ---: | ---: |
| Delivered | 19/32 | 20/32 | **29/32** |
| Team thread | 9/16 | 10/16 | 14/16 |
| No forum | 10/16 | 10/16 | 15/16 |
| Single fault | 11/16 | 12/16 | 15/16 |
| Two faults | 8/16 | 8/16 | 14/16 |
| Model calls | 628 | 635 | 610 |
| Assignments | 299 | 302 | 295 |
| Input and output tokens including failures | 629,071 | 606,014 | 621,340 |
| Tokens per delivery | 33,109 | 30,301 | 21,426 |
| Summed mission seconds | 827.183 | 930.176 | 862.130 |

**Brief** added ten deliveries and lost none. Five had no forum (`staffpass`, `reset`, `ledgerroom`, `petitions`, `weekpins`) and five used a team thread (`streak`, `staffing`, `minibus`, `stamping`, `tagprint`). Total tokens per delivery fell by 35.3%. Three missions stopped in all three runs (`prioritydesk`, `rescue`, `frame`).

**Forum** added only `streak`. The stronger result concerned the messages reaching the model. The entries below cover the 16 missions with a team thread per build. The term `--team-only` restricts which discussions an agent can retrieve. These threads are visible to people in the workspace. Agents cannot read restricted human threads.

| Exposure to team posts | Control | Forum | Brief |
| --- | ---: | ---: | ---: |
| Bytes in model requests | 84,860 | 29,283 | 79,328 |
| Selected excerpts | 373 | 101 | 341 |
| Previously supplied to that task | 222 | 18 | 202 |
| Clipped excerpts | 250 | 5 | 278 |
| Recipient’s own posts | 29 | 0 | 29 |

The forum change reduced bytes by 65.5%. The requests with and without discussion are different products. These comparisons cannot estimate the benefit of enabling a forum. The same programs recur across builds. Count each group as one paired comparison on 32 tasks.

Run `make mission-report` to check the [eight pinned exports](../scripts/field_archive.py) against all three decisions. Run `make field-replay` to recheck the deliveries without inference. The new proposals apply only to the bounded local change workflow. A result here cannot predict performance on a customer's backlog.

## Combining the proposals

Run a fourth arm on the same base with both frozen patches and all other settings unchanged. The set is now familiar. Run first then second once each. Keep all stops and repeat the independent replay. Use the same assignment of the discussion flag.

1. Require the [Brief criteria](#purpose) against Control, including the minimum number of deliveries.
2. Require the [Forum criteria](#purpose) against Brief. The incremental question is whether changing discussion preserves the delivery gains.
3. Require at least as many deliveries overall as Brief, no additional reserve failures and no more than 105% of Brief’s tokens per delivery across all requests.

Run `python3 -B scripts/field_archive.py --joint JOINT.ndjson JOINT-posts.ndjson --replay` on those two new exports to test the joint decision. If all three conditions hold, use both patches in the local change workflow. Otherwise prefer Brief alone. Keep connected permissions, human review, budget limits and independent verification unchanged.

## Default after the combined trial

**Use the edit suggestions from Brief alone.** The [predeclared rule](https://github.com/eoisa/isa-harness/blob/1703dd5/docs/field-study.md#combining-the-proposals) required the combination to preserve the delivery count and stay within 5% of the tokens per delivery. It missed both conditions. This final comparison used the same products and one pass in order. The results are descriptive.

| Measurement | Brief | Both changes |
| --- | ---: | ---: |
| Accepted changes | 29/32 | 28/32 |
| With discussion | 14/16 | 14/16 |
| Without discussion | 15/16 | 14/16 |
| Passed original examples but failed reserve | 0 | 0 |
| Assignments | 295 | 314 |
| Model calls | 610 | 644 |
| Total tokens across all attempts | 621,340 | 669,504 |
| Tokens per delivery | 21,426 | 23,911 |
| Sum of mission times in seconds | 862.130 | 1,025.805 |
| Bytes of posts in model requests | 79,328 | 24,405 |
| Repeated selections | 202 | 12 |
| Clipped selections | 278 | 0 |

In the [combined results](results/field-joint.ndjson), `prioritydesk`, `rescue` and `frame` stopped again. The only additional loss, `reset`, had discussion turned **off**. It would be a mistake to attribute that loss to the [forum filter](results/field-joint-posts.ndjson). It remains a promising option for a repeat trial. The combination used 11.6% more tokens per delivery across the full set, including stops.

The [offline replay](../scripts/field_archive.py) checked all 96 deliveries across four settings, covering 5,118 protected and 5,118 reserve cases. It separately rechecked 88 component patches. These counts include repeated products and shared examples.

The [adopted suggestions](../internal/providers/brief_bounds.go) cover numeric bounds, periodic rules and several small expression repairs. A product description can supply a bounded number through this rule. It cannot supply an arbitrary line of code. The team still needs to choose a change and pass the independent tests. Neither the scope decision nor the connected publisher gains any authority from this result.
