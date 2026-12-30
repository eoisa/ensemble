# When workers start at different times

The [earlier control drill](control-drills.md#thirty-minutes-of-reservations) renewed 35,000 synthetic leases in full batches. That left a question open. Could individual callers get their renewals through if they all started at different times?

In a second drill, the original code hit the 15-second database statement timeout on ten clients during admission. Adding a stable queue across replicas let all clients claim their work in 17.73 seconds. Keeping the original 250 μs collection interval then missed a renewal deadline during the first ten-second period. The failure stopped the run. Both results were on a busy development machine.

## Reproduce the workload

Run `make stagger` for two periods or `make steady` for twelve. Each command creates a new, socket-only PostgreSQL cluster and needs the server utilities on PATH. It does not use a model key. The longer test takes several minutes. Save the full output to retain the measurements.

```sh
mkdir -p .local
make steady > .local/steady.log 2>&1
python3 scripts/stagger.py --log .local/steady.log
```

The [test](../internal/execution/stagger_test.go) uses the normal planner, admission, command and renewal code. A test policy creates one lead and 1,435 subleads in an ordinary mission. Six separate simulated owner decisions allow up to 35,000 leases. Seventy worker clients each claim 500 distinct leaf assignments using a different database session and executor identity. They run in a single test program. Their model and tool work is deliberately absent. **Zero workers receive active credit.**

Each client has a renewal due every 20 ms, staggered across clients. Each assignment renews once per ten seconds. An error, missed ten-second period, repeated assignment, unexpected balance or broken tenant check fails the test. Stopwatches include local scheduling delay and all database waits. After the last period a freeze must revoke existing leases and retain uncertain holds. All 35,000 callers then try to renew at once. Every one must be refused.

The second customer repeatedly resumes a paused local mission, claims its lead, pauses it, tries to renew the old job, inspects the paused state and attempts a forbidden cross-customer read. Twenty warmups precede measurement. Each condition schedules the entire cycle ten times per second. The pause measurement covers the database-backed control command alone. Cycle time includes all of those operations. Scheduling lag measures delay before each cycle starts. There is no browser, network service or provider call in this control path.

## What changed

* Across processes, a [transaction-scoped advisory lock](https://www.postgresql.org/docs/17/functions-admin.html#FUNCTIONS-ADVISORY-LOCKS) gives writers one stable key for the workspace. It uses PostgreSQL's separate two-integer key space. The schema lock still comes first, and the workspace row lock, configuration check and row security still run. A key collision could delay unrelated work. It could not grant access. [Source](../internal/core/store.go)
* In a process configured with at least 32 slots, only heartbeats can wait up to 750 ms for the rest of a group. With 500 active reservations, 32 evenly spaced arrivals take 620 ms from first to last. Filling the group or cancelling a caller ends collection early. New provider requests, ordinary reports and smaller pools retain the 250 μs interval. A later change lets free matrix grades on large pools wait up to 500 ms for batch settlement after the checker has stopped its clock. [Source](../internal/execution/gather.go)
* When a whole group's mission has stopped or all its attempts belong to obsolete generations, the scheduler refuses the group without retrying every heartbeat. A single bad attempt in a live group still permits individual checks. Late receipts always follow the settlement path so a stop cannot erase a bill. [Source](../internal/core/returns.go)

A virtual-clock test feeds 500 evenly spaced calls through the collector and requires exactly 16 groups. The database test measures the actual caller deadlines independently. The [scheduler still uses 30-second leases](../internal/core/scheduler.go). No timeout or charge ceiling was raised.

## Measured result on one machine

The original run below used deadlines stored inside each assignment. A [follow-up experiment](lease-storage.md) kept the load the same and changed where the deadlines are stored.

The [archived run](results/staggered.json) used PostgreSQL 17 on one Apple M5 Max. The test process had `GOMAXPROCS=3`. A separate local evaluation was also in progress. The scheduler admitted all assignments in 14.526 s. All 420,000 individual heartbeat calls completed before the next period. The longest delay from a scheduled start to a successful renewal was 2.612 s. A freeze took 2.386 s to commit. The next 35,000 calls all received a refusal in 0.985 s, with no individual retries. The two measurements have separate start times.

Each condition below contains 1,200 cycles. Times are nearest-rank percentiles. The baseline ran first on the same workspace, with the same observer and a different database session from every worker client.

| Second customer | Baseline p95 | With renewals p95 | Baseline p99 | With renewals p99 |
| --- | ---: | ---: | ---: | ---: |
| Pause | 3.624 ms | 4.667 ms | 6.130 ms | 32.287 ms |
| Complete cycle | 11.913 ms | 15.400 ms | 27.287 ms | 136.471 ms |
| Delay before starting the cycle | 2.069 ms | 0.753 ms | 3.028 ms | 110.317 ms |

**The relative latency objective was missed.** The pause p95 grew by 28.8%, over the [proposed 20% margin](design/capacity.md#what-a-capacity-test-report-must-include). The worst pause took 127.333 ms with renewals. Two adjacent ten-second periods accounted for much of the tail. This experiment cannot distinguish database contention, growing history, scheduling and outside machine load. No production service level was tested.

Run `python3 scripts/stagger.py` to check the archived sample counts, timings, deadlines and rejections and recompute the table. The code checks internal consistency. It cannot authenticate the original operator, measure an unobserved interruption or turn a synthetic heartbeat into a verified worker interval.

The [HTTP comparison](forum-load.md) keeps the 70 clients and scheduled pause cycles. It adds early heartbeats, forum bursts and an isolated second cluster for one of the conditions. Its pause timings include the API and loopback HTTP overhead.
