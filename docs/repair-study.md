# Do two proposals help a stalled builder?

## Decision frozen before the trial

Start from [029267f](https://github.com/eoisa/isa-harness/tree/029267f) and the trial driver in this revision. A single goal, “Make onboarding better.”, goes to one local Qwen team with two worker slots, 96 model turns and no outside writes. The lead can inspect the supplied brief, delegate, request independent checks, combine eligible statements and deliver a patch. Count a success only if the delivered bytes improve the original on **both** the protected examples and the separate reserve. Require every example to pass. Retain all blocked attempts, failures and regressions.

| Arm | Builder behavior | Frozen changes |
| --- | --- | --- |
| Current | Existing menu and one submission | None |
| One | Fill unused menu slots on eligible retries. Add a few small expressions including a clamp around a sum or difference, a matching status flag and a vertical bar separator. Submit one statement. | [one-choice.patch](results/one-choice.patch) |
| Two | Offer the same statements. If an option has a linked alternative, selecting it submits two independent changes from the same original, each with a separate verifier. | [two-choices.patch](results/two-choices.patch) |

One is a control for the extra suggestions. Two links the next untried option in menu order. Where combining edits requires distinct authors, only link alternatives on the same line. A different builder attempt must still propose the other statement. The controller checks the sealed option numbers, bytes, read grants, source and remaining assignment limit before scheduling either grade. Both verifier assignments must settle before the lead resumes. The lead cannot select the tests or claim a passing result. Private task history stays local.

The new [32 synthetic products](../scripts/comparison_cases.py) contain short JavaScript functions. Sixteen require one statement and sixteen have two-statement reference fixes. For each half of the schedule, four cases in each group use a restricted team thread and four use private work without agent posts. A case has the same forum setting across all arms. The schedule and both example sets hash to `2d399cc5b8d68fc8a49e51c1a5d04969c32f9b3a4b628c9b2bd35873a15b6e2b`. There are 1,627 protected inputs and 1,579 reserve inputs. The driver grades the reserve only after the mission finishes. Some bug patterns recur from earlier development. The requests and inputs are new. No unseen production repository or vendor model is tested.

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
