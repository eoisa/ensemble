# Account for simultaneous checker failures

A large evaluation can spend most of its time doing independent work and still fail at the end. In the [larger clock experiment](two-hosts.md#what-happened-on-the-larger-grid), 20 worker pools reached their job deadlines at nearly the same time. They logged 27,693 turn timeouts during settlement. Each failed job had tried to acquire the workspace write lock to report its own result.

## What changes

The [worker](../internal/execution/matrix_stops.go) coordinates **terminal failures of already authorized local matrix jobs** within a single engine, workspace, mission and generation. The first job immediately submits the ordinary bounded write. Concurrent followers wait for that write to finish, then submit proofs of return through the existing [recall path](recall.md).

* A worker can skip settlement only if the database confirms its own attempt, original inputs, executor and matching committed recall. The first worker's return value alone proves nothing about its siblings.
* On a rollback, mismatch or missing proof the follower still submits its own result. No agent can turn a reported failure into a grade.
* There is no cache of stopped missions. Each in-flight group is removed when its writer finishes. Another workspace or a later generation can proceed independently.
* Provider calls, any reservation or usage, retries, grades, other tools and unapproved calls stay on their own paths. This change does not make an invalid delivery eligible for release.

## How to reproduce

```sh
make db
make settlement-stop
# Delay a stop for 11 seconds, then force a statement cancellation in another run
make settlement-stop-held
make settlement-stop-cancel
# Larger optional test on a dedicated host
make settlement-stop-large
make settlement-stop-held-large
```

The [test](../internal/execution/grade_wave_test.go) uses the ordinary partitioner, scale decisions, lease checks, dispatch gate, PostgreSQL settlement and recall. It holds each authorized checker at a barrier and injects a permanent failure into every assignment at once. The leader, four or twenty independently connected pools, and their workers share one test process. No real evaluation runs inside the barrier. This is a stress test of failure handling. It earns no concurrency or product credit.

Expect one blocking failure, a matching receipt for every other worker, zero live leases, no provisional counts, no uncertainty, no grade, no charge and no retry. The test stops waiting after 45 seconds. The measurement starts with the database transaction that records the stop and ends at the last confirmed return. It excludes ramp, observation polling and any earlier failed writes. Exclusive lock counts cover worker-side statements observed from the release of the barrier until the final confirmation. They can include other controller work.

## Four pools of 320 assignments

On 31 December 2026 both variants started from [1703dd5](https://github.com/eoisa/isa-harness/tree/1703dd5). The original received only the new test file and the two command entry points. The candidate added the worker change. Both ran with PostgreSQL 17 and `GOMAXPROCS=3` on the same Apple silicon Mac. Other work, including a separate local model trial, continued on that host. We alternated order within pairs. Each launch used a new database.

| Order in pair | Original, ms | Candidate, ms |
| --- | ---: | ---: |
| Original first | 4,600.840 | 385.975 |
| Candidate first | 3,343.419 | 276.578 |
| Candidate first | 3,447.429 | 250.172 |
| Original first | 3,465.767 | 256.246 |
| **Median** | **3,456.598** | **266.412** |

All eight trials confirmed all 1,279 other returns. Each original trial recorded 1,288 exclusive lock requests and each candidate recorded 16. The median time was 92.3% lower in this sample. Earlier development runs also confirmed all returns, taking 3,497.639 ms with the older worker and 356.673 ms with the new one. These results leave open how a distributed deployment behaves when separate hosts lose their leases at different times.

## Twenty pools of 1,400 assignments

The larger test used the same two revisions on the same host with `GOMAXPROCS=6`. The 28,000 authorized jobs failed together. Here are all four attempts in order. With the new worker, one blocking result and all 27,999 other returns reached the database in both trials. The original implementation missed the cutoff twice.

| Worker | Confirmed out of 27,999 | Stop to last confirmation | Exclusive lock requests | Logged turn errors |
| --- | ---: | ---: | ---: | ---: |
| Original | 3,506 | Incomplete | Unavailable | 24,493 |
| Candidate | 27,999 | 9.819266 s | 90 | 0 |
| Candidate | 27,999 | 5.801654 s | 62 | 0 |
| Original | 4,382 | Incomplete | Unavailable | 23,617 |

For the two incomplete attempts, the test sampled the count 45.013 and 45.036 seconds after releasing the barrier. That clock starts before the first database stop. The original attempts never produced a final stop-to-return duration or lock count, so a speedup ratio would be misleading. The two complete attempts passed the no-grade, no-retry, no-lease, zero-charge and uncertainty checks. This covers a simultaneous failure in one installation. It does not establish a general upper bound on cancellation time or prove capacity for productive work.

## When another writer holds the workspace

After the [interrupted policy trial](policy-loss.md), the first question was whether a late stop could lose receipts on its own. In that run one workspace writer was executing the fence while other processes waited. The process records cannot establish a single cause. The following controlled exercise reproduces one failure in isolation.

The test takes the real workspace write lock, opens the barrier with all checkers authorized, makes a read halfway through the hold and releases the transaction. Every checker reports a permanent failure. One worker should block the mission, with a receipt for **every** other authorized attempt. We allow 45 seconds from release of the barrier, including the deliberate delay. The lock limit for the delayed exercise is eight successful exclusive acquisitions per engine plus 32 overall. This regression threshold allows for concurrent scheduler polling. It is not a service guarantee.

The previous worker allowed 10 seconds for a write. After one timeout per pool the other workers needed their own transactions, and the original writers had already left without confirming their returns. Raising just the accounting window helped until a statement ran for 15 seconds. PostgreSQL then [canceled that statement](https://www.postgresql.org/docs/17/runtime-config-client.html#GUC-STATEMENT-TIMEOUT) and the original four receipts were again missing.

The [revised path](../internal/execution/matrix_stops.go) has a single 30-second budget for recording each eligible terminal failure, the same allowance used for a confirmation. It permits one more database write on a direct [query cancellation, SQLSTATE 57014](https://www.postgresql.org/docs/17/errcodes-appendix.html). This code can also signal a manual query cancellation. Stopping a mission still requires an authorized control action. A repeated write rechecks the input, generation, lease and expense in a fresh transaction. It cannot restart a checker, renew a lease, change a grade or extend the reporting deadline. Other database errors are returned. The existing per-worker proof requirement still applies when a sibling has already committed the stop.

### Four pools, delayed writer

Results on 1 January 2027 used [8f4ca19](https://github.com/eoisa/isa-harness/tree/8f4ca19) with the test changes, then the indicated worker changes. Each run used a fresh database on the same Mac with PostgreSQL 17 and three Go execution threads. Other local work continued. Elapsed time is from the barrier to the observer seeing every return. Lock counts exclude failed requests and include background work.

| Worker | Hold | Confirmed of 1,279 | Elapsed | Exclusive locks | Canceled writes |
| --- | ---: | ---: | ---: | ---: | ---: |
| Previous | 11 s | 1,275 | Incomplete at 45.060 s | 1,374 | 4 |
| Longer accounting window only | 11 s | 1,279 | 11.509 s | 16 | 0 |
| Longer accounting window only | 16 s | 1,275 | Incomplete at 45.011 s | 1,226 | 4 |
| Revised | 16 s | 1,279 | 16.377 s | 16 | 4 |
| Revised | 11 s | 1,279 | 11.303 s | 16 | 0 |
| Revised | None | 1,279 | 0.486 s | 16 | 0 |
| Revised | 16 s | 1,279 | 17.027 s | 16 | 4 |

In the first row the application timeout ended the writes. In the 16-second rows the database canceled four statements. The successful cases had one blocking failure, zero grades, zero held or spent funds and zero task retries. The separate interval from the database stop record to the last receipt can begin after an earlier rollback. Use the barrier time above to include the full interruption.

### Twenty pools, delayed writer

With six Go execution threads and 28,000 authorized jobs, the observer saw one blocking result and **27,999 of 27,999** other returns in **22.912 seconds**, including an 11.246-second hold. The database spent 9.612 seconds in the single fence statement. Nineteen exclusive lock requests failed after about 15 seconds and 75 succeeded. The trace also recorded two unsuccessful transaction statements. All required returns were durable. The test found no accepted results, live leases, grades, retry use, unresolved effects or charges.

This is a failure accounting drill in one process. It cannot recover work that missed its deadline, prove why a particular worker was late or certify a half hour of activity through a process failure. The [interrupted run](policy-loss.md) still receives no capacity credit.
