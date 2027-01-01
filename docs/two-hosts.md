# Testing a second workspace on a separate host

Does a second customer stay responsive when the large policy run has its own machine? The [shared API and database](peer-latency.md) remain part of the test. A second copy of the peer exercise runs on a separate host. The comparison measures the value of independent placement for latency-sensitive customers. A good result on a separate host cannot clear a failure on the shared database.

The two programs have no route to one another. Each uses a disposable, socket-only PostgreSQL cluster and loopback HTTP. Each peer starts a synthetic Juniper mission, waits for delivery, reads it 1,000 times, pauses and resumes a different live mission, repeats the reads and checks for publication receipts. These are simulated publications. The half-hour profile repeats the 1,000 reads at minutes 10, 20 and 29. The test applications receive no customer accounts or repository credentials. There are no paid models or live GitHub App writes. The manual GitHub workflow uses a job token in two separate steps to check the clock.

## Schedule and evidence

Both operators receive the same profile and UTC second before either test. A missed start fails the comparison. The observer never receives a primary credential, endpoint or mission identifier.

| Profile | Primary workload | Ramp | Measurement |
| --- | --- | ---: | ---: |
| `reserve` | 27,000 jobs, 26,000 slots, 4,607,442,944 cases | 120 s | 60 s |
| `window` | 30,000 jobs, 28,000 slots, 48,547,233,792 cases | 150 s | 1,800 s |
| `choice` | Same workload, two approved options and a real on-device selection | 150 s | 1,800 s |
| `choice1024` | On-device selection, 30,000 jobs, 28,000 slots, 68,719,476,736 cases | 150 s | 1,800 s |
| `choice33600` | On-device selection, 33,600 jobs, 28,000 slots, 48,547,233,792 cases | 150 s | 1,800 s |
| `loss35000` | Two 500-slot pools lost, 35,000 jobs, 28,000 slots, 48,547,233,792 cases | 150 s | 1,800 s |
| `loss992` | Same interruption with 992 ticks, 35,000 jobs, 28,000 slots, 62,476,255,232 cases | 150 s | 1,800 s |
| `loss30k` | Same 992 ticks and interruption, 35,000 jobs, 30,000 slots, 62,476,255,232 cases | 150 s | 1,800 s |

- The observer finishes its baseline at least ten seconds before the planned launch. The primary finishes its own baseline before starting a mission. It must issue within four seconds of the specified second. No running tool is made to wait for an observer.
- The separate peer starts its pause exercise 15 seconds into the scheduled window. It records all 1,000 latencies, including authentication and HTTP, for each sample group. Each p95 must be at most 100 ms and at most 1.2 times that peer's baseline. The pause command must succeed within two seconds. A missing return, new bill or unconfirmed effect fails the stop check.
- With `--github-clock` the standalone test operator collects two time samples with unauthenticated HTTPS HEAD requests to the public repository metadata endpoint at `api.github.com`, one before and one after. It compares each HTTP Date with local timestamps around the request, allowing the full round trip and one second of header precision. Each endpoint must be consistent within three seconds. Wall time and monotonic elapsed time may differ by at most half a second on either host. Six seconds are discarded at each overlap boundary. This screens gross clock disagreement. It cannot certify time between samples, host independence or a trusted clock source.
- The timestamp and original measurement are matched against the completed primary mission after independent replay. The target is 25,000 qualified workers throughout the window under a 500 ms maximum progress gap. Recount the full trace with `make policy-audit` for retained runs. The observer can finish even if the primary fails. Its output alone establishes no overlap.
- A timeout, broken connection, incomplete response or HTTP 502, 503 or 504 allows one retry after ten seconds. Keep the warning in the log. HTTP 403, 429, `Retry-After` on an error, a reported empty quota or other HTTP errors stop the check. Review [GitHub’s retry guidance](https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api) before a new attempt. A cached reply, missing or invalid date, slow completed request or inconsistent clock still fails immediately. A retry never moves the measurement window.
- Record every attempt. Keep the primary result, its shared customer and the separate customer as three separate conclusions. The clock check affects only the second host comparison. It never grants activity credit.

## Clock checks for manual workflow runs

