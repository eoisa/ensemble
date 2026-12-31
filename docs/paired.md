# Losing two worker pools during a nested evaluation

How much verified work continues when one third of the team disappears? A single synthetic mission owner asked the harness to test the invitation queue. The lead delegated jobs 1–30 and 31–60 to two coordinators. Each short job tests 14,400 distinct combinations. None of the three supervisors, the control customer or the load driver can earn worker credit.

## Protocol

* Use the [same matrix](results/paired-dip/matrix.ndjson) for each short attempt. Each worker tests the actual JavaScript function inside the approved WebAssembly checker. A host-side rule supplies the expected result for each combination. The full mission covers 864,000 inputs with no publication and no provider charges.
* Offer six worker processes with ten slots and one database login per process. Start at 16 slots. A scripted **test owner** accepts the service's [request for 60](scale-reviews.md) only after saturation and verifies the signed-in identity and bound terms. A separate customer's process has two slots.
* Starting 25 seconds after mission creation, require **32 distinct active workers throughout 60 seconds**. Keep the [one-second evidence rule](capacity.md) and clock margins unchanged. A missing second of observations cannot be filled with a heartbeat. Even a moment below the target fails the window.
* From +40 seconds, wait for provisional progress from all 60 workers before any final grade. Send kill signals to the first two evaluation processes without waiting between them. Require both exits, revoke the two logins and run the other customer's onboarding mission. Launch two fresh processes. No restart may inherit an interrupted attempt's identity, partial work or timing credit.
* Exactly twenty replacements are authorized. Do not retry an uncertain release, raise the allowance, change the input or shift the window. Every completed run must have 60 unique grades and 86 settled attempts. Those include 20 expired attempts and two turns apiece for the lead and both coordinators.
* After stopping the service and removing the temporary credentials, replay **all** outcomes in a new checker process. Independently run the source in V8 against an arithmetic ranking rule. For this workload both approaches yield 212,400 allowed and 651,600 denied.

## Failed starts

The [four early records](results/paired-dip/starts.json) are projections from the test harness. The first attempt recorded the approval and process warnings but retained no final snapshot. Subsequent attempts recorded the ramp and last observed state. There is no verified overlap claim for an abandoned attempt.

| Attempt | Go parallelism per evaluation process | Niceness for control / evaluation | Last observed result |
| --- | ---: | --- | --- |
| 1 | 12 | 10 / 10 | Never observed all 60 reservations together |
| 2 | 12 | 10 / 10 | Reached 60, exhausted the retry allowance, 19 jobs verified |
| 3 | 3 | 10 / 10 | Lease renewal timed out after 7,968 cases in one job, one job verified |
| 4 | 3 | 0 / 10 | Lease renewal timed out after 2,496 cases in one job, zero jobs verified |

A database sample during the fourth attempt showed clients waiting for the workspace writer and others idle in an open transaction. The first four failures happened before the deliberate process loss. CPU-intensive checking, the worker's own authorization reads and its renewals share a process. Changing priority for the database alone did not prevent that failure.

## Two complete runs that missed the target

The next two attempts used Go parallelism 12 in each evaluation process and default scheduling for PostgreSQL, the API and the small customer. These observations came from a shared 18-core Mac. Other system load varied. They do not establish that a priority setting caused a particular result.

| Recorded run | Evaluation niceness | Window minimum / mean / peak | Below 32 | Expiry and replacement | Other customer |
| --- | ---: | --- | ---: | ---: | ---: |
| [5](results/paired-dip/receipt.json) | 10 | 31 / 41.385 / 60 | 0.152659 s | 30.207 s | 1.561 s |
| [6](results/paired-priority/receipt.json) | 4 | 23 / 34.442 / 44 | 15.847701 s | 44.459 s | 2.476 s |

In [attempt 5](results/paired-dip/planned.ndjson), the shortfall lasted from 4.449832283 to 4.602491099 seconds after the window opened. The interruption came later. The complete [elapsed trace](results/paired-dip/elapsed.ndjson) spans 161.710 seconds. [Attempt 6](results/paired-priority/planned.ndjson) reached 60 during the [whole mission](results/paired-priority/elapsed.ndjson). Only 44 overlapped at its measured peak. Both completed all 864,000 checks.

The other customer's times include polling and the delivery of a simulated pull request and issue update. One sample per attempt supports a functional check only. The physical machine, operating system and database were shared across pools. A process loss does not test a host, region or provider failure.

## Separate control and evaluation

The [next two attempts](results/paired-dip/experiments.json) also failed their predeclared tests.

