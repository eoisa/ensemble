# What happened after Stop?

Open the mission and select **Stop receipt**. The first number tells you when the service recorded the stop in its database. The second tells you how many workers returned. Check the current charges and GitHub actions separately before deciding whether to resume.

* **Pause** closes admission and invalidates outstanding grants. A resume gives workers fresh attempts within the remaining time, cost and retry allowances. The old measurement window is invalid.
* **Stop** also cancels queued work. The mission cannot resume. Outside services may still finish a request they already received.
* A **return** means the local adapter exited or its dispatch gate rejected the attempt. A worker that died or lost its database access can stay unconfirmed indefinitely. A lease timeout, zero balance or second stop cannot clear that warning.
* An **unknown charge** retains the reservation. A valid late bill can settle it once. An administrator can [accept the reserved maximum](#review-unresolved-calls-together) after review. Neither action authorizes a result. GitHub calls have a separate read-back process.

The owner, workspace administrators and security reviewers can inspect the records. The same access rules apply to a linked terminal. A rejected or unavailable refresh removes the previous status from the receipt view. No new model call is made.

![A phone showing six of six worker returns, 32 milliseconds to admission closure and 241 milliseconds to the last return](screenshots/recall.png)

The screenshot comes from a separate demo run. Its eight jobs shared an eight-slot process with two other workspaces. The scheduler reserved a slot for each peer. Only six assignments were active leases at pause. The two queued jobs needed no retry. All 186,624 cases passed after resume.

## Inspect the record

```sh
ensemble recall MISSION_ID
ensemble recall MISSION_ID GENERATION
ensemble recall MISSION_ID GENERATION NEXT
ensemble recall MISSION_ID GENERATION --all
```

Use the generation returned by this command, which identifies the closure. `previous` links to an earlier one. `work.items` contains at most 64 attempts. To read further, supply the marker in `work.next` with that same generation. The HTTP equivalent is `GET /v1/missions/{id}/recall?generation=2&after=ATTEMPT_ID`. Omit both parameters for the latest record.

Once `returned` equals `assigned`, choose **Download receipt** in the browser or use `--all` in the terminal. It assembles the attempts and validates every page before emitting one JSON receipt. The service checks current authorization on every read. A missing return, expired login, changed summary, repeated assignment or incomplete page stops the export. Wait for returns or reconciliation and retry the same generation. A complete export can still show unresolved external charges and actions. Check `earlierMissing` too.

The export API uses `GET /v1/missions/{id}/recall?generation=2&export=returns` with an optional `after` marker and up to 1,024 entries per page. A conflict response means the return list is still open. Keep the generation and export mode fixed across pages. Save a receipt in a private location. It contains worker attempt IDs and timing.

| Field | What it measures |
| --- | --- |
| `startedAt` | Database transaction start. Connection acquisition and network travel precede it. |
| `lockedAt` | Database clock after the writer acquired the workspace lock and checked access. |
| `fencedAt` | Database clock after the work was invalidated inside the transaction. Commit follows. A rejected or rolled-back command creates no receipt. |
| `assigned` | Number of live leases captured just before invalidation. Some may never have reached a model or tool. |
| `returned` and `lastReturn` | First confirmed return of each captured attempt and the latest of those times. This includes observation and database latency. |
| `earlierMissing` | Outstanding confirmations from earlier stops on this mission. |
| `lastResolution` and `maximum` | Most recent late charge resolution and number settled at the maximum by an operator for this stop. |
| `unknownBills`, `atRisk` and `unknownEffects` | Currently unresolved charges, held microdollars and unknown GitHub actions across the mission, even when viewing an earlier stop. |

The service uses a single database clock. Clock adjustments can invalidate elapsed times. If you need end-to-end control latency, also measure the client request through the successful response. A remote cancellation time requires separate evidence from that provider.

## Review unresolved calls together

An interrupted provider call can leave a reservation behind. A confirmed original response may still settle it for the actual cost. Wait for reasonable outstanding responses and check the provider's account records. If the cost remains unknown, an administrator can account for the full maximum. This decision is permanent, even if a lower bill arrives later.

1. In the mission, open **Review holds**. With at least two unresolved calls, choose **Review unresolved calls together**. Use individual reconciliation when the calls require different decisions.
2. Check the maximum, resulting mission spend and amounts grouped by route, account fingerprint and original revision. Expand the attempts to review IDs, times and individual amounts. A page contains up to 1,024 calls in descending reservation time, then descending ID. The next group always requires a fresh review.
3. Enter a reason in the private audit log. Keep credentials, personal information and invoice content out of the note. Type the exact USD maximum without a dollar sign or grouping, using up to six decimal places. Confirm only if the whole group should consume its maximum.
4. Check the mission and workspace totals and the stop receipt. Confirmation moves the exact amount from held to spent. It sends no money, increases neither budget, creates no new spending authority and does not resume a mission. A billing decision cannot be counted as a returned worker or a confirmed GitHub effect.

The review and approval routes require a workspace administrator using a browser session. They use the existing authentication, freshness and retry protections. Service credentials and terminal grants cannot approve a group. Review a single remaining charge with the individual action.

| Request | Contract |
| --- | --- |
| `GET /v1/missions/{id}/expense-review` | Returns revision, generation, group count, maximum in integer microdollars, digest, entries and whether more remain. A missing or mismatched assignment record prevents a group decision. |
| `POST /v1/missions/{id}/expense-review` | Supply the exact `revision`, `generation`, `count`, `maximum` and `digest`, plus `acceptMaximum: true` and a `reason` up to 240 characters. Use a unique `Idempotency-Key`. A response lost in transit can be retried with the identical key and body. |

The server recomputes the selected attempts, authority and amounts inside the workspace transaction. A preview is scoped to the logged-in administrator, workspace, mission, current state, revision, generation and spend. A changed record or a stale digest causes a conflict. Reload the ledger and inspect the new total. Two administrators cannot account for the same reservation twice. Individual receipts use `Maximum` followed by the digest as a reference. The `expense.group_reconciled` event records the same digest, count and maximum. The linked `expense.review_note` follows the private event projection.

Run `make expense-drill` against the checkout's disposable database. It creates 35,000 synthetic unpaid reservations, pauses them, then simulates 35 separate group decisions. It checks both budgets and the remaining work after each decision, and distinguishes recorded maximums from actual worker returns. It makes no provider requests. It estimates neither the time a person needs for review nor the real invoice.

Two fresh local runs on 31 December 2026 reconciled all 35,000 holds at seven microdollars each, with no change to the total of spent and reserved funds. Each run covered 34 groups of 1,024 and a final group of 184. Neither recorded a worker return. The largest serialized preview was 153,694 bytes. The timings include the Go transaction and local PostgreSQL calls, alongside a separate policy replay on the same laptop. They exclude the network path to the browser and the time a person needs to read and confirm a group.

| Local run | Median preview | Slowest preview | Median confirmation | Slowest confirmation |
| --- | ---: | ---: | ---: | ---: |
| 1 | 19.34 ms | 25.75 ms | 86.14 ms | 112.86 ms |
| 2 | 11.61 ms | 19.77 ms | 73.36 ms | 76.85 ms |

An earlier version took up to 2.32 seconds to preview. The final query looks up each assignment by its unique workspace and attempt ID, then checks the mission, task and route. An intermediate version still took up to 2.43 seconds to update the group. The final update uses one membership check against the reviewed IDs and rolls back unless the exact number of outstanding rows changed. Fresh database statistics, concurrent work and record size can all change these observations.

## How the evidence survives a restart

[Migration 052](../internal/core/migrations/052_recalls.sql) adds workspace and pool restrictions to all three tables. The controller snapshots the live attempt IDs into sorted pages under the same writer lock as the stop. Each page contains at most 64 IDs. An unused slot costs no receipt row. Existing missions acquire a history only on their next stop. No return history is inferred for older actions.

The [worker return path](../internal/core/recall.go) verifies the original input digest, process and pool. PostgreSQL independently checks the authenticated pool against the original dispatch record before accepting a return or worker charge resolution. It checks exact membership inside the appropriate page before recording the first return. Replaying a receipt preserves its time. Late charges and local acknowledgments have separate timestamps. A replacement attempt on the same task has a new identity. A worker cannot supply a neighboring attempt as its own or use a late result to advance the mission.

## Interrupt calls while a stop is being recorded

A large stop can spend seconds closing individual leases. Once the service has the writer lock and has authorized a human pause, stop or workspace freeze, it attempts to signal the matching local adapters immediately. This is a cancellation hint. Only a **committed** decision changes authority. Until commit, another reader can still see the previous state. Dispatch, renewal, charging and publication follow the ordinary authorization checks throughout.

* The transaction tries two [transaction-scoped advisory locks](https://www.postgresql.org/docs/17/functions-admin.html#FUNCTIONS-ADVISORY-LOCKS). One signals a stop in this workspace. The other identifies the mission or the whole workspace. Both operations are nonblocking. A busy reader cannot delay the actual stop. When the transaction ends, the hints disappear.
* The [worker watcher](../internal/execution/revocations.go) checks the committed state every 750 ms. It tries one shared guard for up to 512 watches. Only a busy guard triggers a [lock table](https://www.postgresql.org/docs/17/view-pg-locks.html) lookup. The query compares only matching keys in the same database. A missing privilege for this optional lookup at startup leaves committed-state polling enabled. No wider database role is required.
* A poll can miss the signal because of timing, contention, a stalled worker or a lost connection. No authorization depends on observing it. A collision or rollback may interrupt a local call unnecessarily. A disconnected provider may still bill. A missing response opens its own accounting hold even if the human command rolls back.
* `make test` checks that an authorized pause can interrupt a request to a local HTTPS server **before commit**, a denied pause sends no hint, a stalled watcher cannot delay a pause, and a rollback creates no human receipt. In the rollback test the live worker returns while the bill remains unknown. The resulting stop names `ensemble-system`. The client never retries the request.
* `make wave` also staggers 70 independent reads across one poll period through a shared database pool. It reports misses, time from command start to each observed hint or durable stop, and how many reads finished before the freeze returned. These timings describe local control visibility. They cannot establish remote cancellation or worker execution.

### Local timing under load

All these runs used **synthetic** reservations. The watchers were separate reads through a shared database pool. Neither the reservations nor the watchers count toward the active worker goal.

| Trial | Signal observations before freeze returned | Last observation | Freeze round trip |
| --- | ---: | ---: | ---: |
| Initial implementation | 70 of 70 | 751 ms | 3.851 s |
| Nonblocking guard | 70 of 70 | 752 ms | 4.551 s |
| Final rerun | 70 of 70 | 751 ms | 3.998 s |

The second run also exceeded a separate storage read bound in the [receipt test](lease-storage.md). The insertion path now uses indexed lookups. Two more runs on the shared machine failed before reaching the freeze.

* With low scheduling priority during a separate replay, a third renewal sweep took 20.955 seconds after two sweeps of 7.443 and 11.251 seconds. Some leases had already expired. Renewal was denied.
* With ordinary priority under heavy CPU contention, the first and last starts were 68.922 seconds apart. The audit showed 35,008 starts for 30,760 distinct assignments and 4,248 expirations. The fixture waited for the entire cohort before renewing. Expired work was eligible again. The results buffer filled because the last request could ask for eight excess assignments and the test timed out. The fixture now bounds the last request and explicitly tests an excess of ready work. A repeated assignment still fails the test.

On the final rerun, 35,000 distinct starts took 14.214 seconds. Four renewal sweeps took 6.798, 10.390, 8.908 and 8.003 seconds. All 70 watchers saw the signal on their first poll. The 95th percentile was 720 ms. All 35,000 synthetic returns were recorded 6.073 seconds from transaction start. The adjacent customer's pause took 7.726 ms. These are individual samples from one laptop with variable load. The [staggered drill](staggered-renewals.md) exercises the runtime's recurring renewal schedule.

## Measure the cost of the stop

Run `make recall-cost` from a checkout with history and a local PostgreSQL installation. The same test runs eight times, each against a fresh database listening on a private Unix socket. A uses [the release before stop receipts](https://github.com/eoisa/ensemble/commit/3130a1d4b1ca236f3635c1c2025f264bdaca6710). B uses the revision that introduced migration 052. The test pauses a synthetic workspace of 35,000 resident leases. It measures the stop through commit and the growth of PostgreSQL's write-ahead log. A second customer reads its own mission and cursor, first 1,000 times in isolation and then continuously during the stop.

| Four trials each | Median freeze | Median log bytes | Second customer p95 ratios by run | Within 20% |
| --- | ---: | ---: | --- | ---: |
| A · Before | 7.036 s | 133,710,568 | 1.105, 1.774, 1.349, 1.229 | 1/4 |
| B · With receipts | 6.152 s | 134,738,840 | 1.123, 1.909, 0.941, 1.334 | 2/4 |

The [raw results](results/recall/freeze.txt) show **1,028,272 additional log bytes** at the median. Timing varied across trials on the same laptop. These observations cannot establish a speedup or a dependable latency guarantee. The second customer missed the goal on two of four runs with receipts. The probes here are reads. The [staggered renewal study](staggered-renewals.md) separately measures control writes.

Use `python3 scripts/recall_cost.py` for a fresh calculation. `make wave` separately assigns 35,000 synthetic leases through admission, renews each four times, freezes them and verifies the returned identities. The smaller `make scale` issues only part of the tree and checks that every other confirmation remains missing. The full wave captured 35,000 synthetic leases in a 5.501-second freeze. The first page took 5.35 ms. Eight callers submitted all 35,000 return confirmations in 2.304 seconds. Neither workload represents active tool or model work.

## Stop real policy checks without credit

Run `make policy-stop` for four worker processes with 525 slots each. Use `make policy-stop-scale` for twenty processes with 1,300 slots each on a dedicated host. Both trials use synthetic private-thread decisions in a temporary database. The test driver simulates the owner at every increase. It pauses a second customer's mission, verifies access controls, resumes that mission and times reads against a separate baseline. It then pauses the larger swarm while work is still in progress.

The trial checks the live progress and executor counts, every returned task and attempt, the original scale decisions, and the absence of valid results after the pause. It waits two more seconds, checks the queue and executor accounts, and joins the returned assignments to the workload, activity and grade tables. It cancels the paused mission with the remaining jobs still queued. A second export of generation two must match the first. The interrupted run earns no capacity credit and produces no verified answers.

The [2,100-worker receipt](results/policy-stop-2100.json.gz) has 2,100 distinct assignments and 100 other jobs waiting. All four pools reported provisional progress over 187,235,353 inputs. The service recorded the stop at 1,005.842 ms. The first read showed two returns. All 2,100 had returned by 2,732.003 ms. All 2,200 jobs were ready at pause, with no grades or accepted activity intervals. The other customer's read p95 rose from 4.104 to 17.368 ms, missing the 20% limit.

In [one later comparison](peer-latency.md) a job completed before the stop and another assignment took its place. The strict zero-grade trial failed. The worker ledger retained the completed job's 694,920 verified checks. The scheduler returned all 2,100 interrupted assignments and left 2,199 jobs ready. The separate regression check requires precisely one earlier result, unchanged after the pause. It fails on **any** grade or activity credit for a returned assignment. The new short profile uses 448 ticks and the larger profile uses 1,024 to leave more work in each partition at the scheduled stop. Historical receipts keep their original workload.

Run `python3 -B scripts/policy_stop.py` with the built `ensemble` on `PATH` to check the archived workload, receipts and accounting. This rechecks the record. It cannot authenticate historical clocks or verify an outside provider stopped.

### When 26,000 workers stop together

On the [first attempt](results/policy-stop-missed.json) all 26,000 assignments had reported progress before the pause. The service closed admission and wrote the stop in 14.75 seconds. The collector could only confirm 3,346 returns. It recorded 22,654 deadline errors and refused to mark those returns complete. Three extra reads still showed the same count. The collector also read only the first 16 of 20 process records. The retained failure summary cannot establish what happened to the remaining workers.

The worker now reports an interruption independently of ordinary results. When a free matrix tool loses contact with the service during a stop, it can send a return once the call exits. The service checks that the stop actually committed, validates the original executor, pool, task and input, and only then appends the return. Without that receipt the usual result checks apply. No return can extend the call, renew an assignment, release a charge or earn a grade. A batch can wait up to one lease period for this write after exit. The collector still allows 30 seconds for confirmations after the pause response.

On the first rerun, the last return was recorded at 5,915.184 ms. The original collector failed on those four missing process records. Separate reads of page two, taken before pause and before cancellation, let us verify that all 20 processes had returned their assignments. We treated this run as diagnostic. The corrected driver follows each cursor and requires exactly the expected set of processes at both checkpoints.

The [repeat with the corrected driver](results/policy-stop-26000.json.gz) recorded all 26,000 assignments reporting 1,413,916,606 provisional checks. The service had the writer lock after 10.123 ms. It recorded the stop at 12,788.183 ms. The first read showed 1,092 returns. The last arrived at 13,569.110 ms. All 27,000 jobs were ready at pause, including 1,000 that never started. Joins against the activity and grade tables found zero accepted intervals and zero grades for the interrupted assignments. The second workspace's read p95 rose from 0.758 to 30.620 ms. **That isolation check failed.**

The timings above are observations from one shared Mac. The two reruns used PostgreSQL 17 with `auto_explain` enabled on the drill role. On the last run the expense and task updates took about 3.13 and 9.18 seconds respectively. All 20 processes logged renewal timeouts as their first interruption. The returned assignments do not prove that the local checkers saw the early warning. These drills establish neither a bound on stop latency nor sustained capacity.

### When did local work end?

A worker used to lose its database lock visibility setting when [attaching its workspace configuration](../internal/core/configuration.go). Direct tests of the store saw an in-progress pause. The deployed workers could see only a committed pause or a failed renewal. A regression now runs the same check on separate API and worker handles after attachment. On a database with restricted permissions, cancellation still follows the committed state.

The watcher takes an exact snapshot of affected local calls. When 128 or more calls are still present at a stop signal, it reports the count and timing after the last one leaves. This includes local exit from a checker. If its private pipe fails after dispatch, the worker waits for the child process to exit before claiming a return. Each process logs only counts and times for this measurement. The timing does not identify a remote cancellation or decide whether to pay a bill.

The [first full run with that repair](results/policy-stop-two-grades.json.gz) recorded all 20 groups of 1,300 leaving their adapters by 809.634 ms. PostgreSQL wrote the fence at 4,600.892 ms and recorded the last return at 5,105.947 ms. **The zero-grade test failed.** Two earlier jobs had completed 5,090,331 checks before their slots were refilled. Those grades survived. None of the 26,000 interrupted assignments received credit. A separate regression checks these facts and keeps the ordinary trial's acceptance rule unchanged.

Repeating the 1,024-tick workload produced one earlier grade of 2,545,166 checks. That trial failed the same rule with all 26,000 interrupted calls out by 752.535 ms. To test the case where every job is still running, `make policy-stop-signal` uses 1,184 ticks per time axis and keeps the original 180-second schedule. Each of the 27,000 partitions has 3,934,334 or 3,934,335 comparisons. The original profiles remain available.

The [larger-partition receipt](results/policy-stop-signal.json.gz) has no earlier grades. At pause all 26,000 assignments had reported progress over 2,200,873,774 comparisons. These were provisional. **No comparison was accepted.** No new charge was recorded. The other workspace's read p95 rose from 2.598 to 10.157 ms and failed the relative latency limit.

| Event | Milliseconds since the server started the pause |
| --- | ---: |
| Writer lock acquired | 0.415 |
| First local group saw a stop | 16.738 |
| Last local group saw a stop | 679.909 |
| All 20 groups of 1,300 had left their local calls | **772.955** |
| Database recorded the fence | 4,507.355 |
| First assignment return recorded | 4,522.994 |
| Last assignment return recorded | **4,824.808** |

The timing check assumes one host clock. It requires a log from each primary process, none from the second workspace, and agreement between monotonic and wall-clock durations within 1 ms. The timestamps begin at server command processing. They exclude the network path from a user's device and any earlier queuing. The diagnostic runs used a shared development machine with other verification jobs in progress. Do not use the reported times as a service guarantee.

After `make policy-stop-signal`, run `python3 -B scripts/policy_stop.py --check-signal DIRECTORY` with the printed results directory and `.local/bin` on `PATH`. That check requires every local group to have left before the recorded fence. A successful return receipt alone cannot establish that. Run `make policy-audit` to check the published results.

## Pause real tool work and resume it

`make recall` starts three 12-slot worker processes, a separate customer process and a loopback API in a disposable database. A simulated owner approves the requested move from 16 to 36. Each worker receives a distinct part of a synthetic invitation test. The pilot also pauses a single assignment on the other customer's process. Attempt IDs from one customer cannot retrieve the other customer's receipt.

In the recorded run, every main worker reported provisional progress, totaling 58,368 cases. The owner paused the mission. The [stop record](results/recall/stop.json) preserves each return time. The first client read found **zero confirmed returns**, even though admission had already closed.

| Observation | Elapsed from database transaction start |
| --- | ---: |
| Workspace writer acquired and access checked | 209.203 ms |
| Stop recorded, before commit | 221.731 ms |
| First local return confirmed | 743.727 ms |
| Last of 36 local returns confirmed | 1,428.946 ms |

The local HTTP client measured **225.234 ms** for the separate request and response round trip. In the [other workspace](results/recall/peer.json) the stop was recorded after 108.768 ms and the single local adapter returned after 1,187.531 ms. That adapter had a deliberate 750 ms delay. These are individual samples from one laptop, with no paid calls or real GitHub writes.

Two seconds after receiving all returns, [the paused mission](results/recall/paused.json) had 36 ready assignments, zero live leases, zero accepted results and zero credit for the interrupted work. The server rejected the invalidated generation's planned activity export, including after resume. After the simulated owner resumed, each job used one of 36 previously authorized retries. The [attempt pairs](results/recall/pairs.json) match each cancelled attempt to the worker's new grade. All 442,368 cases passed on the replacements. The lead used two more turns for partitioning and submission, bringing the ledger to 74 settlements.

The [elapsed trace](results/recall/elapsed.ndjson) spans 89.449 seconds. Its minimum was zero, its peak 36 and its average 26.622 active tool workers. It fails the continuous 25,000-worker requirement. A [fresh replay](results/recall/replayed.json) checked every replacement result again without service credentials. V8 and an independent rank calculation agreed on 108,288 selections and 334,080 denials.

Run `make recall-audit` to check the published records, original decision digest, identity mapping, Go and Python interval counts, V8 outcome check and freeze comparison. The archive documents a local test. A recount cannot independently attest to the original clocks or worker host.
