# How many workers made progress together?

One owner asked Ensemble to check [private-thread permissions](policy-checks.md) on an exhaustive grid of time values. This exercise runs the serving API, a PostgreSQL database and dedicated worker processes. Every worker receives a different range of inputs and computes every decision in that range. The expected decisions come from a separately represented table. The checker cannot write to a thread.

Use this test to study scheduling, counting and failure under concurrent work. The product question is small enough to test against the actual database with 4,096 examples. The larger grids are synthetic performance workloads. They do not measure improved onboarding, model intelligence or database authorization throughput.

## What counts

* Each worker must have one distinct assignment, one current lease, a trusted record of completed comparisons and an accepted grade. The [runner](../internal/sandbox/policy.go) timestamps an actual comparison after it has a decision and checks the expected value. A heartbeat or provisional count cannot satisfy the test.
* The [activity ledger](capacity.md) separates progress across gaps longer than the predeclared limit. Earlier runs used one second. New policy trials use [half a second](#a-half-second-limit). It trims the intervals by clock uncertainty and authorization, unions them per worker and counts finishes and starts at every boundary. The minimum checks the entire declared window. A single uncovered millisecond can fail it.
* The workers are time-shared on a single Apple M5 Max. The checker offers other runnable jobs a turn after eight comparisons. A span can include scheduling delays up to the gap limit. The count describes distinct jobs making measured progress under this definition. The machine did not execute thousands of CPU instructions in independent cores at the same instant.
* Model work contributed zero. Queued ranges, coordinators, authorization, retries without accepted grades, the comparison customer and the offline replay contribute zero to reported concurrency. No commercial accounts, real repositories, public delivery targets or remote databases participate.
* The synthetic owner approves each proposed band through the ordinary authenticated API. Only the disposable test driver simulates those decisions. Running it gives no authority to another deployment. Use the [scale review flow](scale-reviews.md) for a real workspace.

## Recorded windows

| Trial | Active target and window | Measured minimum / mean / peak | Delivered cases | Other customer |
| --- | --- | --- | ---: | ---: |
| [500 slots](results/private-read-500/receipt.json) | 500 for 60 s starting at +15 s | 500 / 500 / 500 | 262,144,000 | 1.582 s |
| [5,000 slots](results/private-read-5000/receipt.json) | 5,000 for 120 s starting at +35 s | 5,000 / 5,000 / 5,000 | 2,097,152,000 | 1.581 s |

The 500-slot run began at `2026-12-30T19:37:24.398265Z`. Two dedicated worker logins each ran 250 jobs with one checker scheduling thread per pool. Fourteen lead or coordinator tasks divided and collected the work. Over the complete 151.154 seconds, the mean was 486.083 and the minimum was zero. The maximum exported progress gap was 113.714 ms. All decisions agreed with the table and reproduced after shutdown. The other customer's onboarding exercise includes CLI polling and simulated GitHub actions.

### Two failures at 5,000 slots

The [retained observations](results/private-read-attempts.json) come from two separate missions with the same 2,097,152,000 inputs, 5,000 jobs, a 35-second ramp and a two-minute window. Both came up short. Neither produced a complete timing proof.

1. The first filled all 5,000 slots. During the completion burst, ten processes logged 734 turn deadlines in seven consecutive seconds. The final watch recorded 4,354 accepted assignments out of 5,133 including supervisors. An expired assignment needed a retry. The approved allowance was zero, and the service blocked the run. The available logs cannot show exactly how many comparisons the unfinished tasks executed. They do not identify a single slow database query.
2. The second stopped at the 1,000-slot band. While the test driver waited, early jobs finished. With only 3,970 ready jobs in one observation, the scheduler could no longer justify 4,000 new places. A second observation showed 3,416 ready. The driver timed out without forcing a scale decision. Both counts were observations during a live run. The test stopped the disposable deployment afterward.

Two changes address those different problems. First, the [worker](../internal/execution/gather.go) can collect up to 32 successful, zero-cost matrix receipts over at most 500 ms in larger pools. The checker clock has stopped. A full batch or cancellation ends collection early. Each grade still needs the original task, delegation, authorization, checker and lease. The 30-second lease, billing rules, heartbeat policy and transaction deadlines did not change. Second, the next trial distributes the same cases across 5,400 disjoint jobs so that 400 extra jobs are available to absorb early completions. No duplicate test input is added. Neither change relaxes the activity or approval threshold.

### Two minutes at 5,000

The next mission began at `2026-12-30T19:58:28.950878Z`. Ten separate pools had 500 slots each. At 10.852 seconds the observer saw 5,000 reservations. Counting began at 35 seconds, independently of the observer. Through 155 seconds the minimum was 5,000 active assignments with a maximum observed progress gap of 248.756 ms and a maximum one-sided timing allowance of 140.566 ms. Four hundred waiting ranges did not contribute to that window. Over the complete 415.735 seconds, the minimum was zero and the mean was 4,507.451.

The service settled 5,682 turns covering 5,400 distinct ranges and 141 supervisors. Every range matched. A separate process replayed the same 125,201,120 permits and 1,971,950,880 denials after the service shut down. The failed attempts remain separate.

### How much the progress rule matters

The same 5,000 workers still count through the full two minutes if the maximum permitted gap falls from one second to a quarter second. A tighter requirement needs more evidence. Each record contains the largest gap in the entire span. It does not say where that gap occurred. The audit discards a whole span if any gap in it exceeds the new limit, even if it might have been outside the window. The numbers below are conservative lower bounds. A zero here means this method cannot certify a positive minimum at that threshold.

| Trial | 100 ms | 200 ms | 250 ms | 500 ms | 1,000 ms as declared |
| --- | ---: | ---: | ---: | ---: | ---: |
| 500 | 250 | 500 | 500 | 500 | 500 |
| 5,000 | 0 | 2,672 | 5,000 | 5,000 | 5,000 |

## Trials targeting 25,000

The next trials used exactly the same 27,000 disjoint jobs and 4,607,442,944 cases. Each mission declared the same 120-second ramp and 60-second window when created. The exercise requires all 27,000 outcomes before it can count active workers. There is no credit for incomplete missions even when workers reported progress during the window.

### Two attempts with 50 pools

* [Admission](results/policy-admission.json) began at `2026-12-30T20:27:51.937219Z`. Each of 50 one-thread checkers had 500 places. The system proposed four increases and reached the 10,000 band. Operators observed 227 turn deadlines and 24 missed process reports. A later sweep over the 50 executor records counted 227 expired leases. That sweep paged through a changing mission. Matching counts do not identify a one-to-one relationship. By the last read, 2,007 jobs had finished. Fewer than 25,000 ungraded ranges remained and the driver stopped. No measurement is available.
* [Settlement](results/policy-settlement.json) began at `2026-12-30T20:31:29.831228Z` with the same limits. The scheduler now issued at most two new partitioning tasks in each claim. Each can create as many as 40 child tasks in its own transaction. The number of completed partitions and the ordinary leaf batch size stayed unchanged. All five increases succeeded. The driver observed 25,000 reservations at 76.189 s and the system reported progress on 25,000 unfinished jobs before the window. Later, after 17,997 accepted jobs and 3,071,116,697 accepted comparisons, the mission blocked on a renewal timeout. The last job reported 84,459 comparisons. It did not receive a grade. There were 6,381 turn deadlines and 92 missed process reports across the entire attempt, including cleanup. Several database notices identified a cancelled wait for the workspace writer. The logs do not establish which transaction caused it. No overlap is reported.

The second customer's pause completed in 46.950 ms including the CLI. Its worker confirmed return in 942.001 ms. Its p95 read latency rose from 13.622 ms to 128.850 ms, failing both the 100 ms and 1.2× limits. An additional diagnostic after the window alternated 160 reads each of health, readiness and that same delivered mission. Respective total p95 values were 4.300, 10.093 and 110.241 ms. Waiting for headers accounted for 109.088 ms at p95 in the mission group. These are separate distributions. The recorded rows are start offset, request send time, wait for headers, body read, client verification, total duration (all in ns), then body bytes. The diagnostic never affects the declared result.

### Ten larger pools stopped during admission

[The third attempt](results/policy-reserve-stop.json) used ten pools of 2,600 slots. The test owner approved an extra 1,000 slots beyond the minimum. The highest recorded reservation count was 25,832 at +127.028 s. The last sample at +209.427 s showed only 8,694 remaining. The service had accepted 30 jobs and 5,119,382 comparisons. The driver stopped before the peer experiment. The logs show 25,830 turn timeouts including cleanup and 32 missed process reports. They do not identify the first failure. No measured concurrency is claimed.

### A minute above 25,000

[The fourth attempt](results/private-read-25000/receipt.json) began at `2026-12-30T20:53:07.228555Z` with twenty pools of 1,300 slots each. Each pool had its own PostgreSQL identity, worker process and single-threaded CEL checker process on one laptop. The CPU evaluator streamed one input tuple at a time instead of retaining a full page per job. The independently computed expectation and its comparison still precede every progress observation. The signed-in synthetic principal approved six scale increases through 26,000. All reservations filled by +64.654 s.

| Clock | Minimum | Mean | Peak | Time below 25,000 |
| --- | ---: | ---: | ---: | ---: |
| Declared minute at +120 s | **25,997** | 25,999.943 | 26,000 | 0 s |
| Full 603.698 s | 0 | 22,892.018 | 26,000 | 165.652 s |

The [trace](results/private-read-25000/planned.ndjson.gz) includes 26,005 qualifying jobs and 995 excluded intervals in the planned window. Intervals describe overlapping work by authorized logical workers sharing processors. A worker can be descheduled between completed comparisons. The records do not show 25,997 instructions running on different physical cores or any simultaneous model calls.

A stricter test discards the entire span of a job if its longest gap between outputs exceeded a chosen cutoff, even outside the selected minute.

| Maximum gap | 100 ms | 250 ms | 350 ms | 400 ms | 420 ms | 500 ms | 1 s |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Minimum concurrent jobs | 0 | 9 | 21,037 | 24,858 | 25,753 | 25,997 | 25,997 |

The longest observed gap was 463.441 ms. Every pool completed between 1,332 and 1,366 jobs. All 27,000 disjoint jobs passed, with 698 supervisors and 28,396 settled attempts including the two supervisor turns each. There were no expired attempts, paid calls or repository effects for this workload.

After shutdown, all 4,607,442,944 outcomes matched again in six-way local replay. The controller's first offline launch overflowed the operating system's signed millisecond poll timeout before the first progress record. The original, unchanged checker was relaunched offline with the saved manifest digest, plan ID and trace, and no service credentials. The new runner bounds each poll without extending the overall deadline or restarting a job. Replay checks outcomes. It cannot verify the historical clock.

**The peer latency requirement failed.** The other customer paused in 50.390 ms including CLI overhead. Its interrupted assignment returned within 928.674 ms and the customer resumed successfully. The p95 of 1,000 authenticated reads went from 3.170 ms to 41.184 ms. The latter is below 100 ms but 12.99 times baseline. This trial also covers only a minute of the requested half hour.

### Testing lower priority

A [repeat with 20 pools](results/policy-background.json) tested batched reads and the macOS background scheduling class on checker children. The mission stopped during the 10,000-slot step. Seventeen children reported a six-second page limit as their first stop. The other three reported loss of authority. No job earned a grade. The runner keeps the normal reduced priority and omits the background class. The peer comparison never began.

### The first half-hour attempt stopped during admission

[This run](results/policy-window-start.json) began at `2026-12-30T21:25:05.717521Z` with the normal scheduling class, batched mission reads and 20 pools of 1,400. It required 25,000 for the full half hour after a 150-second ramp. The owner simulator granted each increase through 28,000. The largest observed reservation count was 27,808 after 110.478 seconds. All 20 pools reported a lease renewal timeout as their first checker stop.

The observer recorded 27,805 turn deadlines, 60 missed check-ins and no remaining leases at +155.992 s. Only six jobs completed, with 4,466,097 decisions. The matrix allowed no retries and blocked. No concurrent work is credited and no loaded peer reading was obtained.

### The second half-hour attempt stopped during returns

The [next attempt](results/policy-window-return.json) used the same 30,000-job workload with [concurrent renewals](lease-storage.md#concurrent-matrix-renewals). Its plan began at `2026-12-30T22:13:20.251901Z`. It reached all 28,000 leases at +49.864 s and collected all four sets of peer observations. The other workspace paused in 52.942 ms including CLI overhead. Its p95 read latency rose from 1.163 ms before launch to 63.271 ms near the beginning of the window, then 34.152, 31.849 and 66.801 ms. Every loaded sample missed the relative limit.

The window ended at +1,950 s. At roughly +2,914 s, during a burst of results, worker turns began timing out. All 20 pools reported a lease renewal timeout as their first checker stop. The observer counted 19,823 turn deadlines and 72 missed worker reports. The mission exhausted its retry allowance. The last receipt shows 10,197 accepted grades covering 7,590,128,295 comparisons, 115 other accepted tasks and zero outstanding leases or charges. The machine also ran unrelated work, including a separate local model exercise. The observations do not establish a single cause.

**No capacity credit.** Even though the error occurred after the planned window, there is no complete replay for these jobs. A partial count cannot establish simultaneous work. The next comparison needs to protect live check-ins while other jobs are returning results, then verify every grade and interval.

### A half hour above 25,000

The [third attempt](results/private-read-half-hour/receipt.json) completed both passes. Twenty pools served one owner's 30,000 disjoint jobs with 28,000 seats after five intermediate approvals. The test driver acted as the owner. All seats were leased at +44.563 seconds. The API had committed to count from `2026-12-30T23:25:22.229408Z` to `23:55:22.229408Z` before workers began. It left the ramp and tail in the [whole-mission figures](#recount-the-records).

| Period | Minimum | Mean | Peak | Time below 25,000 |
| --- | ---: | ---: | ---: | ---: |
| 1,800 seconds starting at +150 s | **27,982** | 27,999.978 | 28,000 | 0 s |
| Full 2,810.425 seconds | 0 | 25,236.843 | 28,000 | 323.100 s |

All **22,330,474,496** decisions (1,335,520,032 allows and 20,994,954,464 denials) matched the independently specified answer on the live pass and again on offline replay. These are real executions over a synthetic authorization grid. The [trace](results/private-read-half-hour/planned.ndjson.gz) covers all 30,000 graded jobs and their checks. The counter included 28,045 progress intervals and excluded 6,441 for the declared window. Individual pools finished between 1,400 and 1,624 jobs. No reservations expired or ended with unknown charges. The 780 supervisors and reducers have no execution credit. [Backpressure on grade submission](lease-storage.md#keeping-grades-out-of-the-renewal-queue) and larger batches of zero-cost renewals were in place. The comparison with earlier trials changes both variables.

**The counting rule matters.** These jobs shared a single machine. A worker can be waiting its turn between two observed outputs. The longest gap within an accepted interval was 995.977 ms. The predeclared rule splits a span at gaps above one second and trims uncertain endpoints. The sensitivity test discards the entire span if even one gap exceeds a stricter threshold. A lower number is conservative because the record cannot reconstruct every intermediate timestamp.

| Maximum gap | 100 ms | 350 ms | 500 ms | 600 ms | 700 ms | 750 ms | 800 ms | 850 ms | 900 ms | 1 s |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Minimum concurrent jobs | 0 | 0 | 2,654 | 13,441 | 20,092 | 23,524 | 24,097 | 25,972 | 27,244 | 27,982 |

**Customer isolation failed.** The second workspace's baseline p95 was 0.885 ms for 1,000 authenticated reads. Starting at the opening of the window and again at +600, +1,200 and +1,740 seconds, the same operator measured 40.421, 35.885, 32.866 and 38.157 ms. The worst was 45.67 times baseline. All were below the absolute limit of 100 ms. All exceeded the relative limit of 1.2 times baseline. The pause command took 68.615 ms. The service recorded the stop at 20.972 ms and the single worker's return at 967.235 ms.

This meets the local tool-concurrency threshold with the stated progress rule. The hosted release gate remains open. This test involved zero provider calls, no deployment to separate physical hosts, and a synthetic workload. [Further comparisons](peer-latency.md) vary the other customer's storage, service and read path.

## Repeat on Linux

A [Linux guest](linux-capacity.md) ran the same 500-slot experiment with the concurrent lease renewal implementation. Its [saved trace](results/private-read-linux/receipt.json) comes from an isolated three-vCPU system. It reached all 500 assignments after 4.693 seconds, completed 262,144,000 checks in 148.380 seconds including CLI polling, and sustained all 500 through the declared minute. The longest observed comparison gap was 47.547 ms. The peer finished in 1.555 seconds. The Linux guest replayed all decisions. A separate macOS process checked the receipts and independently reconstructed the interval counts from the transferred evidence.

The [larger Linux trials](linux-capacity.md#larger-runs-and-scheduling) reached progressively higher reservation bands, including all 26,000 on the fifth and seventh launches. None completed. The sixth stopped before the measurement window. The fifth missed both its ramp deadline and the peer latency target. The seventh reached all reservations before the window, missed the peer target and later lost renewals and checker pages. `make policy-audit` checks all seven stopped runs, including their exact owner approvals and the peer sample when present.

## Recount the records

Run `make policy-audit`. The [audit](../scripts/policy_audit.py) checks the source, process identities, approvals, dispositions, partitions, archive hashes and recorded replay. It reconstructs the whole-mission clock from the declared offset and checks both views with the Go recount and a separate [Python interval sweep](../scripts/matrix.py). Each receipt includes the minimum for every second. The compressed records contain synthetic identities and measured spans.

For a direct recount of the 500-worker case, use the following commands after `make build`.

```sh
folder=docs/results/private-read-500
plan=d684f255cd9405568f4d3d855194afebac3b14057d82e4bd4218303ae2f764cc
gzip -dc "$folder/planned.ndjson.gz" | .local/bin/ensemble capacity recount --trace \
  --corpus "$folder/matrix.ndjson" --plan-id "$plan" -
```

A recount checks supplied records. It cannot prove their origin, independently observe remote execution or recover a missing grade. The original replay used the exact same pinned executable as that run. Rebuilding the current tree may produce a different binary. The original process durations remain historical observations.

## A half-second limit

New policy plans commit to **500 ms** before the first assignment. When real comparisons are more than 500 ms apart the checker ends the previous span at the last comparison and starts another at the next comparison. This also applies across checker pages. A span needs at least two observations to contribute time. The parent checks the claimed separation against the selected engine. The counter trims each span independently and excludes setup, waits across the break, and shutdown. None of the earlier traces have been relabeled. Dropping entire historical spans that exceeded 500 ms, as in the sensitivity analysis above, is more conservative than observing both sides of each gap during a new trial.

An initial attempt on the smaller 262,144,000-case input ended too early for a complete window. The [replacement](results/private-read-half-second-small/receipt.json) kept the same target, opening and duration. Two pools of 250 executed 540 jobs over **719,323,136** cases. The service and a fresh replay agreed on 42,883,792 allows and 676,439,344 denials. All 500 reservations were observed at +3.643 s.

The minimum was **495**, the mean 499.960 and the peak 500. It missed the 500-worker requirement for 1.171115 seconds in total, beginning 5.153 s into the window. Even with the longest admitted gap at 37.064 ms, simultaneous coverage fell short. The second mission completed in 1.540 s including polling. The [archived trace](results/private-read-half-second-small/planned.ndjson.gz) is recounted by `make policy-audit`.

### A minute with half-second evidence

A [fresh run](results/private-read-half-second-reserve/receipt.json) of `make policy-reserve` predeclared a 500 ms maximum gap. It used the same authorization grid, 20 pools of 1,300 slots and 27,000 jobs as the [earlier minute](#a-minute-above-25000). The six simulated owner approvals and all 26,000 reservations were observed within 19.818 s. The observations below come from the [completed work](results/private-read-half-second-reserve/planned.ndjson.gz).

| Clock | Minimum | Mean | Peak | Time below 25,000 |
| --- | ---: | ---: | ---: | ---: |
| 02:56:38.191194 to 02:57:38.191194 UTC on 31 December 2026 | **25,910** | 25,995.729 | 26,000 | 0 s |
| Full 241.470 s | 0 | 23,039.380 | 26,000 | 56.130823 s |

The first pass and a fresh replay matched all **4,607,442,944** cases, including 275,274,480 allows and 4,332,168,464 denials. In the declared minute 26,667 jobs contributed time and 333 did not. The largest observed gap within an admitted span was **163.402 ms**. The sensitivity test discards whole spans above each cutoff, including gaps outside the selected minute.

| Maximum gap | 50 ms | 100 ms | 125 ms | 150 ms | 175 ms | 200 ms | 500 ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Minimum concurrent jobs | 0 | 7,353 | 17,301 | 22,298 | 25,910 | 25,910 | 25,910 |

The second workspace's 1,000 reads had p95 **0.724 → 4.890 ms** (6.753 times baseline). The pause command took 30.071 ms, the assignment was fenced in 7.171 ms and returned in 934.945 ms. **Isolation missed** the 1.2 ratio. Service speed varied across runs on this shared 18-core Apple silicon host. This trial establishes one minute of time-shared tool execution on synthetic data. It measures neither paid model concurrency nor customer latency in production.

### A half hour with half-second evidence

[Trial receipt](results/private-read-half-second-window/receipt.json) · [Assignment intervals](results/private-read-half-second-window/planned.ndjson.gz) · [Permission matrix](results/private-read-half-second-window/matrix.ndjson)

One owner on a single Mac ran `make policy-window-large` with a **500 ms** limit fixed at admission. Twenty pools had 1,400 slots apiece. The first observation at or above 25,000 leases came after 15.702 s. The first full assignment count came after 17.365 s. Lease counts give no execution credit. Each interval comes from actual CEL tool comparisons, with both ends shortened for timing uncertainty. A worker contributes once regardless of the number of cases in its partition.

| Interval on 31 December 2026 | Minimum | Mean | Peak | Time below 25,000 |
| --- | ---: | ---: | ---: | ---: |
| 03:08:50.987055 to 03:38:50.987055 UTC | **27,995** | 27,999.994 | 28,000 | 0 s |
| Full 2,850.568 s including ramp and tail | 0 | 24,683.595 | 28,000 | 378.927279 s |

The checker and an independent replay matched all **48,547,233,792** decisions over 30,000 distinct jobs. The reference has 2,904,450,200 allows and 45,642,783,592 denials. Every pool settled with zero unknowns, expirations and charges. Within the declared interval 28,015 distinct workers contributed time. The other 1,985 workers received no credit in that interval.

The longest gap recorded within a span was 499.821 ms. Discarding an entire span if **any** of its gaps exceeds a lower limit gives these conservative minima. Dropping whole spans loses usable time on either side of the gap. A prospective run at a lower limit would split spans at that limit.

| Maximum gap | 125 ms | 150 ms | 175 ms | 200 ms | 250 ms | 300 ms | 350 ms | 400 ms | 450 ms | 500 ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Minimum concurrent jobs | 0 | 1,176 | 7,620 | 8,653 | 18,049 | 23,364 | 25,089 | 25,215 | 25,283 | 27,995 |

**The shared service missed the isolation target.** The other workspace's 1,000 reads had p95 0.731 ms before launch and 5.455 ms during the opening measurement, 7.467 times baseline. Follow-up p95 readings at 10, 20 and 29 minutes were 5.500, 5.049 and 5.318 ms. Its pause command took 27.921 ms. The assignment was fenced in 6.574 ms and returned in 949.544 ms.

This was a synthetic, time-shared tool workload on Apple Silicon. It tested no paid model calls. The trial used source `de2792e`, Go 1.27.5, a placeholder UI and PostgreSQL 17 in a private checkout. The macOS executable SHA-256 was `3498ff4150f768260b55c4aa0128faae18031a253d7694ba3e4738dac04ff441`. During the planned interval, 60 host samples taken approximately 30 seconds apart showed no increase in swap-outs. Host observations are operator notes. The public recount uses the exported intervals and grades.


### Two-host follow-up

After [a settlement failure](two-hosts.md#first-two-host-half-hour), the [repeat with batched settlement](two-hosts.md#a-complete-half-hour-on-two-hosts) sustained 27,998 to 28,000 workers. Both passes matched all 48,547,233,792 comparisons. All four samples on the separate Linux host passed while all four on the shared Mac exceeded the relative latency limit. The compiled checkers time-shared the primary computer.

## Time spent rechecking the results

The live policy worker offers other jobs a turn after every eight decisions. Tens of thousands of workers can be sharing the machine and their individual progress matters. Offline replay runs a much smaller group at once and gets no activity credit. It now omits those extra scheduling calls. It keeps the original per-case comparison, progress callbacks, clock observations, cancellation and deadline checks. The change applies only to offline policy evaluation. It cannot change a live worker's progress record.

We tested the two paths in one binary using six workers, two jobs each and the same twelve assignments from the 912-step grid. Every job had to return the full count and report progress in order. The order of treatments was reversed in the middle two pairs. The decision rule before the first measurement was at least three wins in four pairs and at least 5% lower median time, repeated with our other heavy workloads stopped.

| Other Ensemble work on the Mac | Live scheduling in replay, seconds | Offline scheduling, seconds | Change in median |
| --- | --- | --- | ---: |
| During a large independent replay | 3.266, 2.777, 2.992, 3.958 | 2.234, 1.731, 1.748, 2.979 | −36.4% |
| With our other heavy workloads stopped | 2.996, 2.815, 2.742, 2.734 | 1.783, 1.886, 1.863, 1.828 | −33.6% |

All eight pairs favored the change. These small samples omit service time, disk reads and final report processing. The first [model-led half hour](two-hosts.md#letting-the-model-choose-shorter-assignments) that passed used the original replay path. Its archived results are unchanged.

```sh
GOMAXPROCS=6 ENSEMBLE_COMPARE_SCHEDULING=yes go test -count=1 -v -timeout 6m \
  -run '^TestReplayScheduling$' ./internal/sandbox
```

## Run a new trial

Use a private development machine with the [local toolchain](../README.md#run-locally). These commands create disposable databases, generate temporary logins and can occupy many CPU cores for an extended time. They never run as part of routine CI. Expect different timings on another host. Inspect the printed directory under `.local`. A completed run can miss its predeclared activity goal.

| Command | Worker slots / jobs | Cases | Target after ramp |
| --- | ---: | ---: | --- |
| `make policy-trial` | 500 / 540 | 719,323,136 | 500 for 60 s after 15 s |
| `make policy-scale` | 5,000 / 5,000 | 2,097,152,000 | 5,000 for 120 s after 35 s |
| `make policy-spread` | 5,000 / 5,400 | 2,097,152,000 | 5,000 for 120 s after 35 s |
| `make policy-capacity` | 25,000 / 27,000 | 4,607,442,944 | 25,000 for 60 s after 120 s |
| `make policy-reserve` | 26,000 / 27,000 | 4,607,442,944 | 25,000 for 60 s after 120 s |
| `make policy-window` | 28,000 / 30,000 | 22,330,474,496 | 25,000 for 1,800 s after 150 s |
| `make policy-window-large` | 28,000 / 30,000 | 48,547,233,792 | 25,000 for 1,800 s after 150 s |

The three largest profiles exercise 50 pools of 500 slots or 20 pools of 1,300 or 1,400. Each has a separate one-thread checker and at most two database connections. The service must propose 100, 1,000, 5,000, 10,000 and 25,000 in order. The larger allocations require one more decision for 26,000 or 28,000. A waiting worker or a slot reservation earns no credit.

Each of those profiles also measures 1,000 authenticated reads of the same delivered peer mission before launch and 1,000 during the declared window. It times a pause request separately, requires a receipt and resumes a different mission belonging to the peer. The peer has two dedicated slots and a one-second demonstration delay so that the stop can catch an assignment. The peer's work never contributes to the target. Read latency includes the local HTTP connection, response and JSON checks. The pause includes the CLI. Require a p95 of at most 100 ms and at most 1.2 times baseline, plus a pause within two seconds. Report a miss independently of the main mission. The half-hour profile repeats those 1,000 reads at minutes 10, 20 and 29. Each batch must meet the same thresholds and finish inside the window. A customer acceptance trial still requires the longer [capacity protocol](design/capacity.md#what-counts), customer controls, independent observation and representative tasks.
