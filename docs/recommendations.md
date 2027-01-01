# How the lead recommends a measurement

Ask the on-device lead “Review the invitation policy. What goes wrong after a login and how could we measure a fix?” The example has two different kinds of evidence.

* Of 400 invited signups, 140 opened a project within 24 hours. Among 600 direct signups, 390 did. The two rates differ by 30 percentage points. Neither cohort was randomly assigned.
* In the protected example, six valid invitations went straight to their workspace. All six that went through sign-in missed it. All eight invalid invitations were denied. These are counts from a program test.

A useful next check would count **all valid invitation attempts completing sign-in**, including attempts that fail to reach the intended workspace. Count the correct immediate arrivals as successes. Compare arrivals per eligible attempt before and after the change, tracking direct arrivals separately. This proposal has no measured production effect.

## How to inspect a result

With [local inference](on-device.md) running, try the following commands.

```sh
ensemble run --device --report --team-only "Review the invitation policy. What goes wrong after a login and how could we measure a fix?"
ensemble watch MISSION_ID
ensemble open MISSION_ID
```

Choose **View 2 sources** under the result. The first is the observation supporting the suggested check. The second lets you distinguish the routing result from the activation rates. The result labels the proposal as unrun. A report cannot create a patch, run an experiment or publish anything.

The built-in product has [four authored definitions](../internal/core/proposal.go). The lead can choose an activation rate, a destination check, a negative access check or a controlled experiment. In the final step it receives the question and both measured observations in a fixed order. The service omits peer opinions from that one call. The lead can also stop. It cannot supply replacement counts or change eligibility.

For [imported workspace measurements](measurements.md), each available check comes from a distinct imported table. The definition retains the source columns and any filter. It proposes repeating the measurement. The lead can still supply an interpretation for a different request such as reviewing source code. Treat those interpretations as hypotheses. Check which period the lead has selected, even when both sets of counts are correct.

The server resolves the selected key again within the delivery transaction. A report can only cite observations in the final lead attempt's immutable input record, in the same mission revision. Later evidence cannot silently change its basis. The report artifact has a `proposedCheck` with the key, basis artifact ID, eligible population, success criterion, comparison and limitation. The result message stores ordered evidence IDs. For a verified edit the two links instead point to the candidate and independent verdict.

## Specify the population for a repeat measurement

When two or more tables measure the **same rate** over the same file, a precise instruction can restrict which one the on-device lead recommends. For the [sample](../examples/measurements.json), import the file and replace `SOURCE_ID` with its receipt’s ID.

```sh
ensemble import examples/measurements.json
ENSEMBLE_SNAPSHOT=SOURCE_ID ensemble run --device --report "Which rate should we track? Use all rows."
ENSEMBLE_SNAPSHOT=SOURCE_ID ensemble run --device --report "Which rate should we track? Use only rows where period = late."
```

Under **Eligible group**, a constrained report shows the requested population and how many supplied rows it covers. Both tables can still provide context. The first source must support the recommendation. In the API the report’s `proposedCheck.populationFixed` is true when the constraint applies.

* Use the instruction alone or after a short question. `Include all rows.` and `Include everyone in the sample.` also select all rows. For a subset, match the column and value exactly, including case. The short form accepts a single identifier and a single value without spaces.
* The [matcher](../internal/core/population.go) checks the current mission goal. It does not read a teammate’s wording, a table name or a prior draft for instructions. All offered tables must have the same CSV digest, row count, group, numerator and denominator. Exactly one must match. These checks do not prove that the records describe disjoint people.
* A vague question, a conflicting qualifier recognized by the matcher, an unsupported instruction or a missing match leaves the usual choices available. The wording rules cover a small English subset. Inspect the result before relying on its scope. The rule does not authorize an experiment or change who can see data.
* The adapter narrows the allowed action and the transaction checks it again. A different numbered measure, a free-text replacement or a selection missing its complete source from the final request cannot satisfy an active constraint.

