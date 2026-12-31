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
# Larger optional test on a dedicated host
make settlement-stop-large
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
