# Can equally sized workers survive two simultaneous losses?

A fleet of 20 processes with 1,300 slots apiece would expose as many as 2,600 live assignments to a two-process loss. The [matrix input](matrices.md) can authorize at most 1,000 retries. The [first interruption trial](policy-loss.md) deliberately interrupted two smaller processes. In this experiment **every** task worker process has the same 500-slot limit.

## Protocol

This is a new protocol. Keep the results of every earlier trial under its original criteria. Use the same on-device lead, two choices of program, owner approval at each scale band, one host and synthetic workspace fixtures as the first interruption trial. Admit only the intended private-thread policy. The lead makes the selection. The assignment workers run the checker.

| Setting | Rehearsal | Half hour |
| --- | ---: | ---: |
| Positions on each clock axis | 432 | 912 |
| Distinct access decisions | 5,159,780,352 | 48,547,233,792 |
| Jobs | 35,000 | 35,000 |
| Maximum seconds per job | 900 | 3,600 |
| Start after mission creation | 150 s | 150 s |
| Measurement duration | 60 s | 1,800 s |
| Interrupt after creation | 165 s | 300 s |
| Required minimum active | 25,000 | 25,000 |

* Use 54 processes with distinct identities and one checker thread each. The 27,000 slots leave 8,000 more jobs to take up capacity as the first ones finish. Two stopped processes leave 26,000 slots before replacements. This arithmetic gives no activity credit.
* Stop the first two task worker children inside the declared interval. Require 500 live, unexpired assignments on each and signals less than one second apart. Save the original attempts, task IDs, ranges, deadlines, progress, process ledger, signal times and retirement receipts. Retire both identities before starting replacements.
* The original protocol required zero grades on the two stopped processes. Here a stopped process may already have returned **other, completed jobs**. Save each such job at interruption, join it to its single accepted attempt and require a return by the first signal. Require exact agreement with both process totals and no overlap with the 1,000 interrupted assignments.
* Verify every interrupted attempt expired before a different process took exactly its job. Do not count the discarded progress. Allow exactly 1,000 reassignments and no other retries. Require complete settlement, matching job totals and independent replay of every assignment. A missing grade or failed replay invalidates the activity claim.
* Retain the original 500 ms progress limit and the complete fixed window, including interruption and recovery. Report startup and drain separately. A gap at any instant misses the minimum. The active count measures time-shared jobs in verified tool execution. It does not imply a dedicated core, a model request or a production service per job.
* Score the staff warning separately using the [same two snapshots](policy-loss.md#timing-the-warning). The view shows up to 32 individual pools. Require the unnamed remainder to reconcile with the mission totals. Only an individually identified pool can earn a warning.
* Check the other workspace on this host during recovery. For the half-hour run add the three scheduled follow-ups. Score each sample against both read limits, 1.2 times baseline and 100 ms at the 95th percentile. The pause command must finish within two seconds. Report a miss independently of the activity target.

## Run locally

Prepare the [on-device lead](model-lead.md) first. Use an otherwise idle development host and a disposable database. Budget substantial CPU, memory, process and database capacity. These commands start synthetic work, interrupt two children of this run and perform offline verification. They do not connect to a customer's cluster, GitHub or model account.

```sh
make policy-loss-uniform
make policy-loss-uniform-window
```

The [runner and verifier](../scripts/loss_trial.py) share named profiles. The rehearsal can expose process, database and recovery limits before a long run. Even a successful rehearsal cannot establish sustained half-hour capacity.

## First rehearsal on 1 January 2027

At [43c39d4](https://github.com/eoisa/isa-harness/tree/43c39d4), the on-device lead selected the private-read check. All 27,000 slots were leased 75.436 seconds after the mission started. We signaled the first two 500-slot workers at +165.011 seconds, 0.135 ms apart. Both held 500 unexpired grants. One process had a positive provisional count for every grant. The other had 468 positive counts and **32 zeroes**. The first evidence check stopped the rehearsal before replacement. The 66,141,760 reported provisional checks earn no credit. There is no activity measurement for this run.

`make policy-audit` rechecks the [saved interruption](results/private-read-uniform-gap.json.gz) against the original profile. It cannot say whether the 32 had recently started. Each stored expiry can move at renewal and we did not save the original grant times. On subsequent runs we also retain those times. The worker [samples progress](../internal/execution/engine.go) at each renewal, normally every ten seconds. An assignment granted less than ten seconds before interruption may have had no renewal yet. A grant time alone does not establish that work began. The positive-count requirement applies at every age.

## Second rehearsal on 1 January 2027

At [3df6783](https://github.com/eoisa/isa-harness/tree/3df6783) we repeated the one-minute profile with original grant timestamps. The lead used the same private-thread decision problem. We kept the measured minute fixed at +150 to +210 seconds. **All interrupted jobs recovered. The activity minimum missed the target.**

| Observation | Result |
| --- | ---: |
| 27,000 assignments first observed | +52.774 s |
| First signal to both processes stopped | +165.003 to +165.023 s |
| Jobs interrupted with positive counters | 1,000 |
| Discarded provisional checks | 82,873,806 |
| Other jobs already graded by a lost process | 32 |
| Interrupted jobs completed on different processes | 1,000 |
| Average eligible workers during the minute | 26,254.36 |
| Lowest eligible count | 24,709 |
| Time below 25,000 | 0.609383779 s |
| Other workspace p95 before and under load | 3.037 ms and 132.910 ms |

The first dip occurred 22.129688338 seconds into the minute. At +22.830798481 seconds, 26,000 accepted assignments had grants in force. **646** were between intervals of verified tool progress, **632** were inside a clock uncertainty margin and **13** had already finished showing progress. The remaining 24,709 counted as active. None of the 1,000 interrupted assignments can earn credit for the work it lost. Independent confirmation of a later answer does not turn an earlier gap into tool time.

The [receipt](results/private-read-uniform-recovery/receipt.json) and [time records](results/private-read-uniform-recovery/planned.ndjson.gz) retain the original one-minute plan. A separate checker replayed all 5,159,780,352 decisions across 35,000 accepted assignments and agreed on every result. Run `make policy-audit` to recount the interval, including the minimum and the two staff snapshots. The archive can check timing consistency, but cannot independently attest to how time elapsed on the original machine.

The second workspace stopped and resumed with a 59 ms pause request. Its read latency increased by a factor of 43.76 on the shared machine. This is a separate failure of the neighbor responsiveness target.

## Timing the warning independently

On the second rehearsal the peer latency exercise ran before the staff snapshots. The first snapshot at 03:25:03.492 UTC showed 180 and 192 grants within ten seconds of expiry on the two interrupted processes. It identified both. But the earliest expiry was 03:24:57.064 UTC, already 6.428 seconds in the past. A count of processes observed does not answer whether an operator had time to act.

For the half-hour uniform test, use separate callers. Start the neighbor test as before. Independently request a staff reading four seconds before the earliest expiry and another six seconds after the last. Save both request and response times along with each database timestamp. Check the order against the original lease records. Report how many processes were named, whether any grants were already expired, and the margin at the time the first response reached the caller. A negative margin means the first deadline passed before that reply. The readings cannot renew anything, and warning quality is independent of the verified activity minimum.

## Reserve for work in transition

For the next pair of tests we preselect 56 equally sized processes, 500 slots each. At most 28,000 positions can be assigned at once. Losing two processes leaves 27,000 working slots, 2,000 more than the active target. The two replacement processes can return the system to 28,000. The retry ceiling remains 1,000. These settings use the same job counts, clocks, loss times, independent replay and 500 ms progress rule as the two profiles above. The staff probes use separate callers. Keep the original 54-process results under their own protocol.

Run `make policy-loss-reserve` for a one-minute rehearsal or `make policy-loss-reserve-window` for a separate 30-minute test. The additional slots create room for workers between observations, for clock uncertainty and for jobs waiting to be verified. No such gaps count as active time.

## First reserve rehearsal on 1 January 2027

At [1e86b47](https://github.com/eoisa/isa-harness/tree/1e86b47) the lead selected the private discussion policy. The first 28,000 slots filled after 44.064 seconds. We interrupted two 500-slot processes at +165.006 seconds, 0.152 ms apart. They held 1,000 current assignments. **968** had reported progress and **32** had zero counters. The runner stopped before replacement. The 93,632,223 provisional decisions have no grade or activity credit. There is no staff warning or peer latency result.

Unlike the earlier stop on 54 processes, the [saved interruption](results/private-read-reserve-gap.json.gz) includes the grant times. All 32 missing reports were from the same process, on grants only **5.520 to 6.756 seconds old**. The first scheduled renewal was at ten seconds. These grants could have been doing work without reporting it yet. The evidence cannot establish that they were. Run `make policy-audit` to check both early stops.

The next rehearsal uses the [earlier first report](lease-storage.md#when-a-replacement-first-reports-progress). Keep the 56-process profile, fixed signal time and all 1,000 positive reports as requirements. Missing one still stops the trial.

## Recovery during a full minute

On 1 January 2027 the model again chose private discussion access at [e3b0484](https://github.com/eoisa/isa-harness/tree/e3b0484). The trial filled 28,000 slots in 56.15 seconds. It interrupted two processes at +165.001 seconds, during the planned minute from +150 to +210. Independent replay agreed on all 5,159,780,352 decisions across 35,000 jobs. [Read the receipt](results/private-read-reserve-recovery/receipt.json) or [download the intervals](results/private-read-reserve-recovery/planned.ndjson.gz). Run `make policy-audit` for the recount.

**At least 26,618 workers made qualifying tool progress throughout the minute** under the 500 ms rule. The mean was 27,240.6 and the peak was 28,000. This is time-shared work on synthetic access decisions. Tightening the limit reduces the minimum to 23,775 at 450 ms and 13,295 at 400 ms. Including startup and drain, the entire 334.61-second run spent 132.62 seconds below the target.

The minimum occurred 5.765 seconds into the minute, before the interruption. The recount excludes the *entire* progress history of the attempts that were later lost. Of the 27,000 accepted grants in force then, 257 were between progress intervals and 125 were inside clock uncertainty margins. Neither group counted.

All 1,000 interrupted assignments had reported progress. We discarded 86,373,795 provisional decisions. Other processes took the 1,000 retries between 04:01:28.071 and 04:01:40.235 UTC and every replacement matched the independent answer. The youngest affected grant was over 53 seconds old. This run could have succeeded on the old ten-second reporting schedule. The [controlled replacement test](lease-storage.md#when-a-replacement-first-reports-progress) exercises the shorter deadline.

The first staff snapshot flagged 320 and 180 grants on the missing processes. Its answer returned 2.49 seconds before the first expiry. The second showed both processes gone and 28,000 live grants. The second customer sharing the machine missed the read target. Its 95th percentile rose from 1.99 to 107.43 ms, with a 61 ms pause request. This is a separate failure even though the primary recovered.

## Half-hour recovery result on 1 January 2027

**All work recovered. The continuous worker target was missed.** At [b593cc4](https://github.com/eoisa/isa-harness/tree/b593cc4) the local lead chose the private discussion policy for a 912-step grid. The mission began at 04:27:03.023708 UTC. The first 28,000 positions filled within 47 seconds. We scored activity from 04:29:33.023708 to 04:59:33.023708 using the same 500 ms rule throughout.

| Observation | Result |
| --- | ---: |
| Accepted, independently replayed jobs | 35,000 of 35,000 |
| Decisions checked twice | 48,547,233,792 |
| Expected allows and denials | 2,904,450,200 and 45,642,783,592 |
| Active workers, minimum through the first 25 minutes | 26,999 |
| Active workers, minimum over the full 30 minutes | 7,978 |
| Mean and peak | 26,983.15 and 28,000 |
| Time below 25,000 | 96.971808 seconds |

The two stop signals were 141.375 microseconds apart at about +300 seconds. Both processes had 500 workers apiece and each had reported positive progress. All 203,692,573 partial decisions from those attempts were discarded. Every job moved to a different process between 04:32:23.611 and 04:32:36.314 UTC. Each replacement finished and its grade matched the independent calculation.

The first staff response arrived 2.875 seconds before the earliest missed expiry. It flagged 564 grants near expiry. The next flagged none. We counted no time from the 1,000 interrupted attempts, including before the signals.

The only shortfall began 1,703.028192 seconds into the observation window. It continued to the end. At the low point 7,993 accepted grants were in force. Thirteen fell inside the clock margin and two lacked qualifying progress. Across the shortfall, fewer than 25,000 jobs remained open for 96.368626 seconds. Another 0.603182 seconds had sufficient open jobs and live grants but too little verified progress. The limit was the supply of useful work at the end of the run. The extra 1,000 retries all finished.

The [receipt](results/private-read-reserve-window/receipt.json), [matrix](results/private-read-reserve-window/matrix.ndjson) and [compressed progress trace](results/private-read-reserve-window/planned.ndjson.gz) support a local recount with `make policy-audit`. The [operator readings](results/private-read-reserve-window/checkpoints.json) are supplemental snapshots. See the [second workspace result](two-hosts.md#workspace-latency-during-the-912-step-loss-test). No separate machine is credited for that attempt.

## What if the progress margin is too small?

This experiment raises the approved ceiling from 56 to 60 processes of 500 slots each. At most 29,000 slots remain after losing two processes. We still require 25,000 distinct authorized workers showing verified progress continuously. Any approvals and resource limits must cover all 30,000 slots before dispatch. The extra slots may increase contention. Faster completion may also exhaust the supply of useful assignments before the window closes.

- Rehearse locally with `make policy-loss-30k`. The lead selects the policy, covers 35,000 jobs with 432 ticks per clock, and loses two processes at +165 seconds. The minute begins at +150 seconds. Each job has 900 seconds.
- Use `make policy-loss-30k-window` for a separate half-hour run. The same 35,000 jobs cover 62,476,255,232 combinations at 992 ticks per clock. Each has 3,600 seconds. The half hour starts at +150 seconds and two processes are stopped at +300 seconds. To compare customer latency, use the [paired protocol](two-hosts.md) with `loss30k` instead of starting the primary directly.

The larger pool has no effect on the 500 ms progress limit, clock uncertainty, independent replay, exclusion of interrupted work, return checks, or second customer’s latency limits. Preserve a miss alongside any later success.