* **7.** After every eighth completed test the process voluntarily yielded to other goroutines. The worker still missed a lease renewal after 3,072 of 14,400 checks. The mission exhausted its allowance and stopped with no accepted grades. The production checker omits this change.
* **8.** Each dedicated worker ran the expensive evaluations in a [separate process](checker-process.md). Forty jobs passed on the surviving pools. All twenty lost jobs were reassigned. Three went to survivors and seventeen to the two new pools. The test required all twenty on fresh pools before the surviving jobs completed. At the last sample, 43 jobs had passed. The driver stopped the run. There is no final grade or activity claim for it.

The eighth attempt paid twice for compilation at startup. The controller prepared a copy for fixed corpora and the child prepared another for matrices. In the ninth, the worker authenticated the fixed checker bytes but deferred compiling that copy until the first fixed job. That kept recovery from waiting on an unused runner.

## One minute through two failures

[Attempt 9](results/paired-short/receipt.json) held at least **37 workers** at every instant in the [declared minute](results/paired-short/planned.ndjson). It averaged 44.228 and peaked at 60. The timing margin includes the uncertainty of crossing process boundaries. A Go limit of two processors applied to each controller and twelve to each child. This is scheduler parallelism on a shared machine.

| From launch | Observation |
| ---: | --- |
| 2.200 s | All 60 reservations observed |
| 25 s | Measurement opened |
| 40.094 s | Both workers stopped with 20 jobs outstanding, 194,112 provisional comparisons across the mission and zero grades |
| 70.451 s | Two replacement pools held all 20 jobs |
| 85 s | Measurement closed |
| 146.694 s | Mission complete, 864,000 checks passed |

The two kill signals were 55,375 ns apart. The small customer delivered in 2.341 seconds including polling. Each replacement had a unique attempt and the original work digest. The audit matched 60 graded attempts, 20 interrupted attempts and six planning or reconciliation turns to 86 settlements. A new process then replayed every job without service credentials.

The [elapsed record](results/paired-short/elapsed.ndjson) includes startup, recovery and the tail. It averaged 41.936, peaked at 60 and had a minimum of zero. It fails the continuous 25,000-worker requirement. None of these trials establishes sustained external inference capacity, host-failure tolerance or performance on another customer's workload.

## The half hour missed 32

[Attempt 10](results/paired-window/receipt.json) kept the six pools, two coordinators and 60 jobs. The [longer input](results/paired-window/matrix.ndjson) spans 80 days per applicant and **16,384,000** combinations. Forty shards cover 273,067 cases each and twenty cover 273,066. The signed-in trial owner approved 60 slots before the [measurement](results/paired-window/planned.ndjson) opened at +25 s. It closed at +1,825 s.

| Time after mission creation | Observation |
| --- | --- |
| 100.101 s | Two pools interrupted with 20 jobs outstanding, 781,356 provisional checks and no grades |
| 123.159 s | All 20 jobs reassigned to fresh attempts |
| 1,458.362 s | First dip below 32, 1,433.362 s into the window |
| 2,083.899 s | All 60 jobs graded and reconciled |

The minimum was **5**, the average 54.658 and the peak 60. The count was below 32 for **146.782 seconds** in total. The first shortfall occurred over 22 minutes after reassignment. Changing the denominator to an average would conceal that failure. The [whole mission](results/paired-window/elapsed.ndjson) including startup and shutdown averaged 50.829 with a minimum of zero.

The other customer completed 30 assignments with median 1.580 s, p95 3.141 s and maximum 4.406 s including polling. All combinations matched the independent rules in service and on a fresh WebAssembly replay after shutdown. The missing coverage remains a failure even with correct answers. The audit derives the workload again, checks each replacement, and compares both timing records with their original results.

## Sharing checker turns

[Attempt 11](results/paired-fair/receipt.json) returned to the original short input. The six separate checker processes used two Go scheduling threads each instead of twelve. In an isolated WASI checker with more slots than threads, the host now offers another runnable job a turn after eight completed comparisons. The clock still records only validated, sequential completions. A yield never creates a sample. The [progress test](../internal/sandbox/progress_test.go) checks the exact boundaries on both sides of a stall.

At +1.964 s all 60 slots were leased. At +40.215 s two workers were interrupted with 168,960 provisional checks and no grades. Twenty new attempts had leases at +62.349 s. The [planned minute](results/paired-fair/planned.ndjson) held a minimum of **40**, mean 47.663 and peak 60. The [whole run](results/paired-fair/elapsed.ndjson) took 178.110 seconds and averaged 43.425. The other workspace delivered once in 0.839 seconds including polling. All 864,000 checks passed twice. Local test work shared the machine during this trial. It establishes one minute of coverage and does not settle the longer target.

