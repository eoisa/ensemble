# From an owner question to separate checker processes

On 31 December 2026 a local Qwen3 4B lead received one question.

> Check who can still read a private discussion when a security review grant expires.

The [process loss experiment](policy-loss.md) repeats this choice and then stops two checker processes while they are working.

The owner had approved two exhaustive CEL programs, an unrelated class registration policy and a private discussion policy. The lead saw the goal, titles, summaries and bounded metadata. It could pick an option or abstain. It had no access to the code, individual examples, expected decisions, discussion content or scale approval credentials. A second request classified the intent before choosing and did not receive the first answer. Both selected the same source. Only then could the service issue checking tasks.

The [documented mistakes on other questions](selection-trial.md#library-outcome) still matter. This is a fixed integration exercise with two known alternatives. It measures the handoff and timing. It provides no estimate of the reliability of unattended selection on new goals.

## Recorded run

| Evidence | Result |
| --- | --- |
| Local model | Two distinct settled requests, 517 input and 121 output tokens in total. No provider charge or hold. Both decisions completed 5.039 s after creation. |
| Owner | Explicitly offered both programs. The test driver simulated approval from 16 to 64 slots. The model could neither approve the expansion nor move the clock. |
| Assignment | Two dedicated checker processes with 32 slots each, 80 distinct jobs. All 64 leases observed 9.092 s after the launch command began. Another workspace delivered its own request in 2.753 s. |
| Window | Target of 32 for 10 seconds starting 30 seconds after mission creation. Minimum, time-weighted mean and peak were all 64. No model requests counted. |
| Progress | Largest admitted gap 185.520 ms. Requiring gaps of at most 200, 150 or 125 ms gives minima of 64, 32 or 0 respectively. |
| Full trace | 139.167 s from creation through completion with a mean of 48.314, minimum 0 and peak 64. This view uses the full 25,000-worker target. |
| Checks | 134,217,728 comparisons, all correct including 7,973,568 allows and 126,244,160 denials. A separate replay after stopping the service agreed on every job. |

The workers are independently assigned jobs on one Mac. Progress records bound activity between successive batches. The record says nothing about simultaneous CPU instructions or provider throughput. No class registration job was graded. The data are synthetic, so no private forum content was needed.

## Reproduce

After [local setup](on-device.md), run `make policy-led` on a supported Mac. The exercise creates a temporary database and uses the local model. It prints the private run directory. Keep that directory private. The owner simulation and two reader calls belong to this test. Never use the driver with customer data or a live deployment.

The demo sets `ENSEMBLE_DEMO_SPLIT_DEVICE=true`. The combined loopback process claims device tasks and checks each offered evaluator against a configured digest. Dedicated single-workspace logins handle the other tasks and receive no device socket. Filtering happens before quoting, leasing or recording spend. The flag only narrows normal claims. Process assignment is separate from authentication and database authorization. API-only, hosted, external broker and incompatible evaluator configurations fail startup.

The [receipt](results/private-read-model-lead/receipt.json), [input](results/private-read-model-lead/matrix.ndjson) and [trace](results/private-read-model-lead/planned.ndjson.gz) retain the two request fingerprints, approved programs, decision and settlement records without generated text. `make policy-audit` rebuilds the two program descriptions and validates the trace, offer and both calls offline. It tests changed inputs and duplicated calls. This audit cannot attest to the clock or repeat the original model inference. Use `make policy-led` to exercise the full system again. See [retaining the launch receipt](choose-evaluation.md#retain-the-launch-receipt) for a manual check.

## Check the full menu before starting the fleet

Use `make policy-led-rehearsal` to offer two approved programs of 30,000 jobs apiece to the on-device model. It uses a fresh database and creates no checker logins. The driver validates the reading and the chosen plan, stops the mission and checks that only two device calls settled. A rehearsal on 31 December 2026 selected the private discussion checker after 4.011 s. It ended cancelled with zero leases, zero graded jobs and no charges. This test exercises the actual launch path and earns no activity credit.

The much heavier `make policy-led-window` uses the same workload as the [direct half-hour test](two-hosts.md#schedule-and-evidence). The owner simulation authorizes both sources, submits the goal, then reviews each scale change through 28,000 slots. The clock starts at submission. A refusal, a different program, a late decision or a missed target cannot reset or extend the recorded window. The other workspace uses a separate login and worker pool, with both services on one machine. Use the `choice` schedule in [the two-host protocol](two-hosts.md#run-the-comparison) to add another observer on a different host. No product data, account keys or model outputs are exchanged between hosts.

Each approved program covers 48,547,233,792 examples. Only one can run. Allow several hours for the main test and the independent replay, plus substantial CPU, RAM and database space. The scripts use an isolated loopback demo and take no provider or GitHub credentials. A previous selection rehearsal is evidence about that rehearsal alone. Each execution creates its own offer, plans, model calls and approval record.

## Larger clock ranges

The `choice1024` schedule uses the same restricted thread policy and a fresh set of authorized comparisons. Each of three clocks now spans 1 through 1,024. The Cartesian product of 64 combinations of other inputs and 1,024³ time combinations has **68,719,476,736 distinct cases**. The second program in the menu uses the same number of inputs. An agreement permits exactly one program. A new menu, source digests and approval are required. No result or permission transfers from the [smaller trial](#check-the-full-menu-before-starting-the-fleet).

Use `make policy-led-1024-rehearsal` to test both readings and stop before granting worker slots. Use `make policy-led-1024` for the full single-host measurement. On two hosts use `choice1024` in the [schedule](two-hosts.md#schedule-and-evidence). Budget enough time to finish and replay the larger board. A faster evaluator could exhaust the smaller board before a full observation window ends.

Hold all other rules fixed. Use 30,000 assignments, 20 pools of 1,400 slots and the 3,600-second limit per job. Observe from +150 through +1,950 seconds. Every instant requires at least 25,000 distinct workers with accepted grades and comparison gaps no larger than 500 ms. Check the second customer's latency separately, both on the same host and on a separate host. Keep early completion, lease loss, incorrect grades, late starts and rejected probes in the record. Only retries expressly included in the approved workload may proceed. The observation window never moves.

## Shorter assignments

The `choice33600` schedule tests whether **smaller assignments can finish before their individual deadlines** on the full 912-step grid. The original [model-led run](two-hosts.md#when-the-model-chose-the-full-workload) stopped with most jobs unfinished. The new comparison keeps all 48,547,233,792 cases, both approved program options, the same 20 pools of 1,400 slots, a 150 s ramp and a fixed 1,800 s window. The minimum remains 25,000 distinct active workers throughout under the 500 ms progress rule. No reservation, incomplete job, supervisor, model selection or replay contributes to that count.

Each of the 33,600 disjoint ranges holds 1,444,858 or 1,444,859 cases, down from about 1,618,241. Each still has 3,600 seconds to finish. The slowest job now needs about 402 comparisons per second instead of 450. There are 5,600 jobs waiting for a slot at full admission and 862 supervisors. More assignments increase the paperwork and the **aggregate allowance from 108,000,000 to 120,960,000 job-seconds**. This is a separate approval. Neither board has any retry allowance. A fast machine could finish too many jobs to sustain 25,000 for the whole window.

Run `make policy-led-ranges-rehearsal` to validate the two model calls without admitting workers, then `make policy-led-ranges` for a single host or use the [two-host schedule](two-hosts.md#schedule-and-evidence). Count success only after every job is graded and a separate replay agrees on every result. Evaluate both neighbors independently against the 1.20× p95 limit. A missed window, partial result or failed comparison stays in the record. Machine load can differ between trials, so a change in outcome alone cannot establish cause.

The [completed comparison](two-hosts.md#letting-the-model-choose-shorter-assignments) matched on both passes and cleared the activity target at both 500 ms and 400 ms. It fell short at 350 ms. The customer on a separate host met its latency target. The workspace sharing the worker machine missed all four latency checks.
