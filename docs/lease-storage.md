# Keeping 35,000 deadlines current

One goal can split into thousands of assignments. While a worker is busy, the scheduler extends its 30-second lease every ten seconds. An assignment can contain instructions, permissions, dependencies and history. Rewriting all of that every ten seconds made renewal expensive.

The [staggered drill](staggered-renewals.md) supplies 35,000 synthetic assignments to 70 independent engine clients for one owner. It charges **zero** active worker credit. One other customer issues a control sequence ten times per second, including pausing its own mission, rejecting its old lease and attempting a forbidden read. There are 20 warmups and 1,200 cycles in each condition. All run on one database.

## What moved

* [Migration 042](../internal/core/migrations/042_live_leases.sql) adds a short row for each running task. A trigger inserts the deadline on assignment and removes it when work leaves the running state. The original task document keeps the terms at issuance. The current deadline and provisional count come from `isa.live_tasks`, a [caller-rights view](https://www.postgresql.org/docs/17/sql-createview.html) over the two tables. Both tables enforce workspace and process boundaries. Follow the [upgrade procedure](connected.md#change-an-existing-deployment) before using this version.
* The [heartbeat transaction](../internal/core/returns.go) still checks authorization, source access, generation, ancestry, assignment, inputs and billing. It pipelines at most 32 keyed updates under the same lock. Every update must match a live, unexpired attempt. One missing match rolls the group back. The normal retry path can then evaluate each caller separately.
* A missing or mismatched clock confers no authority. The [lease tests](../internal/core/leases_test.go) cover that failure, transaction rollback, pause, cross-tenant access and expiry at the exact renewed deadline. Treat clock corruption as an incident. Freeze the affected workspace and reconcile its holds before recovery. The scheduler cannot infer a missing deadline.
* Provisional evaluator counts are still observations. An interrupted attempt contributes no grade or verified interval. The completed check and final ledger entry decide what counts.

## Comparing the two representations

The order was **A1, B1, B2, A2**, with a fresh socket-only cluster each time. A uses the [prior implementation](https://github.com/eoisa/isa-harness/tree/74be860d02ee4017b27d08c1b1287ac9bc78f227) with the same measurement code as B. B uses the first version with separate lease rows. Each measurement used PostgreSQL 17 on one Apple M5 Max, `GOMAXPROCS=3` in the test process and the same continuous local evaluation replay in a separate process.

The [meter](../internal/execution/stagger_test.go) samples PostgreSQL's [write-ahead log insertion position and total relation size](https://www.postgresql.org/docs/17/functions-admin.html) through a separate connection. Differences in log position are **cluster-wide** and include the second customer and background work. They do not measure physical device writes. Storage sizes include the indexes on tasks and clocks. Sizes use decimal MB. The counters for requested and timed checkpoints are included in each file.

The quiet interval starts after warmups. Admission includes connecting 70 more clients, assigning 35,000 jobs through ordinary claims and verifying their identities. Renewal includes 420,000 individual calls scheduled over 120 seconds and ends after the last response. Freeze includes a final read of the held budget and the freeze transaction. The refusal phase attempts all 35,000 heartbeats again. The reported elapsed freeze time measures only the command.

| Raw samples | Admission WAL | Renewal WAL | Freeze WAL | Whole trial WAL | Task + clock space before → after renewal |
| --- | ---: | ---: | ---: | ---: | ---: |
| [A1](results/renewal-io/a1.json) | 231.375 | 1,011.970 | 164.348 | 1,430.186 | 127.074 → 265.200 |
| [B1](results/renewal-io/b1.json) | 240.264 | 223.352 | 223.449 | 711.532 | 139.403 → 152.551 |
| [B2](results/renewal-io/b2.json) | 240.362 | 223.555 | 223.318 | 711.735 | 139.354 → 153.051 |
| [A2](results/renewal-io/a2.json) | 231.191 | 1,012.584 | 164.683 | 1,430.970 | 127.123 → 264.839 |

Compared with the mean of the two A runs, the mean of the two B runs used **77.93% less log space during renewal**, 50.26% less across the trial and 90.27% less additional table and index space during renewal. Admission took 16.65% longer and the freeze command took 19.24% longer. The trials used fresh clusters. They do not measure storage reuse in a steady deployment.

| Run | Admission | Slowest renewal from due time | Freeze | Other customer's quiet → busy pause p95 | Busy / quiet |
| --- | ---: | ---: | ---: | ---: | ---: |
| A1 | 9.307 s | 1.049 s | 2.291 s | 1.815 → 2.069 ms | 1.140 |
| B1 | 10.942 s | 0.871 s | 2.728 s | 1.746 → 4.632 ms | 2.653 |
| B2 | 11.023 s | 0.884 s | 2.863 s | 1.734 → 4.713 ms | 2.718 |
| A2 | 9.523 s | 0.899 s | 2.397 s | 1.835 → 2.030 ms | 1.106 |

**Both separate-table runs missed the proposed 20% margin for the other customer's pause.** All 1,680,000 individual heartbeats succeeded and 140,000 calls after the four freezes were rejected. Both facts matter to a shared service. A lower log volume alone does not establish improved tenant isolation. The quiet condition always ran first and each cycle added history. The tests cannot separate time trends within a run from contention.

## Reproduce the comparison

```sh
python3 scripts/check_storage.py
# With complete Git history and the same developer tools as make steady
scripts/repeat-storage
```

The first command audits the archived samples with no database. The second reconstructs the two source trees under `.local/`, runs the database trials and checks the new logs. Allow about 18 minutes on a similar host. The audit requires both conditions in every run, positive durations, all deadline checks, every post-freeze rejection, storage samples in order, the expected schema in each run and distinct measurement windows. Keep failed logs, including early exits. Raw samples are sufficient to recalculate the summaries. They cannot establish operator identity or prove an unmeasured service level.

## Development failures and controls

The first separate-table prototype missed its deadline while running the long drill. With statistics describing a tiny workspace, fetching 32 clocks visited 1,120,000 rows. A single set-based update visited 35,000. The corrected [skew drill](../internal/core/lease_paths_test.go) inserts 35,000 leases into an uncommitted transaction after analyzing a small workspace. It forces custom and generic plans and checks transaction-local row reads. Both plans read 32 rows for retrieval, 32 for updates and 16 for eight expirations in the local retest. Run `make scale` to repeat this check.

The [earlier control test](results/staggered.json) is retained separately. The repeated trials here exercise a smaller scope than the [capacity acceptance test](design/capacity.md#what-a-capacity-test-report-must-include). Real model or tool work, dispatch and settlement at scale, worker failure, network hops, managed storage and production tenant boundaries need their own evidence.

## Pausing one mission after a burst

The first follow-up narrowed the task lookup and selected outstanding reservation IDs from a partial index. An [archived trial](results/renewal-io/pause-1.json) with that intermediate version succeeded on all 420,000 renewals and 35,000 denials. It still missed the pause objective. The other customer's p95 changed from 2.897 to 5.189 ms. This result is reported separately from the four-run comparison.

The [pause regression](../internal/core/fence_paths_test.go) uses a harder case than the original two-customer test. A single workspace has a one-job mission with 2,400 previous settlements, plus another mission with 35,000 running jobs. Statistics describe only the first two tasks and a single reservation. The large set exists only within an uncommitted transaction. Inside a savepoint the test pauses the one-job mission, counts table reads and checks the other mission's totals for deadlines and reservations. The two query planning modes run independently. All synthetic assignments are rolled back.

Three observations guided the change.

1. With the previous code a custom plan read 72,413 rows across the application tables to pause the small job. Narrowing the task query reduced this to 37,412. A partial index alone still allowed the planner to read the entire workspace's billing history.
2. Ordering the reservation lookup and updating only the matching IDs brought the fresh-database counts to 13 and 12. When the [lease drill](../internal/core/lease_paths_test.go) ran first, its rolled-back rows changed planner costs. The generic plan then read 70,013 rows. Tracing that case showed a bitmap scan of the expiry index for one task ID and a bitmap scan of the task primary key for a mission. Each discarded at least 35,000 rows. A separate diagnostic with statement tracing and competing machine load failed in admission before the renewal phase. It earns no completed-trial credit. Its early leases were no longer available. There is no evidence isolating the reason for the slowdown.
3. [Migration 043](../internal/core/migrations/043_fence_work.sql) restricts the expiry index to queries that identify a mission. A caller-rights function selects task and expense IDs in index order for that mission. It rechecks eligibility at update and leaves uncertain bills reserved. Local planner preferences end with the function. A repeated back-to-back test read 14 and 13 rows in the two modes. A [populated upgrade test](../internal/core/attention_upgrade_test.go) reuses the same task and mission IDs in separate customers and checks both after an attempted cross-customer stop.

Run `make scale` with the tests in order. The read bound uses transaction-local heap tuples fetched or scanned. It excludes index entries, page visits and planning time. An improvement here needs independent confirmation on latency. The original freeze transaction, generation checks, immutable task IDs and both row security policies still apply.

## Keeping a small page small

Running the lease and pause drills before the activity and history drills exposed another failure. PostgreSQL sometimes picked a plan based on a mostly empty table and reused it during a burst. Here are local counts from that order of tests. These are heap rows across the application tables, including the page marker, any lookahead row and the associated receipts or clocks.

| Operation | Requested | Before | With scoped preferences |
| --- | ---: | ---: | ---: |
| Activity assignments | 65 | 35,065 | 130 |
| Mission history after an ID | 16 | 70,087 | 36 |
| Tasks well into a mission | 64 | 2,310,330 | 132 |
| Charges well into a mission | 64 | 35,069 | 66 |

The [page reader](../internal/core/pages.go) asks the planner for an ordered index range and restores all three previous settings even on early return. The [connection test](../internal/core/page_settings_test.go) checks the eight combinations, nested reads and a missing marker. A full export still reads the whole authorized range.

A separate [prepared statement test](../internal/core/skew_test.go) measures **database page visits**, including repeat buffer hits. It prepares a lookup with one customer and executes it after changing customers. A single worker still took 1,278 visits after the page changes alone. [Migration 044](../internal/core/migrations/044_task_clock.sql) gives each live deadline lookup its own caller-rights query with the full tenant, workspace and task key. The attempt, epoch and mission must match. In a repeat run the single lookup took eight visits and the 32-worker batch took 512. The service checks that the view and all three lease functions still run with caller rights. Test an upgrade with reused customer-local IDs via `make scale` and check rejection of unsafe permission changes via `make isolation`.
