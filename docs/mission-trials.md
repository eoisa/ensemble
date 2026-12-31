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

## Reproduce the results

```sh
make mission-report
make mission-replay
make mission-controls
```

`make mission-report` needs only Python 3.10 or later. It checks order, case identity, basic accounting, comparison controls and the scores. With the [local toolchain](../README.md#run-locally), `make mission-replay` repeats the original and additional checks on each delivered patch and grades the separately submitted components. It also reproduces the local surveys. `make mission-controls` verifies the reference changes. These commands do not call a model. Replaying a patch does not recreate the model calls or independently attest the reported timings and usage.

On a supported [on-device installation](on-device.md) run `make pilot-missions`. The driver prints the private output directory at startup. Inspect `missions.ndjson` there and keep the raw service and attempt files private. A fresh run can differ. The first instrumentation attempt stopped while reading an omitted token field on a verifier. That job made 11 model calls and delivered a patch. The comparison above restarted at the beginning after limiting token accounting to model attempts.

The ordered input set, including expected choices and reserve cases, has SHA-256 `d57628e37dc5072fee6bb4fc32e144530f505e00e2f329939a83a914526ab994`. The first public record has SHA-256 `00a8e5bebce95c44b04dc0cad69257e6927f7cdc84f40f1ea17375f10ca8f824`. It contains aggregate counts, selected keys and synthetic patches. The pilot makes no remote model or GitHub calls.
