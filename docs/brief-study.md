# Which fixes can a stalled builder propose?

## Frozen proposal trial

Start with [the default 4B repair team](repair-study.md#model-size-result) and its recorded 32 missions on [86a3248](https://github.com/eoisa/isa-harness/tree/86a3248). These are familiar development examples. We inspected failures and [the available options](menu-audit.md) before writing the change. Reusing the earlier control reduces inference but introduces drift from hardware load and run order.

The [candidate](results/brief-options.patch) changes how an on-device builder can suggest a small edit when a repair stalls. It recognizes more quoted separators. A phrase such as “at least two” can supply a replacement integer for a lower bound. If a brief describes cycles, the builder can propose a remainder or check for a positive multiple. Suggested edits still need a recorded file read, the original target and an independent passing verdict. The builder receives neither hidden examples nor expected values. This experiment makes no change to hosted authority, model size, forum handling, retry count, menu length or verification policy.

1. Apply `docs/results/brief-options.patch` (SHA-256 `245971a992c3948083454384f13c06c70049ab87e84abd4196fe4830cc3fb104`) to the base checkout. From there run `make db build device` and `go test ./internal/providers`. Use an isolated test database. Set `PATH="$PWD/.local/bin:$PATH"`.
2. Run `scripts/with-device scripts/pilot --comparisons` once. Record every completed decision. Disclose interrupted cases. Never rerun a completed mission for a better result.
3. From the current checkout with the same WASI guest and CLI, run `python3 -B scripts/brief_study.py CANDIDATE.ndjson --replay`. No model is needed for this step. Compare both protected and reserve grades and each separately checked component of a pair.
4. Promote only to a [fresh comparison](field-study.md) if the candidate gains at least three net deliveries, loses no more than two previously successful requests, does at least as well on single and paired faults separately, has no reserve failure, uses fewer tokens per delivery and consumes at most 125% of control tokens and assignments separately. Report both forum slices, elapsed time, calls, gains and losses. The machine is shared and the clock is descriptive only.

This measures whether the model team can finish. A correct option in a fixed menu does not count as a delivery. Direct edits remain possible, and a model can overlook a good option, select the wrong one, or stop before reaching the menu.

## Development result

The [revised builder](results/brief-options.ndjson) delivered **31 of 32**, up from [27 of 32](results/repair-4b.ndjson). It qualified for the [second study](field-study.md). No previously successful request regressed. The one blocked case, `kitrate`, ended with a safety stop after 45 calls. Both runs count it as a failure.

| Same local 4B model | Control | Brief-informed edits |
| --- | ---: | ---: |
| Single fault | 15/16 | 16/16 |
| Two faults | 12/16 | 15/16 |
| Private discussion | 13/16 | 15/16 |
| Discussion disabled | 14/16 | 16/16 |
| Model calls | 671 | 665 |
| Assignments | 327 | 325 |
| Input and output tokens including failures | 768,041 | 727,529 |
| Tokens per delivery | 28,446 | 23,469 |
| Summed mission seconds | 1,105.681 | 1,198.360 |

The four new deliveries corrected the last day of a repeating interval (`carry`), a room label and flood condition (`rooms`), rounding and minimum staffing (`rotation`) and distance to the next module boundary (`module`). Each was a small JavaScript function. Total recorded tokens per delivery fell by 17.5%. The candidate took longer in this run. The two trials ran at different times under different host load. These measurements do not establish a speed or dollar cost improvement.

The candidate ran once on 31 December 2026. There were no interrupted missions or retries of completed decisions. Replay independently checked all 58 deliveries across both runs on 2,912 protected and 2,816 reserve examples. No reserve check failed. It also checked that the 54 individual components of combined solutions were insufficient alone.

The candidate export has SHA-256 `578a84e9b4979ee567655c3fc7564ad5dbbfac358abaf5cf9733d6f13abbe6fe`. Run `make mission-report` to verify the two pinned inputs and the decision. Run `make brief-replay` to repeat the checks without loading a model. These cases informed the proposed edits. Do not infer success rates for unfamiliar work from this comparison.
