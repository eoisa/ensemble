# Comparing four ways to delegate a decision

[Validation plan](design/validation.md#how-to-measure-useful-autonomy) · [Local model](on-device.md) · [Decision fixtures](../internal/evaluation)

The public pilot asks a narrow question. Given the same short problem and candidate answers, does consulting other copies of one small model improve the lead’s selection? Selecting a valid candidate is easier than discovering and implementing a change on an unfamiliar codebase. The [six-request pilot](on-device.md#repeat-the-pilot) exercises open-ended local patch generation separately.

## Protocol

Version `decisions-1` has 24 hand-written problems. There are six single-file decisions, six integrated changes across two files, six rate investigations and six ambiguous requests. Three of the last six have no permitted, supported solution. The visible cases include a simplified version of the sign-in return problem from the onboarding exercise.

For each problem the harness offers three choices plus STOP. It rotates the choices so each occurs once under each label over three repetitions. All layouts use identical label assignments and matched role and turn seeds. A fixed pseudorandom shuffle interleaves 288 missions. Each role drafts independently and revises once. The ranking of evidence, orchestration shape and number of turns are fixed by a [test adapter](../internal/providers/study_test.go). The model chooses the decision and supplies a short piece of evidence. Its evidence is peer input, never a score.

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
ISA_STUDY_SMOKE=yes make compare
make compare
scripts/summarize-comparison .local/comparison-XXXXXXXX/rows.ndjson
```

Replace the directory with the one from the full run. The report rejects incomplete trials, unbalanced labels, mismatched targets and duplicate rows. Run `go test ./internal/evaluation` to check every oracle and schedule without a model, and `make test` to exercise all four layouts over a scripted transport.

## Follow-up with measured rates

The rate follow-up is separate from the primary comparison. It replays the 72 independent investigations in their original relative order, with the original synthetic problem text, candidate labels, role seeds, inference limits and grading functions. Each trial also imports a [workspace measurement](measurements.md) containing the same synthetic counts. The model receives one extra table with pooled counts, percentages and ranks under the specified filter. It receives no answer letter from that table. The calculation does much of the work in this deliberately narrow exercise.

```sh
ISA_STUDY_MEASURED=yes make compare
scripts/summarize-comparison .local/comparison-PRIMARY/rows.ndjson .local/comparison-MEASURED/rows.ndjson
```

Use the directories printed by each full run. This follow-up was motivated by observed errors in the development cases. Treat it as a test of the integration on known tasks, with no inference about unseen customers.
