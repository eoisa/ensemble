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

## Checking the same operation on PostgreSQL 16 and 17

The [first Linux run](https://github.com/eoisa/isa-harness/actions/runs/52732937422) on PostgreSQL 16.16 failed the one-job pause test. The same 72,415 and 72,414 row reads reproduced on a local build of 16.16. The inner queries found the target IDs. In the update, only the workspace prefix of the key became an index condition. PostgreSQL filtered the ID array after reading the rest of the workspace. A join still read 37,400 other expense rows. Individual keyed updates inside one server function reduced the counts to 14 and 13, with one application round trip for the function.

Adding 2,400 accepted tasks on the target mission exposed a further 2,400 reads with a generic plan. [Migration 045](../internal/core/migrations/045_scope_pause.sql) adds a partial index for unfinished tasks, selects running work separately for a pause and checks the full key and state on every update. The database still holds the same transaction and writer lock. The new index adds write cost on task transitions.

Both local PostgreSQL 16.16 and 17.12 runs returned these counts with [the extended fixture](../internal/core/fence_paths_test.go). Each test keeps 35,000 running jobs in the other mission and 2,400 settled expenses and accepted tasks in the target mission.

| Operation | Custom plan | Generic plan | Required state |
| --- | ---: | ---: | --- |
| Pause one with 2,400 waiting in the queue | 15 | 14 | All 2,401 are ready |
| Stop one with one waiting in the queue | 20 | 20 | Both are cancelled |

The test rechecks both missions after every control. The original owner can restart a paused mission. A stop is terminal. Low lookup counts do not establish the response time to freeze all 35,000 at once.

### Dispatch before a statistics refresh

One local run of the raw SQL preflight test on 17.12 read 1,124,752 expense rows to insert 32 dispatch records. That drill bypassed the worker's transaction settings. It exposed a bad plan for the foreign key check without demonstrating that a real dispatch had incurred the same cost.

The [worker](../internal/core/provider_pauses.go) now invokes a caller-rights statement for the two immediate foreign keys. Planner preferences end with the function. The [preflight test](../internal/core/skew_test.go) uses the worker method including account pauses, attempts the identical batch twice, requires the second call to fail as stale, verifies the recorded count and measures the triggers through transaction-local counters. It runs both on a separate connection and inside the preceding burst with changes invisible to the statistics collector. In the latter test on both local versions, 32 starts fetched 32 expenses and 32 exposure records by index with zero sequential reads. The test validates these operations without contacting a model provider.

### Assignment history in a small workspace directory

One run of `make wave` used 350,132 cumulative row reads to insert 35,005 synthetic exposure records. The same fixture had used 35,015. The [growth test](../internal/core/activity_scale_test.go) now starts with an analyzed directory of twelve workspaces and adds a thirteenth. With the old settings, the foreign key on the exposure scanned the workspace directory for each record. PostgreSQL reported 455,490 sequential workspace row reads before the test stopped.

[Admission](../internal/core/admission.go) now applies the same transaction-local preference for key lookups as [settlement](../internal/core/returns.go) before the first assignment writes. Repeating the growth test used 35,494 cumulative row reads after loading exposures, 247,678 after loading all four tables and a further 70,010 for the recount. The original fixture returned to 35,015 reads at the first checkpoint. These are row access counts for a synthetic batch. The test kept the original 350,000-row ceiling.

## Freezing the whole workspace

The one-row update loop in 045 fixed the small pause and [timed out during a 35,000-job freeze](https://github.com/eoisa/isa-harness/actions/runs/52735717726). A local 16.16 run also hit the 15-second statement deadline while updating charges. Each single-row update invoked the statement triggers that maintain account totals, owner attention and task counts.

A development branch switched to a set-based update above 32 targets. A full freeze completed in 9.820 seconds. On the other hand, pausing just 33 jobs beside 35,000 unrelated jobs cost 37,643 row reads. Combining the task ranges in a single union left the generic plan prone to reading the entire workspace. These observations informed the [final query](../internal/core/migrations/046_grouped_pause.sql).

The worker and charge updates now each run once in the same transaction. Each uses an ordered range to lock the exact rows under the workspace writer lock. The [row version's physical location](https://www.postgresql.org/docs/17/ddl-system-columns.html) and table ID are valid only inside that [self-join](https://www.postgresql.org/docs/17/sql-update.html). They never reach the application. The outer update checks the tenant, workspace, mission and eligibility again. A stop also checks the task revision and skips accepted and cancelled jobs. A pause selects only running workers.

The extended [regression test](../internal/core/fence_paths_test.go) checks the first free local call, an additional paid reservation for every other worker, the full previous history, the queue and the unrelated mission. The paid attempts become unknown and keep their full holds. Both local versions gave the same row counts. With one worker a custom pause read one extra row.

| Live attempts | Pause with 2,400 queued | Stop with one queued |
| ---: | ---: | ---: |
| 1 | 12–13 | 14 |
| 32 | 172 | 174 |
| 33 | 177 | 179 |
| 65 | 337 | 339 |

With this query a local PostgreSQL 16.16 run froze all 35,000 synthetic jobs in 7.995 seconds, under the unchanged 15-second statement limit. In two consecutive cohorts of 1,000 reads, the second workspace's p95 rose from 18.248 ms to 28.913 ms during that freeze, a ratio of 1.585. This misses the proposed 20% margin. The machine was also busy with independent checks. This single sample compares small reads during a freeze. The paired storage trials compare small pauses during steady renewals, a different workload. Run `make scale` to repeat the freeze and both groups of reads.

A follow-up [HTTP workload](forum-load.md) tests admission and emergency pause while renewals and forum posts compete for resources. It measures the second customer in shared and separate database clusters. This workload has a different timing boundary from the direct transaction measurements here.

### Stopping while a new workspace grows

A 2,100-worker policy pause on PostgreSQL 17 spent 440 ms updating reservations. The plan materialized all 2,100 held rows and scanned that copy 2,100 times. Counting table visits alone missed this work. Discouraging every nested loop failed the small-mission regression with more than 37,000 row reads. An array of physical locators also allowed a workspace-wide scan.

[Migration 056](../internal/core/migrations/056_stop_joins.sql) changes only the stop function's [materialization preference](https://www.postgresql.org/docs/17/runtime-config-query.html#GUC-ENABLE-MATERIAL). The [function setting](https://www.postgresql.org/docs/16/sql-createfunction.html) ends when control returns to the caller. PostgreSQL may still materialize rows for correctness. The caller must hold the workspace writer lock. The storage and authorization rules are unchanged.

In the next profiled 2,100-worker trial using this setting, the reservations joined by hash. Updating them took 107 ms. Recording the whole pause took 465 ms, compared with 943 ms in the original profile. Both trials included other local workloads. These observations help reproduce the query change and do not estimate customer latency.

[The cold-statistics test](../internal/core/fence_paths_test.go) now also pauses all 35,000 synthetic leases in the same transaction that inserted them. It checks the original small mission remains live. PostgreSQL 16.16 took 7.754 seconds and 17.12 took 7.314 seconds, each with 210,012 table reads under a generic plan. Both used the existing 15-second database statement limit. Run `make scale` to repeat it.

### Ordering a terminal stop

An intermittent PostgreSQL 16.16 custom plan read 2,414 rows to stop a single live assignment with one queued sibling. A trace showed an incremental sort above `task_state_page`. It discarded 2,400 accepted siblings. In the 65-worker case it discarded the same 2,400 neighbors. The existing `enable_sort` preference left [incremental sorts](https://www.postgresql.org/docs/16/runtime-config-query.html#GUC-ENABLE-INCREMENTAL-SORT) available.

[Migration 047](../internal/core/migrations/047_ordered_stop.sql) turns that option off [inside the function](https://www.postgresql.org/docs/16/sql-createfunction.html) to use the full ordering of the narrower index. The test requires the caller's setting to remain on after each command, preserves the original 512-read bound and checks the states of the affected and unaffected work.

After the change, five consecutive PostgreSQL 16 runs on new databases passed, as did a PostgreSQL 17 run. The two plan modes each read 339 rows in every 65-worker stop. The tests keep 2,400 accepted siblings and 35,000 unrelated active tasks in the transaction.

### The admission deadline

The strict `make steady` experiment starts renewals only **after all 35,000 synthetic assignments are issued**. If the first leases reach their 30-second deadline before that point, the run must stop. The engine is intentionally denied the early renewals that a long-running worker would normally send.

* An [interrupted run](results/renewal-io/interrupted.txt) paused with 27,344 assignments held after 38.637 seconds. Of 70 clients, 44 got 500 assignments, 21 got a partial batch and five got none. A lease expired before the barrier. No completed renewal comparison can be claimed. Every billable amount was simulated.
* A [later complete run](results/renewal-io/pause-2.json) admitted all 35,000 in 9.555 seconds. It made 420,000 renewals with scheduled starts over 120 seconds. The longest time from the scheduled start to completion was 0.967 seconds. Freezing the workspace took 2.944 seconds. All 35,000 subsequent renewals were rejected in 0.943 seconds.
* Across 1,200 control cycles per condition, the second workspace's p95 database pause time rose from 1.251 to 1.297 ms, a ratio of 1.037. The full control cycle p95 went from 5.726 to 4.992 ms. Renewal log volume was 226.352 MB. These measurements cover database operations in one cluster. See the [separate HTTP exercise](forum-load.md) for application latency.

The host and software state differed between the attempts. The later pass cannot establish what caused the earlier delay. Both trials earn **zero active-worker credit**. `python3 scripts/check_storage.py` checks the interrupted counts and includes the completed run outside the original four-run comparison.

## Concurrent matrix renewals

The [first half-hour policy test](policy-trials.md#the-first-half-hour-attempt-stopped-during-admission) lost lease renewals in all 20 processes. Every heartbeat waited in the same exclusive workspace queue as a new claim, even when two processes held independent, already admitted jobs.

A check-in or renewal for existing evaluation matrix jobs with zero reservation and no model request may share that workspace lock. A [return after a stop](recall.md#when-26000-workers-stop-together) may also use a shared lock to append confirmations for up to 128 original assignments in ID order. It reads the immutable stop record and leaves the workspace, job and expense records alone. A claim, paid call, settlement, authority change, stop and configuration update still require exclusive access. An attempt must still belong to that executor. The [transaction](../internal/core/store.go) checks the deployment and workspace under a [PostgreSQL key-share lock](https://www.postgresql.org/docs/17/explicit-locking.html#LOCKING-ROWS) so unrelated heartbeat batches can coexist with a progress event incrementing the cursor.

Each heartbeat validates the full input, delegation, permission and live expense record. It [updates clocks](../internal/core/returns.go) by task ID in a stable order. Every pending row must still match its attempt, epoch, previous progress count and an unexpired lease. The update refuses to shorten an existing lease. Any mismatch rolls back the batch. The [progress update](../internal/core/progress.go) locks the mission after the clocks, reloads the committed total and adds only the new checks. A partial checkpoint still gives zero capacity credit.

A large checker pool groups initial permission checks for up to 20 ms, or until a batch of 32 fills. No observation time starts during collection. A paid call continues to use the ordinary collection window. An empty publication queue can be detected under a read-only snapshot. A positive hint always requires a second, exclusive transaction before dispatch. A publication that arrives during a negative check waits for a new poll.

The [tests](../internal/core/parallel_clocks_test.go) hold one transaction open while a second pool renews, check exclusion of a workspace writer, reject an impersonating process, issue a pause, race four independent reporters and replay the same four assignments in reverse order. A duplicate may be stale or may repeat a checkpoint without adding to the total. Run them with a private test database using `make test`.

### When a replacement first reports progress

A [28,000-slot trial](uniform-loss.md#first-reserve-rehearsal-on-1-january-2027) stopped when 32 young grants had no report. A worker now samples the completed page count once at two seconds on a local matrix job with no model request or reservation. If a positive count is available it requests an [early renewal](../internal/execution/renewal.go) through the same bounded queue and transaction. The usual ten-second cadence continues from that request. If no page is available, nothing is written and the first regular renewal stays due at ten seconds. Jobs that finish promptly have no new scheduled write.

These are requested times. Scheduling, batching and database work can delay visibility. The earlier request can add a renewal per job. It creates no certificate of activity or correctness and does not change progress credit. The [operator view](worker-pools.md) reads provisional and graded totals separately. The [recovery test](../internal/execution/matrix_recovery_test.go) checks visibility while withholding a replacement's grade, then checks that the grade removes the provisional work.

## Measuring another customer's read latency

[The comparison](peer-latency.md) pairs two dedicated clusters with the same interruption on a third. It exercises API authentication, current permissions and a complete mission read, including the return of a worker in the other workspace. A large stop's own timing cannot establish whether a second customer stayed responsive.

## Renewals during a burst of new work

The process writer distinguishes the preflight of a new matrix check from the renewal of an active one. Both retain the same shared workspace lock in PostgreSQL. Within ordinary worker turns it alternates between waiting renewals and the other writers, starting with a renewal when both queues become busy. Human controls keep their priority. The two queues are local to a process. They cannot reserve CPU time or make an unresponsive checker safe to continue.

[The writer test](../internal/core/writers_test.go) checks the ordering with a busy queue and a human intervention. [A large Linux trial](linux-capacity.md#larger-runs-and-scheduling) reached all 26,000 reservations before the planned start but lost renewals later. A missed renewal still stops that job without a grade.

## Keeping grades out of the renewal queue

Finishing thousands of checks in a burst can delay lease renewals. Two separate controls address the problem.

* A pool can renew up to 128 **existing free matrix checks** together. It still waits at most 750 ms to collect them. A bounded query follows their parent IDs in this workspace and retrieves the current records. Each worker still needs its own valid grant chain. One stale member rolls the group back. New claims, dispatch permission, receipts and paid calls keep their 32-item maximum.
* A large pool admits at most 64 successful matrix grades per workspace into the ordinary return path. These are two batches of 32 per process. Other customers have separate queues. Workers stop recording execution time before they enter the queue. While waiting, they still renew and listen for revocation. A permit conveys no authority. The ordinary receipt transaction still checks the assignment and commits the grade. Timeouts and the 30-second lease have not changed.

Run `make grade-backlog` with the local toolchain. The [test](../internal/execution/grade_backlog_test.go) holds all submission permits, finishes 96 jobs against 512,000 cases, then waits at least eight seconds and checks each lease advanced. It requires the checker’s recorded intervals to exclude that wait. It then admits the results and verifies the totals. A second run pauses with all permits held. The test requires all 96 returns, no recorded grades and no outstanding liabilities before releasing any permits. This deliberate queue is a correctness test. It does not contribute to any capacity result.

### Distinguish a long check from its wait

On 1 January 2027 the local verification run flagged a possible queue interval. The old test treated any span at least half the hold time as waiting. That can fail for a long, legitimate check and miss a short span shifted into the wait. The original run did not retain the necessary per-job timing to decide which happened.

The revised test times each actual evaluator dispatch on the process clock and samples the database clock once all workers have returned and are queued. It checks every raw duration against that assignment's own dispatch time and compares the credited endpoint, with the ordinary clock guard, to the full-queue reading. Unit controls reject an interval longer than its dispatch, an interval shifted across the boundary and one without any time left after the guard. No production calculation changed.

| Local race-detector run | Hold | Longest raw work span | Old duration warnings | Latest credited end | Queue observed full |
| --- | ---: | ---: | ---: | ---: | ---: |
| One Go scheduling thread | 8.082 s | 7.235 s | 96 of 96 | 9.831 s | 9.886 s |
| Three Go scheduling threads | 8.045 s | 4.087 s | 11 of 96 | 6.098 s | 6.102 s |

Both right-hand columns measure time since mission creation. Both repeats would have failed the old test. Every recorded interval in both passed the two direct checks, and all 96 jobs in each held queue remained leased and settled correctly.

## Settling a full wave of grades

The [failed two-host trial](two-hosts.md#first-two-host-half-hour) lost renewals under a burst of results. To isolate settlement, [TestGradeWave](../internal/execution/grade_wave_test.go) checks the private-thread policy with the actual CEL evaluator. It withholds every grade permit, waits for all jobs to finish checking, then releases the entire group. The test allows no matrix retry. A second read checks the final per-job grades and the timing records against the activity API. Clocks stop before the wait. The experiment earns **zero sustained concurrency credit**.

| Command | Pools × slots | Jobs | Comparisons |
| --- | ---: | ---: | ---: |
| `make settlement` | 4 × 320 | 1,280 | 884,736 |
| `make settlement-wide` | 20 × 320 | 6,400 | 7,077,888 |
| `make settlement-large` | 20 × 1,400 | 28,000 | 16,777,216 |
| `make settlement-sustained` | 20 × 1,400 | 28,000 | 452,984,832 |

Each engine has its own identity, queue, scheduler and two-connection database pool. They run in a single Go process. The test uses a new disposable PostgreSQL database per repetition. The sustained variant changes the amount of checker work per job. It imposes no duration target.

### One job lookup for each accepted grade

Two large runs each issued all 28,000 grades, then retried the lead twice and failed the test at 29,444 settlements instead of 29,442. The 1,442 expected additional settlements come from 721 planning tasks that each split and reduce a group. PostgreSQL canceled the lead's independent recount at its deadline. On the freshly loaded tables `EXPLAIN` estimated one row in each input. A nested loop searched by tenant, workspace and source, then checked the ordinal in a join filter. The inner scan could read the entire source once per grade.

[The proof query](../internal/core/corpus.go) now looks up the complete immutable job key through a [correlated subquery](https://www.postgresql.org/docs/17/queries-table-expressions.html#QUERIES-LATERAL). The ordinal is part of the index condition. The query still requires the correct mission, source, digest, example count and checker, and the lead still checks the tally against its children and the public manifest. Generic and custom plans on the same live fixture read one job per grade and returned in 57–92 ms.

The [cold import test](../internal/core/corpus_test.go) loads 35,000 grades inside a transaction before PostgreSQL can analyze them. A false digest, a changed count and another checker are excluded. One partial result contributes its correct passed count. On PostgreSQL 17.12 each planning mode fetched 34,999 job rows and accepted exactly 34,997 matching proofs. The test fails if the read count exceeds twice the job count or any total changes.

### Writing evidence in groups

One settlement transaction now loads parent records for the whole matrix batch. It still validates each worker's ancestry, issued input, authority and current lease. It also writes qualifying observations in a single ordered insert. A repeated provider receipt still contributes at most one observation. A valid grade with an elapsed interval shorter than its clock uncertainty may have no observation.

The following local measurements used the same proof query and four Go scheduling threads. The individual variant used [the earlier return path](https://github.com/eoisa/isa-harness/blob/dcc7102/internal/core/returns.go) and [observation writes](https://github.com/eoisa/isa-harness/blob/dcc7102/internal/core/activity.go). The order was reversed for the second pair. All four runs used 452,984,832 comparisons. Each settled 28,000 grades in 880 grade statements and reported 29,442 settlements, zero retries, zero remaining leases and no charges.

| In order | Timed jobs | Timing inserts | Release to delivery | Exclusive lock request p95 | Final proof |
| --- | ---: | ---: | ---: | ---: | ---: |
| Grouped | 27,991 | 880 | 11.343 s | 136.700 ms | 63.521 ms |
| Individual | 28,000 | 28,000 | 17.967 s | 211.963 ms | 90.655 ms |
| Individual | 28,000 | 28,000 | 11.745 s | 128.817 ms | 76.471 ms |
| Grouped | 27,970 | 880 | 11.395 s | 140.134 ms | 76.487 ms |

The worker-side observer counts successful SQL statements and rows. Lock request time includes scope setup and the database round trip. It excludes any wait before SQL dispatch. Other local tests, including inference, shared this host. The clearest change is the lower number of writes. Four earlier 1,280-job repetitions per version gave median elapsed times of 1.042 s individual and 1.098 s grouped. There is no general latency guarantee.

The 16.8-million-comparison workload also exposed a separate failure after the proof repair. One individual run settled in 13.855 s. The next lost 64 submissions to deadlines before the proof and blocked at its zero-retry limit. A grouped run completed in 16.077 s. The evidence does not establish that grouping prevents missed renewals under distributed load. Keep the two-host test and the admission, stop and recovery drills as separate gates.
