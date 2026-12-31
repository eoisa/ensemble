# From an owner question to separate checker processes

On 31 December 2026 a local Qwen3 4B lead received one question.

> Check who can still read a private discussion when a security review grant expires.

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

The demo sets `ISA_DEMO_SPLIT_DEVICE=true`. The combined loopback process claims device tasks and checks each offered evaluator against a configured digest. Dedicated single-workspace logins handle the other tasks and receive no device socket. Filtering happens before quoting, leasing or recording spend. The flag only narrows normal claims. Process assignment is separate from authentication and database authorization. API-only, hosted, external broker and incompatible evaluator configurations fail startup.

The [receipt](results/private-read-model-lead/receipt.json), [input](results/private-read-model-lead/matrix.ndjson) and [trace](results/private-read-model-lead/planned.ndjson.gz) retain the two request fingerprints, approved programs, decision and settlement records without generated text. `make policy-audit` rebuilds the two program descriptions and validates the trace, offer and both calls offline. It tests changed inputs and duplicated calls. This audit cannot attest to the clock or repeat the original model inference. Use `make policy-led` to exercise the full system again. See [retaining the launch receipt](choose-evaluation.md#retain-the-launch-receipt) for a manual check.

## Check the full menu before starting the fleet

Use `make policy-led-rehearsal` to offer two approved programs of 30,000 jobs apiece to the on-device model. It uses a fresh database and creates no checker logins. The driver validates the reading and the chosen plan, stops the mission and checks that only two device calls settled. A rehearsal on 31 December 2026 selected the private discussion checker after 4.011 s. It ended cancelled with zero leases, zero graded jobs and no charges. This test exercises the actual launch path and earns no activity credit.

The much heavier `make policy-led-window` uses the same workload as the [direct half-hour test](two-hosts.md#schedule-and-evidence). The owner simulation authorizes both sources, submits the goal, then reviews each scale change through 28,000 slots. The clock starts at submission. A refusal, a different program, a late decision or a missed target cannot reset or extend the recorded window. The other workspace uses a separate login and worker pool, with both services on one machine. Use the `choice` schedule in [the two-host protocol](two-hosts.md#run-the-comparison) to add another observer on a different host. No product data, account keys or model outputs are exchanged between hosts.

Each approved program covers 48,547,233,792 examples. Only one can run. Allow several hours for the main test and the independent replay, plus substantial CPU, RAM and database space. The scripts use an isolated loopback demo and take no provider or GitHub credentials. A previous selection rehearsal is evidence about that rehearsal alone. Each execution creates its own offer, plans, model calls and approval record.
