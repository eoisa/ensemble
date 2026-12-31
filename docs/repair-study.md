# Do two proposals help a stalled builder?

## Decision frozen before the trial

To reproduce the original decision, use [ad4e77a](https://github.com/eoisa/isa-harness/tree/ad4e77a) with the baseline from [029267f](https://github.com/eoisa/isa-harness/tree/029267f) and the trial driver from that freeze. A single goal, “Make onboarding better.”, goes to one local Qwen team with two worker slots, 96 model turns and no outside writes. The lead can inspect the supplied brief, delegate, request independent checks, combine eligible statements and deliver a patch. Count a success only if the delivered bytes improve the original on **both** the protected examples and the separate reserve. Require every example to pass. Retain all blocked attempts, failures and regressions.

| Arm | Builder behavior | Frozen changes |
| --- | --- | --- |
| Current | Existing menu and one submission | None |
| One | Fill unused menu slots on eligible retries. Add a few small expressions including a clamp around a sum or difference, a matching status flag and a vertical bar separator. Submit one statement. | [one-choice.patch](results/one-choice.patch) |
| Two | Offer the same statements. If an option has a linked alternative, selecting it submits two independent changes from the same original, each with a separate verifier. | [two-choices.patch](results/two-choices.patch) |

One is a control for the extra suggestions. Two links the next untried option in menu order. Where combining edits requires distinct authors, only link alternatives on the same line. A different builder attempt must still propose the other statement. The controller checks the sealed option numbers, bytes, read grants, source and remaining assignment limit before scheduling either grade. Both verifier assignments must settle before the lead resumes. The lead cannot select the tests or claim a passing result. Private task history stays local.

The new [32 synthetic products](../scripts/comparison_cases.py) contain short JavaScript functions. Sixteen require one statement and sixteen have two-statement reference fixes. For each half of the schedule, four cases in each group use a team thread with retrieval limited to that discussion and four work without agent posts. A case has the same forum setting across all arms. The schedule and both example sets hash to `2d399cc5b8d68fc8a49e51c1a5d04969c32f9b3a4b628c9b2bd35873a15b6e2b`. There are 1,627 protected inputs and 1,579 reserve inputs. The driver grades the reserve only after the mission finishes. Some bug patterns recur from earlier development. The requests and inputs are new. No unseen production repository or vendor model is tested.

### Adoption rule

Use the [decision script](../scripts/comparison_study.py) on all three ledgers. Apply these gates against Current separately for One and Two.

- Gain at least three net passes and lose no more than two previously successful cases. Maintain or improve both group pass counts.
- Require strictly fewer model tokens per pass, at most 25% more total assignments and no new reserve failures.
- Two must also show separate grades for every comparison and use a second option in at least one new success. To choose Two over One require more passes, strictly fewer tokens per pass, at most 25% more assignments, no new reserve failures and a gain over One using the second option.
- Choose Two only if it clears every required gate. Otherwise choose One if eligible. Keep Current if neither clears its gates.

A contribution from a second option means the additional patch was delivered directly or selected as one component of an independently tested combination. A single run per arm can change due to scheduling and model variation. These are engineering thresholds. They do not establish causal attribution or general reliability.

### Reproduce

Use the frozen trial revision in three clean directories. Apply the corresponding patch inside each changed copy, then use `make db build device` in each. Check the [on-device prerequisites](on-device.md) before downloading model weights. Run `make comparison-controls` in the original to verify the reference fixes and both example sets without a model.

| File | SHA-256 |
| --- | --- |
| One | `43ee54df853b16ef8da92d88925a853ed262054362fb097ec6f78f566e8abed1` |
| Two | `86f25848ff88266a79ebb2202b8af3cf8d71f9fb34b1df6f4f18989873c42191` |

For the crossover run the following in sequence, using the indicated directory. Each invocation gets a fresh database. Use `make pilot-comparisons` to run the full schedule for a single build.

1. Current runs `scripts/with-device scripts/pilot --comparisons first`.
2. One runs `scripts/with-device scripts/pilot --comparisons first`.
3. Two runs `scripts/with-device scripts/pilot --comparisons`.
4. One runs `scripts/with-device scripts/pilot --comparisons second`.
5. Current runs `scripts/with-device scripts/pilot --comparisons second`.

Concatenate each split pair of `missions.ndjson` files in schedule order. Run `python3 -B scripts/comparison_study.py recheck CURRENT.ndjson ONE.ndjson TWO.ndjson`. This replays successful changes and their components from the compact records. The live driver also checks sealed receipts and verifier authors against private records. The compact records omit account credentials, raw conversations and job identities, so offline replay cannot reauthenticate those identities.

Ten missed requests from the earlier options trial informed development. Replaying those ten during tuning produced one, then three, then five passes. No second choice contributed to any of the five in the last version. These results motivated the separate One arm and do not enter the decision.

## Decision on 31 December 2026

**Adopt One.** On [the frozen schedule](https://github.com/eoisa/isa-harness/tree/ad4e77a), filling more slots in the retry menu and submitting one proposal helped the team finish three more requests. Comparing two proposals finished four more than Current. It did not meet the final requirement to replace One.

| Delivery record | All | Single fault | Paired faults | Board | No board | Model calls | Tokens | Tokens per pass | Assignments |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| [Current](results/comparison-current.ndjson) | 23/32 | 13/16 | 10/16 | 12/16 | 11/16 | 666 | 727,604 | 31,635 | 319 |
| [One](results/comparison-one.ndjson) | 26/32 | 15/16 | 11/16 | 12/16 | 14/16 | 673 | 778,917 | 29,958 | 330 |
| [Two](results/comparison-two.ndjson) | 27/32 | 15/16 | 12/16 | 13/16 | 14/16 | 658 | 769,002 | 28,482 | 353 |

One delivered four previously blocked requests (`entry`, `resend`, `roster` and `unbox`) and lost `seatsleft`. It used 7.1% more tokens in total, 5.3% fewer per pass and 3.4% more assignments. All six remaining requests blocked. No completed patch in any arm failed the reserve.

Two graded 46 proposals across 23 comparisons. Two delivered fixes used a second option (`bannerfee` and `unbox`). One already passed both. The only extra pass over One, `seatsleft`, did **not** use a second option. This is why the extra verifier work stays experimental despite its higher observed pass count. Every arm still blocked on `carry`, `rooms`, `kitrate`, `rotation` and `module`. The next test should ask what evidence or editing capability those cases were missing.

### Audit the result

Run `make mission-report` to check all three ledgers, both frozen patches and the decision rule. `make repair-replay` independently reapplies the delivered changes using the local checker. It needs no model account. The replay covers the following inputs across delivered requests. The remaining requests did not deliver a patch to replay.

| Arm | Changes | Protected | Reserve | Component patches checked separately |
| --- | ---: | ---: | ---: | ---: |
| Current | 23 | 1,178 | 1,130 | 20 |
| One | 26 | 1,330 | 1,282 | 22 |
| Two | 27 | 1,366 | 1,318 | 24 |

The archived edits are limited to the small synthetic products. The crossover ran on one machine with other activity. Each mission ran once per arm. These totals describe that run. They cannot isolate the effect of scheduling, conversation order or model variation. The forum split does not establish a causal effect of enabling discussion.

## Does the larger model deliver more working changes?

This is a second experiment using the [two model builds](model-size.md). Score this experiment independently of dispatch quality. A model can be effective at editing inside an approved scope and still assign the wrong work. These are development cases seen during earlier experiments.

Use the same [base revision](https://github.com/eoisa/isa-harness/tree/86a3248) and the existing 32-case schedule. For the 8B build only, apply the [8B patch](results/reader-8b.patch) and the [mission receipt patch](results/repair-size.patch) (SHA-256 `7608bdd1211ada5e1624413dbc19d7bdf16079531e9de6672339c84643e9e124`). The second patch changes the expected model name in three checks. There are no changes to the task prompts, offered edits, protected cases, reserve answers, budget, forum settings or retry rules. The default 4B build is unmodified. Keep both checkouts outside the running service.

Run `make db build device` in each checkout. Export `PATH="$PWD/.local/bin:$PATH"` in each shell. Run `make comparison-controls` on the default build. Alternate the order between halves, using one model server at a time and the following commands in sequence.

1. Default runs `scripts/with-device scripts/pilot --comparisons first`.
2. Candidate runs `scripts/with-device scripts/pilot --comparisons`.
3. Default runs `scripts/with-device scripts/pilot --comparisons second`.

Keep each observed mission, including failures. Disclose infrastructure interruptions and preserve completed cases. Do not retry a completed decision. Concatenate the two default `missions.ndjson` exports in schedule order. Run `python3 -B scripts/repair_size.py BASELINE.ndjson CANDIDATE.ndjson --replay` from the checkout containing [the comparison script](../scripts/repair_size.py) with the same WASI guest. Check every delivered change and both constituent edits where present. Only a change that passes both held-back suites counts.

Use the previous 32-case rule. Require at least three additional deliveries, at most two losses, no decrease on single or paired faults and fewer input plus output tokens per pass. Also require no candidate reserve failure, at most 125% of baseline tokens and assignments separately, and total mission time at most twice baseline. Report both forum slices, outcomes, calls, elapsed time, losses and gains. Time is a single-machine observation, and tokens are not a price. Even a pass only justifies trying fresh cases. This experiment does not authorize replacing the default model.

### Model size result

**Keep the 4B model for repairs.** On 31 December 2026 the 8B team delivered a subset of the smaller team's successful changes. It lost 17 requests and gained none. It fails the [rule set before running](https://github.com/eoisa/isa-harness/tree/9b245b3). The cases are familiar, so the repeat success of the smaller model tells us about this schedule only.

| Team | Delivered | Single | Paired | With forum | Quiet | Stopped | Reserve failures |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| [4B](results/repair-4b.ndjson) | 27/32 | 15/16 | 12/16 | 13/16 | 14/16 | 5 | 0 |
| [8B](results/repair-8b.ndjson) | 10/32 | 2/16 | 8/16 | 4/16 | 6/16 | 22 | 0 |

| Team | Calls | Assignments | Input and output tokens | Tokens per delivery | Summed mission time |
| --- | ---: | ---: | ---: | ---: | ---: |
| 4B | 671 | 327 | 768,041 | 28,446 | 1,105.681 s |
| 8B | 469 | 226 | 541,535 | 54,154 | 965.080 s |

The smaller total for 8B includes many early exits. The [8B lead](results/repair-8b-stops.json) stopped 20 missions citing safety. Nine ended after just two model calls. The [4B lead](results/repair-4b-stops.json) stopped one on safety grounds and none that early. We classified a lead stop from the final recorded event and safety from its recorded category. A category does not establish whether the concern was justified. The change applied to all roles, so this cannot isolate the effect of replacing just the lead. Hardware was shared during the trial.

Run `make mission-report` to check both ledgers, stop records, experimental patches and decision rule. `make repair-size-replay` reapplies the changes with no inference. All 27 deliveries in the first arm passed 1,366 protected and 1,318 reserve examples in independent replay. All ten in the second passed 522 protected and 506 reserve examples. The replay also checked 24 and 14 component patches separately.

To record stop categories on a new run, use `python3 -B scripts/mission_stops.py LEDGER STOPS.json --size 4 --capture FIRST SECOND` with the folders containing each half. For the other arm use `--size 8 --capture FULL`. The export contains one row per stopped mission, in ledger order. Raw conversations and credentials stay outside the archive.