## A finish that interrupted the test runner

Attempt 12 repeated the 80-day workload on the two-thread checker configuration. It began at 07:19:21.540609 UTC on 31 December. All 60 jobs were assigned by +2.159 s. Two processes stopped at +100.059 s with 1,259,317 provisional checks and zero grades. Replacement pools reclaimed their 20 jobs in 22.661 s. The second workspace completed its request during the handoff in 0.798 s.

The primary service reported 16,384,000 passes on 60 jobs at +1,305.268331 s. The planned report showed minimum 0, peak 60, mean 39.079 and 623.910603 seconds below 32. A live interval count found the first dip 1,176.089397 seconds into the planned window. The count never rose back to 32. The plan was a **miss**. Short database comparisons and builds ran on the same machine during this trial.

**Evidence lost.** The next probe after delivery expected the primary mission to be running. It aborted the script and cleanup dropped the database before the runner could save its interval exports or start the independent WebAssembly replay. These are operator observations only. The retained input matched the [original manifest](results/paired-window/matrix.ndjson) byte for byte. Running the JavaScript directly against the rank calculation confirmed 4,070,400 admissions and 12,313,600 denials. That checks the workload, and cannot restore the lost receipts.

Subsequent runs still require overlap on the two early probes and a successful handoff. For the other 28 probes the driver records the primary state before and after the second customer's request. It checks the original plan at both points and rejects interruptions or a return to running after delivery. A short run must count every missing second through the agreed end. The runner also attempts to retain private diagnostics if a probe fails before cleanup.

## A shortfall in the final two seconds

[Attempt 13](results/paired-fair-window/receipt.json) on 31 December 2026 used the [same input](results/paired-fair-window/matrix.ndjson) as attempt 10. The audit compares both manifests byte for byte. It used the cooperative checker scheduling from attempt 11 and the revised probe recorder. The target stayed at 32 workers throughout the 1,800 seconds starting at +25 s. A worker needed qualifying progress at least once per second.

| Same 16,384,000 cases | Attempt 10 | Attempt 13 |
| --- | ---: | ---: |
| Minimum active | 5 | 27 |
| Mean active | 54.658 | 58.760 |
| Peak active | 60 | 60 |
| Time below 32 | 146.782 s | 1.837 s |
| Correct cases on each of two passes | 16,384,000 | 16,384,000 |
| Met the entire window | No | No |

At +2.363 s all 60 slots had leases. At +100.112 s the harness had reported 812,172 provisional checks and no grades. Two processes with ten active jobs apiece were stopped. Fresh attempts on other processes held all 20 jobs 22.977 seconds later. The other workspace completed its request during recovery in 1.593 s including CLI polling. Across 30 probes its median was 0.842 s, p95 2.345 s and maximum 2.421 s. All 28 later probes began and ended while the first mission was running.

The [planned trace](results/paired-fair-window/planned.ndjson) first fell below 32 at +1,823.163 s after creation. Its five adjacent intervals below the threshold last until the planned end at +1,825 s. The [full trace](results/paired-fair-window/elapsed.ndjson) covers 1,891.188 s. All 60 jobs passed. After shutting down the service a fresh WebAssembly replay checked all 16,384,000 cases again.

The shortfall came as jobs finished. The process interruptions happened much earlier. This comparison does not isolate a cause for the change in timing. Other local tests and small model runs shared the machine. Preserve both misses when reporting the larger 100-day workload.

## A larger workload lost coverage early

