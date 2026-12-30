# Losing a process during a measured half hour

**At least eight workers remained active throughout the 1,800-second window under the tool activity rule.** Twelve workers were available across three processes for one owner. Removing one of those processes interrupted four assignments. Their provisional work earned no grades or activity credit, including work before the failure. The [full run](results/resilience/elapsed.ndjson) missed the 25,000-worker objective for every instant.

This was a bounded local computation on a synthetic product, with zero paid API calls. It measured an evaluation workload. How well a team chooses the right solution to an ambiguous brief is a [separate question](comparison.md).

A [larger trial](expansion.md) asks the owner to approve 36 slots during the mission and then removes a process with 12 outstanding jobs.

## One owner, three processes and a separate customer

A lead partitioned an [invitation priority policy](results/resilience/matrix.ndjson) into 12 jobs of 3,087,000 inputs each. Three candidates each have 105 possible wait times and two tiers. Varying the seat count and verification flag gives `(105 × 2)³ × 2 × 2 = 37,044,000` cases. The submitted function sorts the candidates. The protected checker compares tiers, wait times and ties against the other two people. A candidate who arrived last loses a tie.

Each process had its own database login, executor identity and four slots. A fourth process served a different customer. Each job had a 3,600-second limit. Four additional attempts were authorized in the original manifest, so the run's maximum allowance was 57,600 worker-seconds. The API launched with worker execution disabled. The [runner](../scripts/resilience.py) could signal only its own child process.

| Time after launch | Event |
| ---: | --- |
| 0 s | Mission created and plan recorded for eight simultaneous tool workers starting 15 seconds later. |
| 15 s | Window opened. The eight eventual survivors already had measured activity. |
| 100.200 s | The runner killed one process with four outstanding jobs and retired its database login. Across all workers, 1,225,692 provisional cases and zero grades were visible before the interruption. |
| 121.754 s | Four assignments were observed on a new identity, about 21.554 s after interruption. All four stale attempts were recorded as expired. |
| 1,815 s | The planned window ended. |
| 2,788.115 s | The full mission ended with all 37,044,000 checks passing. |

All 12 final job grades came from the surviving processes or the replacement. The 18 settled attempts include opening and closing the lead, 12 successful jobs and the four lost attempts. The original process contributed zero grades. The other customer completed 30 separate onboarding exercises, including one during replacement. Median elapsed time including CLI polling was 0.815 s, p95 was 1.638 s and the longest took 3.392 s. There is no unloaded control for those times.

## Count the work

| Interval | Minimum | Mean | Peak | Below its target |
| --- | ---: | ---: | ---: | ---: |
| [Committed 1,800 s](results/resilience/planned.ndjson), target 8 | 8 | 11.758 | 12 | 0 s |
| [Full 2,788.115 s](results/resilience/elapsed.ndjson), target 25,000 | 0 | 11.505 | 12 | 2,788.115 s |

The planned interval began on 30 December 2026 at 08:58:28.568467 UTC according to PostgreSQL. [The plan and process receipt](results/resilience/receipt.json) record the source digest, assignment identities and replacement attempts. The service binary used [this revision](https://github.com/eoisa/isa-harness/tree/f76f843638b35fea78767af07574d1162172a435) with the recovery experiment scripts. The host was one Apple M5 Max. Other experiments ran during parts of the test.

The [activity rule](capacity.md) requires progress from verified work. It excludes queues, idle slots, the four crashed attempts and gaps over one second. A worker can contribute at most one unit at a time. The longest gap inside a credited span was 964.417 ms, close to the cutoff. The measure establishes observed progress at this resolution. It cannot establish continuous CPU scheduling between observations. The apparatus and recorded clock bounds still depend on the operator.

The Go and Python counters separately recount both ledgers. The Python check moves one survivor's first observation past the opening by one nanosecond and requires the resulting one-nanosecond shortfall to be detected. After aligning the two origins, the workers and spans must be identical. A separate [V8 check](../scripts/verify-queue.mjs) pins the example code and computes expected results by arithmetic ranking. All 37,044,000 cases agreed, with 9,216,900 approvals and 27,827,100 denials.

## Replaying the grades

The first offline WASI replay stopped at job 9 after roughly 90 minutes. Its diagnostic combined interruption, incomplete work and timeouts. That attempt earned no replay credit. A second fresh six-worker replay used the original pinned module, plan and matrix digests. It kept the original six-second page and 3,600-second job limits. After 1 hour, 52 minutes and 47 seconds it matched all 12 grades and all 37,044,000 outcomes. Both runs left the service's original measured window unchanged.

The recorded replay checks grades against issued inputs. It does not independently establish the wall clock or the prior process stop. New runs keep a [progress log](matrices.md#following-an-offline-replay) every 30 seconds and report the last completed page count on failure. Only complete grades are eligible for a match.

## Recheck or repeat

```sh
# Inspect the archived receipt and recount both exports. Run the V8 oracle.
make resilience-audit
# Repeat the controlled loss with a shorter plan and 1,492,992 inputs.
make resilience
# Repeat the full trial and a fresh WASI replay in an isolated database.
make resilience-window
```

The first command requires Go and Node with the [local toolchain](../README.md#run-locally). It does not rerun the original process loss. The two live exercises also require PostgreSQL and use a temporary database and private process logins. Allow several minutes for the short exercise and several hours for the full trial, with substantial CPU use. A fast machine may finish before the planned window, or preemption may open gaps. Keep the resulting shortfall. No worker should wait artificially to extend a measurement.

The [earlier multi-process drill](processes.md) uses 35,000 small jobs and tests a different property. The [original fixed window](matrices.md#a-measured-half-hour) used four workers without induced process loss. Neither the number of input cases nor the number of completed assignments measures simultaneous workers.