On 1 January 2027 the first [loss35000 observer](https://github.com/eoisa/isa-harness/actions/runs/53087801716/job/164392144438) received HTTP 403 before its first sample. The job stopped. There is no separate-host latency measurement for that attempt. We did not record the quota headers and cannot establish the cause. GitHub [counts unauthenticated REST calls against the originating address](https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api).

The [peer job](../.github/workflows/test.yml) now runs four steps on the same runner. The first and third each take one clock sample using GitHub’s [job token](https://docs.github.com/en/actions/concepts/security/github_token) on the [repository metadata endpoint](https://docs.github.com/en/rest/repos/repos#get-a-repository). Only these steps set `ISA_CLOCK_TOKEN`. The URL and method are fixed. Neither request follows redirects. A missing token stops the job. Quota errors can show numeric remaining, reset and retry hints in the failure message. An access refusal still stops the test immediately.

The second step starts the synthetic peer. The fourth validates and logs only the permitted timing fields. Both reject the clock token or an inherited GitHub CLI token. The stages check the same source digest and slot before combining evidence. A slot change, missing file or invalid time bracket fails the comparison. This separates credential use from the workload by process. The steps still share a trusted runner and checkout. Run this workflow only on reviewed code from `main`. Standalone operators still use `--github-clock` without reading a token.

## First two-host minute

**Only the separate workspace met its target.** The primary dropped below the required activity and the shared service exceeded the latency limit.

[Primary receipt](results/private-read-two-host-minute/receipt.json) · [Worker intervals](results/private-read-two-host-minute/planned.ndjson.gz) · [Paired records](results/private-read-two-host-minute/pair.json.gz) · [Ubuntu job](https://github.com/eoisa/isa-harness/actions/runs/52909961990)

The run used [the same source](https://github.com/eoisa/isa-harness/tree/3998875) on an Apple Silicon Mac and an Ubuntu x86-64 runner with its own API and database. These are isolated test installations. They do not share an ingress, control service, storage or provider account.

| Check on 31 December 2026 | Observed | Result |
| --- | --- | --- |
| 25,000 actual time-shared tool jobs for the planned minute | Minimum 23,528 · mean 25,132.651 · peak 26,000 | Missed for 23.638112 s |
| Another workspace on the Mac | p95 1.601 → 12.867 ms · 8.035× · pause command 33.732 ms | Missed |
| Workspace on Ubuntu | p95 1.774 → 1.908 ms · 1.076× · pause command 22.818 ms | Passed |

The minute started at 05:46:32.020169 UTC after two minutes of ramp. The Mac had 26,000 slots and 27,000 jobs, with one observed span per job. At the first dip, 36.361888148 s into the minute, 2,001 spans had ended after timing adjustments. All other spans had already started. This put the count at 24,999. At the end 3,472 spans had finished. Every job passed the original check and an independent replay of all 4,607,442,944 cases matched. The longest observed progress gap was 173.569 ms against a 500 ms limit. The dip reflected work finishing.

The separate customer's pause and all 1,000 loaded reads fit in seconds 9 through 23 inclusive, after allowing six seconds of relative clock error on both sides and rounding out to whole seconds. The conservative minimum during **those seconds** was 25,473. The separate assignment returned in 979.083 ms. The shared one returned in 942.794 ms. The all-minute criterion still fails. This one observation cannot establish an isolation guarantee for a shared commercial service.

Run `make policy-audit` to validate the input matrix, assignments, grades and per-second coverage, then reconstruct the two latency tests including the clock bounds. The measurement requires an independent operator to trust or reproduce the recorded clocks and inputs.

## First two-host half hour

**The primary failed during settlement.** The [diagnostic record](results/private-read-remote-stop.json) includes the four readings from [the Linux observer](https://github.com/eoisa/isa-harness/actions/runs/52913474554), the same probes on the primary host and the primary's final state. The [code](https://github.com/eoisa/isa-harness/tree/4ed428c) was the same at launch. Both services used synthetic data. The Mac also ran local model trials.

The primary started at 06:14:03.032336 UTC on 31 December 2026. All 28,000 seats had leases at +37.629 seconds. The observation window ran from +150 to +1,950 seconds. Each p95 below is the 950th of 1,000 sorted request durations. Each host has its own baseline.

| Host | Baseline | Opening | +10 min | +20 min | +29 min | Pause via CLI | Last worker returned |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Shared Mac | 0.668 ms | 19.760 ms | 14.356 ms | 20.893 ms | 11.576 ms | 36.371 ms | 959.037 ms |
| Separate Linux | 1.451 ms | 1.478 ms | 1.360 ms | 1.490 ms | 1.575 ms | 21.649 ms | 973.224 ms |

At 06:59:00 UTC, worker turns began timing out. Each of the 20 pools reported a lease renewal timeout as its first interrupted check. The logs show 26,050 turn deadlines, 18 cancellations and 144 missed process reports. These are log counts and can overlap. The retry cap blocked the mission at 07:00:34 UTC. Only 1,239 of 30,000 jobs had accepted grades. They accounted for 2,005,000,759 of 48,547,233,792 comparisons. No leases or charges remained.

`make policy-audit` checks the failure, latency series and Linux clock readings. The separate host stayed inside its latency thresholds and the shared host missed the relative limit at every reading. The primary lacks a closing clock observation and a complete replay. **No simultaneous worker count or cross-host pass is established for this attempt.**

## A complete half hour on two hosts

**One owner sustained 27,998 to 28,000 concurrent tool jobs throughout the scheduled half hour.** The separate customer's read and stop checks passed. The other workspace sharing the main computer exceeded its relative latency limit in all four samples.

[Mission receipt](results/private-read-two-host-window/receipt.json) · [Worker intervals](results/private-read-two-host-window/planned.ndjson.gz) · [Policy and independent table](results/private-read-two-host-window/matrix.ndjson) · [Paired records](results/private-read-two-host-window/pair.json.gz) · [Separate Linux job](https://github.com/eoisa/isa-harness/actions/runs/52935952203/job/163890045302)

This repeat used [bdfb41d](https://github.com/eoisa/isa-harness/tree/bdfb41d), including [batched settlement](lease-storage.md#settling-a-full-wave-of-grades), on 31 December 2026. The primary mission began at 09:08:01.038606 UTC. The owner simulation accepted six successive increases to 28,000 slots. The driver observed 25,000 leases at +14.362 s and 28,000 at +16.020 s. Neither observation contributes to the active count.

The original window ran from 09:10:31.038606 through 09:40:31.038606 UTC. Twenty dedicated checker pools processed disjoint inputs to the private discussion policy. They shared one Mac. The other host ran only the independent observer with its own API, service, worker and database. This experiment used no models, production data or external model quotas.

| Primary measurement | Fixed 1,800 s | Entire 2,674.911 s |
| --- | ---: | ---: |
| Minimum | 27,998 | 0 |
| Time-weighted mean | 27,999.994 | 25,395.690 |
| Peak | 28,000 | 28,000 |
| Time below 25,000 | 0 s | 281.539 s |

The recorded gaps are between completed tool comparisons. Only a distinct authorized worker with a qualifying interval can count. A worker cannot extend its interval by retaining a lease. The intervals show sustained progress with bounded gaps. Hardware threads are time-shared. A [stricter recount](capacity.md) discards a whole span if its largest gap exceeds the new limit. The largest admitted gap was 494.265 ms.

| Maximum progress gap | 300 ms | 350 ms | 400 ms | 450 ms | 500 ms as declared |
| --- | ---: | ---: | ---: | ---: | ---: |
| Minimum active | 20,927 | 23,085 | 24,520 | 26,319 | 27,998 |

All 30,000 jobs, with 1,432 to 1,654 grades per pool, settled without a reported expiry. The 780 supervisors and their 1,560 planning and reconciliation calls earned no activity credit. All **48,547,233,792** results matched the table, including 2,904,450,200 allows and 45,642,783,592 denials. A separate run replayed every assignment from the original input after the service and checker pools stopped. All results matched again.

| Host | Baseline p95 | Opening | +10 min | +20 min | +29 min | Pause via CLI | Last worker returned |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Shared Mac | 0.790 ms | 5.154 ms | 5.546 ms | 5.061 ms | 5.237 ms | 30.031 ms | 956.549 ms |
| Separate Linux | 2.017 ms | 1.937 ms | 1.967 ms | 1.874 ms | 1.790 ms | 23.541 ms | 980.312 ms |

Each p95 is the 950th of 1,000 reads. The worst ratio was 7.020× on the shared machine and 0.976× on the separate one against a ceiling of 1.2×. Both remained under 100 ms and acknowledged the stop in under two seconds. Each stop covered a single active assignment in the other workspace. The test did not interrupt the primary. See [the full-worker recall](recall.md) for a separate stop exercise.

After rounding outward and adding the six-second clock allowances, the separate host samples cover seconds [9, 24), [608, 623), [1208, 1223) and [1748, 1763) of the primary's observation window. Every one of those seconds had a minimum of 28,000. These four samples do not establish an uninterrupted latency guarantee for the other 29 minutes.

`make policy-audit` rechecks both clock pairs and all probes against the trace, rebuilds the elapsed view, repeats the overlap calculation in Go and Python and checks the published account of the independent replay. The audit does not rerun 48.5 billion examples. The records come from the operator. They support this workload at this evidence resolution. Customer workloads, production isolation and a 25,000-worker model workload remain unproven.

## When the model chose the full workload

On 31 December the [on-device lead and a fresh second reading](model-lead.md) chose the private discussion test from two approved programs. Both calls used the same local 4B model. Together they consumed 537 input and 119 output tokens, with zero account charges. Agreement took 8.173 seconds. The driver approved all six scale requests for one synthetic owner. By 40.192 seconds all 28,000 seats had leases.

**No capacity credit.** The 30,000-assignment mission stopped after 80 grades covering 129,459,290 examples. The first stop reported in each of 20 worker processes was a caller deadline. The final job reported a lease renewal timeout after 1,517,538 of 1,618,241 checks. It received no grade. The driver counted 9,794 turn timeouts and 66 missed check-ins. There was no complete trace, independent replay or second clock reading from the primary. A lease does not establish that work continued.

The [separate observer](https://github.com/eoisa/isa-harness/actions/runs/52979373080/job/164035200492) completed its tests after an earlier attempt could not establish the clock. The following measurements are diagnostic only. Times are milliseconds.

| Observer | Baseline p95 | First | +600 s | +1,200 s | +1,740 s | Pause CLI | Fence | Last return |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Shared | 0.744 | 29.187 | 26.965 | 45.585 | 61.232 | 61.037 | 9.012 | 921.608 |
| Separate | 1.328 | 1.503 | 1.310 | 1.284 | 1.377 | 21.548 | 8.216 | 970.610 |

The [diagnostic record](results/private-read-choice-stop.json) includes the approved menu, reading receipts, grant decisions, counters and both observers. Run `python3 -B scripts/pair_report.py` after a build to check it alongside the completed runs. The shared observer missed the latency goal at every sample. These records alone cannot identify the cause of the slowdown or attribute it to selection.

## What happened on the larger grid

**No capacity credit.** On 31 December 2026 the [1,024-step run](https://github.com/eoisa/isa-harness/tree/84749f9) tested whether a longer grid would leave enough work throughout the observation. The on-device lead chose the restricted thread policy twice in 1.351 s. Its two calls used 537 input and 104 output tokens. The manifest covered 68,719,476,736 cases across 30,000 disjoint jobs, each limited to 3,600 seconds without retries. The primary reached 25,000 reservations at +17.008 s and 28,000 at +18.644 s.

At 19:54:11 UTC a read-only sample found 27,473 of 27,998 assessed jobs behind the pace needed to finish. The median of all 28,000 live assignments was 64.53%. At 20:11:01 the median was 85.07% with 27,948 behind pace. These provisional counts excluded finished jobs. No activity interval or grade can be reconstructed from them alone.

At 20:15:15 UTC the mission blocked with no remaining leases, zero spend and zero funds held. The retry allowance was zero. Work stopped after 44 grades covering 100,788,564 cases. Each accepted result passed. All 20 pools reported “the caller's deadline elapsed”. The workers logged 27,693 turn timeouts, 0 canceled turns and 85 missed check-ins. Those counters record log events, so adding them does not give a count of lost assignments.

| Service | Idle p95 | Start | +10 min | +20 min | +29 min | Pause CLI | Fence | Return |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Shared | 0.910 | 5.870 | 15.146 | 14.212 | 25.817 | 28.598 | 6.686 | 978.793 |
| Separate | 2.369 | 2.351 | 2.215 | 2.286 | 2.308 | 23.322 | 9.708 | 966.428 |

All times in milliseconds. The [Linux observer](https://github.com/eoisa/isa-harness/actions/runs/53022313422/job/164178262575) stayed within its relative limit in all four samples. The shared service missed all four. Keep these as diagnostic readings. The primary lacked a completed replay and final clock check. Run `make policy-audit` to check the [stopped run](results/private-read-choice1024-stop.json) against its recorded identity and counts.

## Letting the model choose shorter assignments

At 21:34:08.075464 UTC on 31 December 2026 a single owner asked a local model team to choose an evaluation. The [declared profile](https://github.com/eoisa/isa-harness/tree/e83aac0) kept the original 48,547,233,792 examples and split them into 33,600 disjoint assignments. Each had a one-hour deadline. The 20 worker processes could take 1,400 assignments each. That left 5,600 assignments to start as workers became available.

The [first attempt by the Linux observer](https://github.com/eoisa/isa-harness/actions/runs/53040903241/job/164239825110) stopped at 21:27:03 UTC before measuring. It could not obtain a fresh clock reading. The log does not distinguish an HTTP error from a cached response. We reran that job on the original schedule. The [second attempt](https://github.com/eoisa/isa-harness/actions/runs/53040903241/job/164240405277) returned all four samples.

| Service | Idle p95 | Start | +10 min | +20 min | +29 min | Pause CLI | Fence | Return |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Shared Mac | 0.939 | 9.381 | 15.563 | 11.870 | 8.773 | 44.828 | 15.244 | 972.334 |
| Separate Linux | 2.218 | 2.118 | 2.037 | 2.063 | 2.102 | 20.266 | 8.455 | 978.174 |

All times in milliseconds. Each p95 comes from 1,000 reads. The largest slowdowns relative to the quiet measurements were 16.574× on the shared machine and 0.955× on the separate observer. Both pause requests returned within two seconds. Each fenced one worker and accounted for its return.

**The primary job met the activity target.** The two model calls selected the program. The service leased 28,000 slots by +34.195 seconds. Neither selection call, the 862 supervisors, queued jobs nor later offline replay earned any activity credit. Only successful tool jobs making measured progress counted. Work was time-shared on one Mac.

| Workers under a 500 ms progress limit | Fixed window from +150 s through +1,950 s | Full 3,172.593 s including ramp and drain |
| --- | ---: | ---: |
| Minimum active | 27,995 | 0 |
| Time-weighted mean | 27,999.987 | 22,391.957 |
| Peak | 28,000 | 28,000 |
| Time below 25,000 | 0 s | 763.364 s |

The longest accepted gap between completions was 496.572 ms. Recomputing the scheduled window with tighter limits shows how much the definition matters.

| Maximum progress gap | 200 ms or less | 250 ms | 300 ms | 350 ms | 400 ms | 450 ms | 500 ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Minimum active | 0 | 1 | 6,757 | 20,094 | 26,839 | 27,988 | 27,995 |

All 33,600 jobs received grades. The worker pools returned between 1,432 and 1,955 grades each, with zero reported expirations. Every one of the **48,547,233,792** outcomes agreed with the independent reference, covering 2,904,450,200 allows and 45,642,783,592 denials. After shutdown the offline replay repeated all checks successfully. The [smaller units](model-lead.md#shorter-assignments) also raised the aggregate job allowance by 12%. Host load differed between runs. This result cannot isolate a single cause or establish capacity for hosted customers or concurrent model inference.

The [receipt](results/private-read-choice-window/receipt.json), [matrix](results/private-read-choice-window/matrix.ndjson), [activity intervals](results/private-read-choice-window/planned.ndjson.gz), [paired measurements](results/private-read-choice-window/pair.json.gz) and [lead observations](results/private-read-choice-window/checkpoints.json) are pinned. Run `make policy-audit` to validate the records. The audit checks the measurements and archived replay result. Running all the tool comparisons again is a separate, expensive operation. See also [how the lead estimated completion](questions.md#checking-time-estimates).

## A two-process loss during the half hour

Use `loss35000` for a separate experiment. It combines the [56-process reserve trial](uniform-loss.md) and an independent workspace on a second machine. Both hosts use the same named profile, code and UTC second. The first owner chooses between two previously approved programs with a local model. The activity test requires selection of the private read policy and full offline verification of 48,547,233,792 examples across 35,000 jobs, with a 500 ms progress limit.

| Time after scheduled issue | Work |
| --- | --- |
| 150 s after actual issue | Start measuring 25,000 active tool jobs continuously. |
| 300 s after actual issue | Stop the first two 500-slot checker processes. Check both identities and require all 1,000 interrupted leases to show provisional work. |
| 312 s after scheduled issue | The second host requests a pause in its own workspace, checks the return and reads a separate mission 1,000 times. |
| 765, 1,365 and 1,905 s after scheduled issue | Repeat the second host’s 1,000 reads at each point. These follow-ups stay on the original schedule. |
| 1,950 s after actual issue | End the measured window. Wait for all original or replacement jobs to settle and replay every comparison. |

The primary must start within four seconds of the agreed issue time. Score `active`, `shared` and `separate` as in the other two-host runs. Also record `duringLoss`. This field is true only if the remote pause began after both processes stopped and the last assignment returned before the earliest interrupted lease expired. Reserve six seconds of uncertainty at each end of that comparison. A fast workspace response outside those bounds can pass the responsiveness test without demonstrating a timely pause during recovery. The remote workspace cannot pause or inspect the primary mission.

### Workspace latency during the 912-step loss test

The [recovery run](uniform-loss.md#half-hour-recovery-result-on-1-january-2027) began on 1 January 2027. The [Linux job](https://github.com/eoisa/isa-harness/actions/runs/53087801716/job/164392144438) stopped at its initial clock request with HTTP 403. No second-host measurement was available. The primary trial ran as scheduled.

The other workspace sharing the Mac took 37.207 ms to request a pause. Its p95 over 1,000 reads rose from 1.111 ms at baseline to 86.693 ms around the interruption. The next three readings were 76.307, 35.648 and 89.638 ms. This missed the co-located workspace target. The two measurements answer different questions, whether another customer can still pause work and whether their ordinary reads stay responsive.

### When useful work finishes too early

The 912-tick recovery trial at [b593cc4](https://github.com/eoisa/isa-harness/tree/b593cc4) had 24,522 grades by +1,881.695 s. With at most 10,478 jobs still open it could no longer meet the 25,000-worker requirement. Completing the work is useful, but a finished job cannot count toward concurrency.

Use `loss992` for a separate, longer queue of distinct comparisons. The three clock domains expand from 912 to 992 steps. The same 35,000 jobs each cover 1,785,035 or 1,785,036 decisions, about 28.7% more. A worker now needs about 496 decisions per second on average to meet the unchanged 3,600-second limit. Get authorization for that larger input before starting. Use `make policy-loss-992` for the local version. Use the same `loss992` slot on both machines for a paired test.

The fixed window, cutoff, lost processes, retry count, staff checks, activity rule and latency targets all stay in place. No credit for queued work, expired attempts, waits or checks outside the selected grid. Each result refers to its own workload.

For the [60-pool test](uniform-loss.md#what-if-the-progress-margin-is-too-small), schedule `loss30k` on both hosts. It has the same grid and clock as `loss992`. Pairing checks the primary's approved slot count as well as the schedule. An observer record from one trial cannot support the other.

### Recovery with longer assignments

**All 35,000 jobs finished. The minimum fell to 24,323.** At [1c7c459](https://github.com/eoisa/isa-harness/tree/1c7c459) on 1 January 2027, a local lead chose the discussion access check in two model calls. All activity counted during the half hour came from workers running that tool. The 28,000 positions filled within 73 seconds. The fixed window ran from 06:49:11.073164 through 07:19:11.073164 UTC.

| Measure | Result |
| --- | ---: |
| Independent comparisons agreeing with the tool | 62,476,255,232 of 62,476,255,232 |
| Expected allows and denials | 3,738,131,280 and 58,738,123,952 |
| Active workers, minimum / mean / peak | 24,323 / 27,893.684 / 28,000 |
| Total time below 25,000 | 1.339539815 s |
| Minimum with a tighter 450 ms progress cutoff | 12,720 |

The first shortfall began 8.082 seconds into the window, **before** the two processes stopped. At the low point, 27,000 valid assignments were in force. Of those, 1,604 lacked sufficiently frequent progress and 1,073 fell inside the clock uncertainty margin. A second dip in second 627 reached 24,983. Both dips had enough work and assignments available. The final five minutes stayed at 28,000.

The two processes stopped about 300 seconds after issue. The operator saw warnings for both 3.167 seconds before the first expiry. We excluded all 1,000 interrupted attempts from the activity count, discarded 161,696,964 provisional decisions and checked all replacement grades. Other processes took the jobs between 06:52:01.446 and 06:52:14.232 UTC.

The [Linux observer](https://github.com/eoisa/isa-harness/actions/runs/53101921791/job/164436616991) paused its own work after the process loss and received its last return before the first expiry, including both clock margins. At least 27,000 primary tool workers were active throughout that observation. The separate host met its latency targets. The shared host missed all four read targets.

| Service | Idle p95 | First p95 | Second p95 | Third p95 | Fourth p95 | Pause request | Fence | Return |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Shared Mac | 3.628 | 82.749 | 46.706 | 130.030 | 59.015 | 40.451 | 10.632 | 940.851 |
| Separate Linux | 1.566 | 1.634 | 1.460 | 1.591 | 1.533 | 18.193 | 7.448 | 994.370 |

All times are in milliseconds. Each p95 covers 1,000 reads. The two observers used their own schedules. This trial establishes neither sustained capacity under process loss nor the throughput of a hosted model fleet.

Run `python3 -B scripts/pair_report.py` or `make policy-audit` to check the [receipt](results/private-read-extended-window/receipt.json), [matrix](results/private-read-extended-window/matrix.ndjson), [activity trace](results/private-read-extended-window/planned.ndjson.gz) and [paired observations](results/private-read-extended-window/pair.json.gz). The [operator snapshots](results/private-read-extended-window/checkpoints.json) are supplemental. The recount checks the archived evidence. It does not repeat 62 billion comparisons or attest to the original clocks.

## Run the comparison

For [shorter assignments](model-lead.md#shorter-assignments), use `choice33600` on both hosts and `make policy-led-ranges-rehearsal` for preflight. This profile requires a fresh authorization with a larger total work allowance. It keeps both the 912-step grid and the fixed 500 ms progress rule.

For the larger [1,024-step domains](model-lead.md#larger-clock-ranges), use `choice1024` on both hosts and `make policy-led-1024-rehearsal` before choosing a start time. The checker verifies the grid and the model selection route against the named schedule.

For `choice`, prepare the [local model and rehearsal](model-lead.md#check-the-full-menu-before-starting-the-fleet) on the primary Mac before scheduling a slot. The two imports finish before the baseline. Both readings must finish on the original mission clock. The observer receives only a schedule and runs no model. A `window` record and a `choice` record cannot be substituted for each other.

Use two disposable workspaces on separate machines with the same clean source revision. Follow the [local toolchain instructions](../README.md#run-locally). The full primary run and replay are CPU intensive. This is an opt-in test that uses synthetic product data. Use the same literal value of `slot` on both hosts. The start must be less than 15 minutes away and allow time for both baselines.

```sh
slot="reserve/$(( $(date +%s) + 360 ))"
printf '%s\n' "$slot"
```

On the second host, build and start the observer. Use an unused output directory for each attempt.

```sh
go build -trimpath -o .local/bin/isa ./cmd/isa
python3 -B scripts/paired_hosts.py observe "$slot" .local/second --github-clock
```

For the public project, an operator may instead start the second host test manually on the [standard Ubuntu runner](https://docs.github.com/en/actions/reference/runners/github-hosted-runners#standard-github-hosted-runners-for-public-repositories). Check the [billing rules](https://docs.github.com/en/billing/concepts/product-billing/github-actions) for your environment. The manual path in [the test workflow](../.github/workflows/test.yml) is restricted to public repositories on `main`. It runs only the synthetic observer, writes no artifacts or caches, and emits an allowlisted timing record in the public test log. It never runs on a push or pull request. Normal checks are unchanged.

```sh
gh workflow run test.yml --ref main -f slot="$slot"
```

On the primary host, start from the same commit, with the local toolchain on `PATH`.

```sh
export PATH="$PWD/.local/bin:$PATH"
GOMAXPROCS=6 python3 -B scripts/paired_hosts.py primary "$slot" .local/first --github-clock
```

The primary retains a [trial archive](policy-trials.md#recount-the-records) under `.local/first/trial` and records `.local/first/primary.json`. For a manually dispatched observer, take the run ID from the selected test and extract its checked records.

```sh
set -o pipefail
gh run view "$RUN_ID" --log | python3 -B scripts/paired_hosts.py extract .local/peer.json
```

For an observer on a machine you operate, use its `.local/second/peer.json` directly. The next steps check the source digests, mission and plan identities, clock readings, replay totals, raw latencies and stop receipts. A valid measurement can still miss a performance target.

```sh
TRIAL=.local/first/trial/receipt.json
python3 -B scripts/paired_hosts.py combine .local/first/primary.json .local/peer.json "$TRIAL" .local/pair.json.gz
python3 -B scripts/paired_hosts.py verify .local/pair.json.gz "$TRIAL"
```

The code digest covers Go and SQL sources, Go module records, the Makefile and participating scripts. The two binaries can differ by platform. The digest checks consistency and is not an attestation of what ran. Check the source checkout, operator and public test run separately.
