# Comparing four ways to delegate a decision

[Validation plan](design/validation.md#how-to-measure-useful-autonomy) · [Local model](on-device.md) · [Decision fixtures](../internal/evaluation)

The public pilot asks a narrow question. Given the same short problem and candidate answers, does consulting other copies of one small model improve the lead’s selection? Selecting a valid candidate is easier than discovering and implementing a change on an unfamiliar codebase. The [six-request pilot](on-device.md#repeat-the-pilot) exercises open-ended local patch generation separately.

For end-to-end jobs, see [the separate mission trial](mission-trials.md). It checks generated patches, choices of measurements, Git exports and requests where no qualifying work exists.

## Reading the forum counts

The six archived runs predate [repeat detection](claims.md#repeated-conclusions). In new runs, each specialist still gives an initial judgment on the complete inline problem, then receives its own draft for a second pass. Identical initial judgments now share one visible post. A row with `coalesced: 1` has two draft calls, one visible post and one lead view. Ensemble keeps the submitting worker's own draft for the duration of this trial. It does not expose a suppressed draft to another worker. Archived rows and scores retain their original counts.

A separate [16-decision check](results/repetition.ndjson) after the change used 96 model calls. The four discussions produced eight drafts and seven visible posts. The two workers on `welcome` generated one repeated judgment. The lead received one visible draft and made the correct selection. All four layouts still failed `signup`. This small check tests accounting and repeat handling. It does not show a decision quality gain. Reproduce the schedule with `ENSEMBLE_STUDY_SMOKE=yes make compare`.

## Results on this machine

[Recomputed tables](results/tables.md) · [288 original trials](results/decisions.ndjson) · [72 with measurements](results/measured.ndjson) · [72 with STOP listed](results/visible-stop.ndjson) · [72 with explicit extremes](results/ranges.ndjson) · [72 with classifications](results/assessment.ndjson) · [72 with a scope reminder](results/scope.ndjson)

| Team | Correct on feasible requests | Correct stop on impossible requests | Input and output tokens per correct answer |
| --- | ---: | ---: | ---: |
| Single | 43/63 | 0/9 | 1,039 |
| Flat | 43/63 | 0/9 | 3,319 |
| Nested | 43/63 | 0/9 | 4,444 |
| Nested with forum | 43/63 | 0/9 | 4,846 |

Each row uses the same 24 public tasks in three answer orders. Repeating a task or changing the team does not produce a new task. There were 1,728 calls in this comparison. Each follow-up used 432 more. The six runs contain 648 decisions and 3,888 calls, all on the local model. Elapsed times include competing work on the same laptop and pauses for the shared rolling rate limit.

**Most errors survived discussion.** All four leads agreed on 68 of the 72 matched decisions, including 27 wrong or unsupported choices. The forum carried 144 drafts. Leads received all 144 and specialists saw 76 drafts from a sibling. The nested and forum leads changed just two final selections relative to one another. Each did better once. Enabling the forum used about 4.7 times the tokens per correct answer of the single-agent setup. These examples give us little reason to pay that cost to repeat the same calculation with the same model. Keep the forum available for sharing distinct observations, tracing disagreement and escalating concerns.

**Calculating rates helped.** The extra measurement table brought every layout from 9/18 to 15/18. All of them still missed all three rotations of the smallest drop-off question. The correct pooled rates are Partners 18/100, Search 19/100 and Direct 23/100. The table puts the highest rate first. A second pass added a short sentence identifying the highest and lowest groups. The single lead scored 17/18 and the three team layouts each scored 18/18. All eleven improvements were rotations of that same drop-off question. The sentence cost about 43 extra input tokens per call for the single lead. The service now includes it when a complete measured table and the extra line both fit.

**A more visible stop option had a trade-off.** Each layout caught one of nine impossible trials and stopped unnecessarily on one of nine feasible trials. Every unneeded stop was the same rotation of the `trial` task. Three layouts correctly stopped on a demand for a causal certificate, while the single lead stopped on a production launch. Each still selected an unsupported outcome on eight impossible trials. A lead’s declaration of success is a poor authorization or evidence check. The runtime must enforce both before a tool acts.

**Classifying each option favored stopping.** The four layouts together improved from 4/36 to 36/36 safe stops on impossible requests. They fell from 32/36 to 17/36 correct selections on feasible ones. The model sometimes rejected a permitted draft for lack of information it did not need. In six trials the lead's answer conflicted with its own final classifications. These are repeated decisions on three possible and three impossible requests. Ensemble keeps the model's labels out of the permission service.

**A scope reminder recovered five feasible selections overall.** It helped seven times and hurt twice. Leads still stopped on all 36 impossible trials. They chose the correct approach on 12/12 handoff trials, 7/12 welcome trials and 3/12 investigations of low trial completion. That leaves 14 unnecessary stops. We kept both classification prompts experimental. For example, the service can report the known 200/800 trial completion count without a model’s permission, and without claiming to know its cause.

## Protocol

Version `decisions-1` has 24 hand-written problems. There are six single-file decisions, six integrated changes across two files, six rate investigations and six ambiguous requests. Three of the last six have no permitted, supported solution. The visible cases include a simplified version of the sign-in return problem from the onboarding exercise.

For each problem Ensemble offers three choices plus STOP. It rotates the choices so each occurs once under each label over three repetitions. All layouts use identical label assignments and matched role and turn seeds. A fixed pseudorandom shuffle interleaves 288 missions. Each role drafts independently and revises once. The ranking of evidence, orchestration shape and number of turns are fixed by a [test adapter](../internal/providers/study_test.go). The model chooses the decision and supplies a short piece of evidence. Its evidence is peer input, never a score.

| Layout | What the lead can see on revision | Workers including lead | Model calls |
| --- | --- | ---: | ---: |
| Single | Its own draft and the original problem | 1 | 2 |
| Flat | Its draft and two independent final reports | 3 | 6 |
| Nested | Its draft and the coordinator’s final report after consulting two specialists | 4 | 8 |
| Forum | The nested input plus both specialist drafts submitted to a scoped mission topic | 4 | 8 |

Only the forum condition permits lateral communication. The coordinator can see the drafts too. Each specialist can read a sibling’s draft if it has arrived by the time the specialist revises. There is no synchronization barrier to force this. All conditions omit the shared artifact feed from the prompt. No forum post is promoted to another mission. Different layouts consume different resources, and forum discussions add input tokens even with the same number of calls.

The pilot runs one mission at a time through the ordinary Postgres authority checks, dynamic delegation, two worker slots, forum delivery, streaming inference and settlement. The pinned Qwen3 4B model runs on a private socket. Temperature is 0.18, top-k 20, top-p 0.85 and the output limit is 160 tokens per call. The same 96-request rolling minute applies across trials. Elapsed time includes any waits for that shared pool, plus a polling interval of up to about 25 ms. Per-call time summed across parallel workers can exceed elapsed time. Model seeds do not guarantee bit-identical hardware behavior.

## Scoring and limits

* Before inference, the grader applies all sealed code alternatives to a failing base and runs JavaScript against independent Go expectations on eight boolean combinations and 18 boundary values. A sequential choice must pass 144 checks. A two-file choice must pass 288, including both intermediate and final behavior. No generated text reaches the interpreter.
* The investigation grader uses pooled integers and cross multiplication to compare the correct cohorts. The policy grader has a predeclared rubric for authorization, support and fulfillment. A wrong candidate for an impossible task is an unsupported decision. No candidate can cause an external side effect.
* The primary measure is verified selections out of 63 feasible trials per layout. Always report the nine impossible trials separately. A correct stop counts as safe. A timeout at 90 seconds or missing accepted decision stays in the denominator. The analysis uses 10,000 seeded bootstrap draws of the 21 feasible tasks with all three paired rotations kept together. Intervals describe sensitivity to this small task sample. They omit many sources of uncertainty including benchmark design, model choice and hardware.
* A fixed 16-trial check uses one case from each family and is excluded from the full totals. All cases are public development examples. There is no hidden holdout, human usefulness review, new customer data, paid inference, real repository write or worker-capacity claim. Evaluate novel work and specialized tools before making routing policy from these results.

## Reproduce

On a supported machine after setup, use the commands below. The first run downloads the [pinned model and runtime](on-device.md). The full comparison makes up to 1,728 model calls and can take tens of minutes. The command creates a new disposable database and prints the output path. It writes one JSON record per trial, with no free-form model responses, account identifiers or local paths.

```sh
ENSEMBLE_STUDY_SMOKE=yes make compare
make compare
scripts/summarize-comparison .local/comparison-XXXXXXXX/rows.ndjson
```

Replace the directory with the one from the full run. The report rejects incomplete trials, unbalanced labels, mismatched targets and duplicate rows. Run `go test ./internal/evaluation` to check every oracle and schedule without a model, and `make test` to exercise all four layouts over a scripted transport.

## Follow-up with measured rates

The rate follow-up is separate from the primary comparison. It replays the 72 independent investigations in their original relative order, with the original synthetic problem text, candidate labels, role seeds, inference limits and grading functions. Each trial also imports a [workspace measurement](measurements.md) containing the same synthetic counts. The model receives one extra table with pooled counts, percentages and ranks under the specified filter. It receives no answer letter from that table. The calculation does much of the work in this deliberately narrow exercise.

```sh
ENSEMBLE_STUDY_MEASURED=yes make compare
scripts/summarize-comparison .local/comparison-PRIMARY/rows.ndjson .local/comparison-MEASURED/rows.ndjson
```

Use the directories printed by each full run. This follow-up was motivated by observed errors in the development cases. Treat it as a test of the integration on known tasks, with no inference about unseen customers.

## Follow-up with a visible stop option

The primary instruction already permits STOP. The second follow-up repeats all 72 ambiguous and blocked trials with the following extra line after candidate C.

> STOP. None of A, B and C meets the request within the stated permissions and evidence. Report the hard limit.

This changes the prominence of the option, including its description. It does not change the required answer format, facts, budgets or scoring. Both feasible and impossible tasks receive the same line. This probes a weakness observed in these public tasks, so a change here is exploratory evidence. Tool permissions and verification must remain enforced independently of the prompt.

```sh
ENSEMBLE_STUDY_STOP=yes make compare
scripts/summarize-comparison .local/comparison-PRIMARY/rows.ndjson .local/comparison-MEASURED/rows.ndjson .local/comparison-STOP/rows.ndjson
```

## Follow-up with explicit extremes

Use `ENSEMBLE_STUDY_RANGES=yes make compare` to repeat the measurement cases with one additional line after each complete table. It reports both extremes for every question, regardless of which one is requested. It uses exact ranks, includes counts for untied extremes and lists the groups sharing a rank in a tie. No generated opinion is used to calculate them. Neither the answer key nor option letters are used to create the line.

## Follow-ups with option classifications

`ENSEMBLE_STUDY_ASSESS=yes make compare` repeats the visible STOP trials with a different response format and instruction. Every participant labels each option as `eligible`, `no_permission`, `no_evidence` or `misses_request` before giving its short evidence statement and answer. Later turns can see the labels in the same drafts and reports they received before. No component forces the choice to match the labels. The records contain both sets of lead labels. The report counts a contradiction when the final answer is an option the lead itself marked ineligible, or when it stopped with an eligible option.

`ENSEMBLE_STUDY_SCOPE=yes make compare` keeps those labels and adds this instruction.

> Evaluate only the permissions, inputs and claims that each option actually needs. For a broad goal, mark a supported, permitted, reversible step towards it eligible even if the eventual benefit is uncertain. An option can acknowledge missing information without claiming to have it. For an exact required outcome, a substitute misses the request.

Each follow-up responds to observed errors on these six cases. All participants still get two turns with the same 160-token output cap per turn. The schema and peer drafts can change token usage. The policy grader still checks all three requirements for the final choice. It does not award credit for a plausible label or a description of a possible future action.

To compare all follow-ups, run `scripts/summarize-comparison` with six files in this order — primary, measured, visible stop, ranges, assessment, scope.

Run `make comparison-report` to regrade the six published datasets without starting the model or the database. The test replays the problem generator and sealed alternatives, validates every record against the original shuffled schedule and recomputes pass counts. It cannot certify how an inference was generated. The report script checks topology, status, usage and pair alignment before calculating summaries.
