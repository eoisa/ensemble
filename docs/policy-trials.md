# How many workers made progress together?

One owner asked the harness to check [private-thread permissions](policy-checks.md) on an exhaustive grid of time values. This exercise runs the serving API, a PostgreSQL database and dedicated worker processes. Every worker receives a different range of inputs and computes every decision in that range. The expected decisions come from a separately represented table. The checker cannot write to a thread.

Use this test to study scheduling, counting and failure under concurrent work. The product question is small enough to test against the actual database with 4,096 examples. The larger grids are synthetic performance workloads. They do not measure improved onboarding, model intelligence or database authorization throughput.

## What counts

* Each worker must have one distinct assignment, one current lease, a trusted record of completed comparisons and an accepted grade. The [runner](../internal/sandbox/policy.go) timestamps an actual comparison after it has a decision and checks the expected value. A heartbeat or provisional count cannot satisfy the test.
* The [activity ledger](capacity.md) separates progress across gaps longer than one second. It trims the intervals by clock uncertainty and authorization, unions them per worker and counts finishes and starts at every boundary. The minimum checks the entire declared window. A single uncovered millisecond can fail it.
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

## Recount the records

Run `make policy-audit`. The [audit](../scripts/policy_audit.py) checks the source, process identities, approvals, dispositions, partitions, archive hashes and recorded replay. It reconstructs the whole-mission clock from the declared offset and checks both views with the Go recount and a separate [Python interval sweep](../scripts/matrix.py). Each receipt includes the minimum for every second. The compressed records contain synthetic identities and measured spans.

For a direct recount of the 500-worker case, use the following commands after `make build`.

```sh
folder=docs/results/private-read-500
plan=d684f255cd9405568f4d3d855194afebac3b14057d82e4bd4218303ae2f764cc
gzip -dc "$folder/planned.ndjson.gz" | .local/bin/isa capacity recount --trace \
  --corpus "$folder/matrix.ndjson" --plan-id "$plan" -
```

A recount checks supplied records. It cannot prove their origin, independently observe remote execution or recover a missing grade. The original replay used the exact same pinned executable as that run. Rebuilding the current tree may produce a different binary. The original process durations remain historical observations.

## Run a new trial

Use a private development machine with the [local toolchain](../README.md#run-locally). These commands create disposable databases, generate temporary logins and can occupy many CPU cores for an extended time. They never run as part of routine CI. Expect different timings on another host. Inspect the printed directory under `.local`. A completed run can miss its predeclared activity goal.

| Command | Worker slots / jobs | Cases | Target after ramp |
| --- | ---: | ---: | --- |
| `make policy-trial` | 500 / 500 | 262,144,000 | 500 for 60 s after 15 s |
| `make policy-scale` | 5,000 / 5,000 | 2,097,152,000 | 5,000 for 120 s after 35 s |
| `make policy-spread` | 5,000 / 5,400 | 2,097,152,000 | 5,000 for 120 s after 35 s |
| `make policy-capacity` | 25,000 / 27,000 | 4,607,442,944 | 25,000 for 60 s after 120 s |

The last profile is an experiment. Its 50 dedicated processes each have 500 slots, a separate one-thread checker and at most two database connections. The service must propose 100, 1,000, 5,000, 10,000 and 25,000 in order. A waiting worker or a slot reservation earns no credit.

That profile also measures 1,000 authenticated reads of the same delivered peer mission before launch and 1,000 during the declared window. It times a pause request separately, requires a receipt and resumes a different mission belonging to the peer. The peer has two dedicated slots and a one-second demonstration delay so that the stop can catch an assignment. The peer's work never contributes to the target. Read latency includes the local HTTP connection, response and JSON checks. The pause includes the CLI. Require a p95 of at most 100 ms and at most 1.2 times baseline, plus a pause within two seconds. Report a miss independently of the main mission. This is a local comparison and a short window. A customer acceptance trial still requires the longer [capacity protocol](design/capacity.md#what-counts), customer controls, independent observation and representative tasks.
