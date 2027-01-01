# Recover private access checks when two workers disappear

The question is whether a running team can lose two entire processes, finish all their work and still meet its original activity target. This checks the read-only, deterministic part of the harness. Retrying a model request or a GitHub write has different costs and risks. See [the publishing audit](github-audit.md) for external effects.

## Short result

A local Qwen3 4B model chose between two owner-approved programs. Both readings chose the private discussion policy. The first signed-in workspace ran the policy while a second workspace on the same Mac requested a pause and read its own mission. No customer data or paid service was involved.

| Check | Observation |
| --- | --- |
| Deadline and fixed window | 600 seconds per job. Measure seconds 20 through 80 after creation. |
| Interruption | Signals began at 22.009 seconds. Both children stopped by 22.019 seconds. |
| Lost work | 48 interrupted jobs. 31,541,373 provisional checks discarded. Zero accepted grades from either stopped process. |
| Replacement | 48 reissued jobs under other process identities, 22.153 to 22.449 seconds after the exits. All were issued after expiry. |
| Sustained work | 96 required, **112 minimum**, 160 peak, 140.476 mean. No time below target during the minute. |
| Sensitivity | At 100 ms the minimum was still 112. At 50 ms it was zero. Longest admitted progress gap was 84.004 ms. |
| Whole run | 130.188 seconds including startup and drain, minimum zero. |
| Decision quality | 200 accepted jobs. 34,322,808 allows and 541,607,560 denials matched on execution and independent replay. |
| Neighbor | **Missed** the 1.2× read latency criterion. The 95th percentile rose from 2.994 ms to 9.114 ms. The pause command took 74.852 ms. |

The initial two 56-slot processes could carry the target even when both 24-slot processes disappeared. That spare capacity was intentional. The trial measures recovery with headroom. It cannot say the same thing about a fully loaded fleet with no spare capacity. The workers time-share CPU. A worker earns credit for an accepted tool job with timely progress, under the same [counting rules](capacity.md) used for the other trials.

### Timing the warning

The first warning experiment started on 1 January 2027 at 00:56:26 UTC. Both processes stopped at the intended time, leaving 48 unexpired assignments. The frozen ledger had 38,218,610 provisional comparisons across 47 jobs. Job 168 had zero recorded progress. The test stopped before any warning observation. A missing page report does not show whether computation had started. There is no activity or recovery claim for this attempt.

The repeat used identical settings and started at 00:57:43 UTC. The [receipt](results/private-read-warning/receipt.json) includes both staff readings. After the two 24-slot processes disappeared all 48 jobs had a provisional count. The first reading flagged all 48 leases, 3.975 seconds before the earliest expiry. Neither of the other pools showed a warning. A second reading 6.028 seconds after the last expiry had 48 fresh jobs without a reported page and no further expiry warnings.

Two successor pools took 24 assignments each. Reassignment happened 264 to 432 ms after the original deadlines. The stopped attempts lost all 39,693,799 provisional checks. The final grades and replay agreed on all 575,930,368 outcomes.

**The activity test missed.** Against a requirement of 96 workers for 60 seconds, the minimum was 40, the mean 137.990 and the peak 160. The [recorded spans](results/private-read-warning/planned.ndjson.gz) fell below target for 280.114 ms in total. The first dip lasted from +57.375 to +57.524 seconds within the window, reaching 78. The second started at +59.869 seconds and continued to the end. By then 160 of the 200 assignments had finished their last comparisons, even allowing for clock uncertainty. The whole job took 105.041 seconds before replay. A shorter window would answer a different question.

The second workspace stopped and resumed its own work. Its pause took 31.548 ms. Its p95 rose from 1.920 ms to 2.376 ms, 1.238× the baseline, missing the 1.2× limit.

