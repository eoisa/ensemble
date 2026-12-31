# Which fixes can a stalled builder propose?

## Frozen proposal trial

Start with [the default 4B repair team](repair-study.md#model-size-result) and its recorded 32 missions on [86a3248](https://github.com/eoisa/isa-harness/tree/86a3248). These are familiar development examples. We inspected failures and [the available options](menu-audit.md) before writing the change. Reusing the earlier control reduces inference but introduces drift from hardware load and run order.

The [candidate](results/brief-options.patch) changes how an on-device builder can suggest a small edit when a repair stalls. It recognizes more quoted separators. A phrase such as “at least two” can supply a replacement integer for a lower bound. If a brief describes cycles, the builder can propose a remainder or check for a positive multiple. Suggested edits still need a recorded file read, the original target and an independent passing verdict. The builder receives neither hidden examples nor expected values. This experiment makes no change to hosted authority, model size, forum handling, retry count, menu length or verification policy.

1. Apply `docs/results/brief-options.patch` (SHA-256 `245971a992c3948083454384f13c06c70049ab87e84abd4196fe4830cc3fb104`) to the base checkout. From there run `make db build device` and `go test ./internal/providers`. Use an isolated test database. Set `PATH="$PWD/.local/bin:$PATH"`.
2. Run `scripts/with-device scripts/pilot --comparisons` once. Record every completed decision. Disclose interrupted cases. Never rerun a completed mission for a better result.
3. From the current checkout with the same WASI guest and CLI, run `python3 -B scripts/brief_study.py CANDIDATE.ndjson --replay`. No model is needed for this step. Compare both protected and reserve grades and each separately checked component of a pair.
4. Promote only to a [fresh comparison](field-study.md) if the candidate gains at least three net deliveries, loses no more than two previously successful requests, does at least as well on single and paired faults separately, has no reserve failure, uses fewer tokens per delivery and consumes at most 125% of control tokens and assignments separately. Report both forum slices, elapsed time, calls, gains and losses. The machine is shared and the clock is descriptive only.

This measures whether the model team can finish. A correct option in a fixed menu does not count as a delivery. Direct edits remain possible, and a model can overlook a good option, select the wrong one, or stop before reaching the menu.