In the [development retest](mission-trials.md#repeating-the-original-work-after-development), a team chose the latest period despite an instruction to include everyone. The follow-up repeated the broad question and an exact filter with discussion on and off, then reversed file order and lexical key order. Both the [original](results/population-before.ndjson) and [constrained](results/population-after.ndjson) runs chose the right population eight times in 72 calls. Only the second had an enforced rule for all eight. This measures enforcement. The original mistake did not recur in this comparison. Recheck the records with `make mission-report` or start eight new local missions with `make pilot-population`.

## What failed during development

These are synthetic development cases on one Apple Silicon machine with the pinned Qwen3 4B model. Many instructions and formats were tried on the same examples. The [62 end-to-end report records](results/reports.ndjson) cover 588 local model turns. The file preserves unsuccessful missions and earlier drafts, including flawed advice. Draft text is untrusted model output. Each row describes a mission. A turn is one model reservation, including delegation and reading.

| Variant | Missions | Turns | Blocked | Observation |
| --- | ---: | ---: | ---: | --- |
| `free` | 6 | 57 | 0 | A sign-in question got a suggestion to reread a cohort CSV with no routing events. |
| `fields` | 6 | 57 | 5 | Requesting four prose fields led the model to stop for data needed by a future test. |
| `instruction` | 6 | 60 | 6 | Extra guidance did not recover those reports. |
| `observations` | 6 | 57 | 0 | A shorter input restored completion. One proposed denominator excluded the failures it needed to count. |
| `menu` | 6 | 57 | 0 | Three authored choices improved routing recommendations. The free text was still unreliable. |
| `coverage` and `words` | 12 | 114 | 0 | Adding a controlled comparison and clarifying wording still left sign-in questions with activation checks. |
| `menu-only` | 6 | 57 | 0 | Removing draft prose alone produced six activation choices. |
| `selector` | 6 | 57 | 0 | The final selection step chose the destination on all three routing questions and a controlled experiment on the other three. |
| `rates-words` | 4 | 36 | 0 | Both recent-period questions selected the recent table. One draft called for timing data the example does not contain. |
| `rates-menu` | 4 | 36 | 0 | Both tables were cited. One recent-period question got a proposal for the pooled population. |

The first eight rows use the same six questions with the same board settings. The last two use a separate set of four questions and [the channel dataset](../examples/measurements.json). Earlier variants are outcome records. They are not switches for the current model.

## Choice order still matters

The [direct test](../internal/providers/selection_test.go) uses the six product questions and six additional questions. It reuses the service's final request builder, bypassing planning and research. Each question gets each of four cyclic orderings once. The stop option stays last. The [48 recorded calls](results/selection.ndjson) include the ordered options, expected and actual choices, request digest and total tokens. The preference is a human judgement encoded before scoring. Some questions reasonably invite several answers. For instance, the first requests both an activation gap and a way to investigate its cause.

| First option | Matched the reference | Calls |
| --- | ---: | ---: |
| Activation | 10 | 12 |
| Denials | 11 | 12 |
| Destination | 8 | 12 |
| Experiment | 8 | 12 |

The final version matched 37 of 48 preferences. Only five questions had the same selection in all positions. All five matched the preference. There were zero stops and 15,366 tokens. An earlier exploratory wording scored 38 of 48 with six stable questions. In that version the instruction used a different word for the stop option than the schema. The final test uses the same word in both places. The selection can vary even at a fixed seed. No part of this test measures external effectiveness, model safety or the value of adding more agents.

## Reproduce the checks

```sh
make comparison-report     # inspect historical records without running inference
make pilot-reports         # six full missions with the onboarding product
make pilot-rates           # four full missions on the channel data
make pilot-choices         # 48 final selections, separate from the full missions
```

The offline check rebuilds the final requests from the examples, checks their hashes and rotated order, recomputes agreement and verifies the historical schedules, turn totals and stops. It cannot independently establish what ran on the original machine. A live test writes new files under `.local` and leaves the published records alone. The local model and runner downloads are described in [the setup guide](on-device.md).