A separate [failure accounting exercise](failed-checks.md#when-another-writer-holds-the-workspace) reproduced missing return receipts under a held workspace lock. It now covers both an application deadline and database statement cancellation, including 28,000 authorized failures on the corrected path. This tests the shutdown of a failed job, independently of the throughput and process losses measured here.

## Reproduce or audit

Run `make policy-audit` for the offline review, including the [receipt](results/private-read-recovery/receipt.json), [input](results/private-read-recovery/matrix.ndjson) and [compressed trace](results/private-read-recovery/planned.ndjson.gz). Recounting uses the stored measurements. Repeating live execution requires the [local model](model-lead.md) and a fresh disposable database.

| Command | Effect |
| --- | --- |
| `make policy-loss` | Repeat the short live trial with an on-device lead. |
| `make policy-loss-rehearsal` | Check selection on the large menu and stop before dispatch. |
| `make policy-loss-window` | Run the full interruption trial, including the independent replay. Allow hours and substantial local CPU time. |

The runner only stops two of its own synthetic process children. It verifies both kill results, reads outstanding assignments under the trial workspace, checks both access revocation responses, then launches two new processes with new database grants. No signal is sent to the neighbor. The short run retained the retired pool tags. Full runs also require both redacted retirement receipts from the database, between process exit and replacement.

For each expired attempt the live check joins the original assignment, expense and final grade in one database snapshot. It requires the same task and full input description, different worker and pool identities, and no original grade or stored observations. The offline review independently checks attempt IDs, input digests, task numbers, generations, slot totals, expiry, issue and start times against the accepted trace. The new job can run on a surviving worker. The new processes can take previously unclaimed work while old leases run out.

All final grades and both work intervals must reconcile before any capacity result is accepted. Timing, process exits, access receipts and the database query results come from the trial operator. A pinned receipt detects changes after publication. It cannot attest to the host clock or prove the events occurred on independent hardware.

## Full protocol fixed ahead of execution

* Use 33,600 jobs over 64 × 912³ synthetic combinations, an hour per job and exactly 1,000 allowed retries. Retain the same two choices and two independent readings as the [model-led trial](model-lead.md). All large scale decisions use the test owner's simulated approvals.
* Use 19 processes with 1,400 slots each and two with 500 each. Stop both 500-slot processes at the first opportunity after 300 seconds from plan creation. Require 1,000 partially run jobs, no grades on either stopped process and two fresh replacements.
* Keep the original leases. No shortened expiry, extension of the deadline or retroactive change of window. All 1,000 lost attempts and only those attempts must expire. Require all 33,600 grades on the original work list and a fresh independent replay of every combination.
* Require 25,000 workers throughout the half hour beginning at second 150. Use the 500 ms progress rule. Exclude ordinary queued work, interrupted attempts, idle leases, coordinators and all offline replay. Report the full elapsed interval separately, even if the primary window passes.
* Measure the [staff warnings](matrices.md#compare-worker-pools) independently. Request a reading four seconds before the earliest frozen expiry and a second six seconds after the last, or at the first opportunity if later. Check every count for both stopped pools against the deadlines at each database timestamp. Report whether both pools were flagged before expiry and the follow-up happened after all original deadlines. A missed warning cannot be repaired with a later sample or used as activity evidence.
* Measure the second workspace on the same host during recovery and again at 600, 1,200 and 1,740 seconds into the window. Score that workspace separately against the existing 1.2× baseline and 100 ms read limits and two-second pause limit. Publish misses as well as passes.

## Full attempts stopped before replacement

The [interrupted starts](results/private-read-loss-stops.json.gz) hold the original plan, all 1,000 provisional attempts, process counts and the recorded interruption times. They also contain owner status readings. Those counters are observations and carry no activity credit. The [archive checker](../scripts/policy_audit.py) verifies the failed condition independently of successful deliveries.

| Trial | All 27,600 leases | Stopped pools' earlier grades | Provisional checks at interruption | Outcome |
| --- | ---: | ---: | ---: | --- |
| First | 45.520 s | 0 and 2 | 386,283,074 | Stopped before replacement |

At five minutes both interrupted processes had 500 unfinished assignments apiece. One process had also returned two *other* assignments before the signal, then accepted new work. This violated the original requirement of no grades on either stopped process. No recovery, replay result or active-worker count can be inferred from that attempt.

## Full repetition with both pools replaced

The second run used the same [code and original protocol](https://github.com/eoisa/isa-harness/tree/f410bcc). An on-device Qwen3 4B lead chose the same private-thread policy on both readings of the menu, covering 48,547,233,792 distinct access decisions. The fixture signed in to approve each increase under the single owner's authority. The team of 19 larger processes and two smaller ones reached 27,600 assigned slots after 63.918 seconds. The 30-minute measurement covered +150 to +1,950 seconds from creation on 1 January 2027 at 01:22:36.734 UTC.

Signals to the first two 500-slot pools were 0.191 ms apart. Both processes had exited by +300.025 seconds. They had returned no grades and held 1,000 live assignments. **All 283,102,118 provisional checks on those attempts were discarded.** The test harness retired both identities and launched two fresh workers.

### Staff warning

The first ordinary staff reading landed 3.961 seconds before the earliest original lease deadline. Both lost identities were flagged. The 10-second horizon covered 448 of the 500 assignments on one and 384 of 500 on the other. The other 168 deadlines were further away. At the second reading, 6.041 seconds after the last original deadline, neither stopped identity held a live lease. The two replacement processes already had assignments but 752 of their 1,000 jobs had yet to report a first page. These observations measure warning and reassignment only.

### Outcome

**Blocked, zero activity credit.** The [redacted record](results/private-read-return-stop.json.gz) has 3,193 graded jobs out of 33,600. Every one of the 4,613,432,050 graded comparisons matched. The remaining jobs never supplied complete evidence. No complete trace, independent replay or confirmed count of successful replacements exists for this run.

The lead used two model calls with 537 input and 104 output tokens. After all 1,000 permitted reassignments the service refused to admit another retry. It finished blocking the mission 3,759.588 seconds after creation with zero assignments leased, zero money reserved and zero charges in the synthetic workspace. A measured window ending before the first timeout cannot rescue an incomplete run.

The first stop reports from 15 worker processes cited the caller deadline. Six cited a lease renewal timeout. The logs contained 25,860 turn errors mentioning a deadline and 158 missed process check-ins. Those are log counts. Several failures can follow one underlying problem. A database observation during the stop found 20 or more other connections waiting while an invalidation was running. The trial does not isolate a cause.

The other workspace's 95th percentile was 1.712 ms at baseline. During the interruption and three follow-ups it measured 48.993, 28.251, 52.506 and 24.711 ms. The pause command took 57.289 ms. Every reading passed 100 ms and missed the 1.2× relative requirement. Both customers shared the same host.

### What the operator could see

Each staff observation below is a separate point in time. The median is the fraction reported on current, unexpired assignments. A new assignment can lower a group's median even when the previous job finished. The two replacement medians are shown from lower to higher within each row.

| Seconds after creation | Graded | Unexpired | Assessed | Behind | Median reported | Replacement medians |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1,000 | 1 | 27,600 | 26,599 | 2,120 | 26.66% | 54.57% / 55.04% |
| 1,301 | 1 | 27,600 | 27,599 | 4,623 | 34.97% | 78.22% / 78.50% |
| 1,605 | 1,001 | 27,600 | 26,600 | 4,878 | 43.35% | 2.45% / 3.27% |
| 1,909 | 1,001 | 27,600 | 26,600 | 7,964 | 51.64% | 25.40% / 26.37% |
| 2,210 | 1,010 | 27,600 | 26,591 | 0 | 61.73% | 55.05% / 55.25% |
| 2,510 | 1,010 | 27,600 | 27,591 | 0 | 71.21% | 81.75% / 81.99% |
| 2,813 | 2,020 | 27,600 | 26,581 | 0 | 79.39% | 5.56% / 6.29% |
| 3,114 | 2,051 | 27,600 | 26,559 | 0 | 87.31% | 27.91% / 28.94% |
| 3,415 | 2,175 | 27,600 | 26,435 | 10,155 | 93.38% | 44.69% / 45.94% |
| 3,716 | 3,193 | 0 | 0 | 0 | — | — / — |

At the last staff observation **16,619 leases had expired** and 13,788 assignments were unassigned. The screen had no unexpired jobs to assess. Zero warnings in that row is not a recovery. Eleven seconds later a separate owner reading still showed 17,067,408,360 provisional examples from 12,346 jobs. Its newest progress report was over 100 seconds old. These counts cannot establish work in progress or give a reliable completion time.

### What the record can establish

The original failure reporter requested one page of executor records. The saved page contains 16 of 24 process identities and 2,904 of the 3,193 grades. An additional page existed when the disposable database was dropped. The pre-interruption snapshot, replacement launch records, aggregate outcome and per-process stop summaries survive. **The final eight process records cannot be reconstructed.**

The [failure reporter](../scripts/matrix.py) now follows the returned cursor until the last page. A duplicate identity, revision change, inconsistent cursor or timeout preserves complete pages so far and marks the result incomplete. Separate reads can see a changing mission. This is diagnostic evidence. The successful-run verifier still requires the complete ledger and an independent replay. Run `make policy-audit` to check both failed attempts and the [pagination controls](../scripts/matrix_diagnostic_test.py).
