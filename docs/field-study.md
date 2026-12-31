# A second set of 32 orientation tasks

## Purpose

This is a reserved comparison of two proposed changes to the local team. It tests transfer to different small programs. It does not measure work in a customer repository. Program shapes and failure types recur. We wrote these products after developing the proposals, without changing either proposal or asking a model to solve them. Do not tune a proposal after seeing these scores and then count these cases as fresh.

Use the same [base code](https://github.com/eoisa/isa-harness/tree/86a3248), Qwen3 4B model, budget, checker and goal “Make onboarding better.” in each run. Keep every observed mission, including those that stop. Use the same assignment of the forum flag in each run. Run a candidate only if it meets its own development criteria.

- **Control** uses the unmodified model code.
- **Forum** applies the [private discussion patch](results/forum-local.patch) alone. The goal is to share fewer repeated and truncated findings while preserving team delivery. Use the [same decision rule](forum-study.md#decision-rule) on new cases. Also require at least ten successful private teams out of 16.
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

Report all changed outcomes. A delivery requires all protected and reserve checks to pass. Each arm uses the original setting of one proposal per submission. Elapsed time is descriptive because machine load varies. Private selection counts measure exposure, and a model can still fail to use a post.