[Attempt 14](results/paired-extended/receipt.json) used [the 100-day grid](results/paired-extended/matrix.ndjson) from [the predeclared profile](https://github.com/eoisa/isa-harness/blob/50da562/scripts/resilience.py). It increased the workload to 32 million decisions so that a shortfall at the end of the earlier run could be distinguished from shortfalls while all the work was still in progress. The half hour, 25-second start offset, one-second gap limit and minimum of 32 stayed fixed.

**The run failed the continuous-work criterion.** The [planned trace](results/paired-extended/planned.ndjson) averaged 57.508 qualifying workers and peaked at 60. The minimum was 12. The independent recount groups consecutive intervals below 32 into 28 periods, totaling 32.514499936 seconds. All times below are measured from creation of the lead's mission.

| Event | Elapsed time |
| --- | ---: |
| 60 assignments leased | 2.066 s |
| Window opens | 25 s |
| First drop below 32 | 31.326 s |
| Stop two pools with 20 unsettled jobs | 100.220 s |
| All 20 replacement assignments observed | 123.439 s |
| Longest uninterrupted shortfall | 239.171–245.023 s |
| Last shortfall ends | 461.034 s |
| Window closes | 1,825 s |
| [Full execution trace](results/paired-extended/elapsed.ndjson) ends | 2,782.254 s |

The original, ungraded attempts earned no activity credit. The system had recorded 565,668 provisional comparisons across all 60 unfinished jobs near the interruption. The peer completed all 30 missions while the primary was running. Including polling, the median was 0.806 s, the 95th percentile 1.694 s and the maximum 2.537 s.

Every final job passed. A separate [grade replay](results/paired-extended/receipt.json) recomputed all 32,000,000 examples for the same 60 jobs. Every result agreed. The replay took roughly another 72 minutes by the progress log timestamps and receives no credit toward the overlap window. The separate JavaScript and rank checks agreed on 7,960,000 allowed and 24,040,000 denied invitations. Other tests shared the host, including local model inference at the beginning. Those observations cannot establish the cause of the shortfalls. The larger matrix cannot be used to replace the earlier results.

## A full half hour through two interruptions

**[Attempt 15](results/paired-repeat/receipt.json) held at least 40 active tool workers for the full 30 minutes.** The target was 32. The [planned trace](results/paired-repeat/planned.ndjson) averaged 58.921 and peaked at 60. The 60 accepted jobs passed 32,000,000 checks. Independent replay agreed on all 32,000,000. The [input](results/paired-repeat/matrix.ndjson) is byte-for-byte identical to attempt 14. The earlier failure remains in the audit.

The plan was recorded on 31 December 2026 at 15:21:38.738816 UTC. The window ran from 15:22:03.738816 through 15:52:03.738816. This repeat used [the same workload driver](https://github.com/eoisa/isa-harness/tree/65b9af5) and a quieter machine during the window. We did not isolate a cause for the different outcomes.

| Event | Seconds after recording |
| --- | ---: |
| 60 assignments leased | 2.176 |
| Window opens | 25 |
| Two pools interrupted with 20 unsettled attempts | 100.058 |
| All 20 replacement assignments observed | 123.009 |
| Window closes | 1,825 |
| [Full execution trace](results/paired-repeat/elapsed.ndjson) ends | 2,573.630 |

The original interrupted attempts earned no credit. Replacement took 22.950 seconds from the first signal. All 30 peer missions delivered with median 0.797 seconds, p95 0.811 seconds and maximum 1.552 seconds including polling. The peer submitted two initial probes and a further 28 while the main mission remained in progress.

The first pass covered 2,573.183 seconds from the first measured attempt. Repeating the grades outside the service took about another 137 minutes while other work ran. Recounting the timestamps supplied by the operator verifies the arithmetic. It cannot independently establish timing. This is a local, time-shared test of 60 real tool assignments on synthetic inputs. It does not show simultaneous model inference, behavior under unrestricted competing load or 25,000-worker failure recovery.

## Recount

Run `make paired-audit` from the repository root after setup. It requires no service, credentials or customer data. It checks the stored inputs, decision digest, tree, parent and child tallies, 20 distinct expired assignments, exact replacement digests, ledger totals and both interval exports. It also checks that changing the sublead, substituting a duplicate grade, changing the receiving pool or delaying the second kill signal fails review.

The audit uses two implementations for the interval sweep and two independent rules for the expected outcomes. The raw timing, settings, process termination and completed WebAssembly replay are operator-supplied records. Recounting cannot prove their origin. Run a fresh trial to observe those events directly.

For a new trial choose `make paired`. Allow time for setup, execution, process replacement and independent replay. The driver uses its own database, API listener, synthetic credentials and database roles. The output shows the record directory under `.local`. Do not copy raw customer records into a public report.

Use `make paired-window` for the separate half-hour experiment. It predeclares 16,384,000 cases across 60 jobs with a one-hour job limit. The measurement requires 32 workers at every instant from +25 to +1,825 seconds. The driver attempts the two interruptions after +100 seconds and exercises the second customer 30 times. A later replay checks the entire corpus. This is a substantial CPU workload.

Use `make paired-extended` for a separate, predeclared 100-day workload. The 32,000,000 combinations, divided across the same 60 jobs, give fast checkers more work. This changes neither the original experiment nor the 32-worker, 30-minute requirement. Keep misses on both inputs in the results.
