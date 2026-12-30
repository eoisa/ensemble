# Capacity across an owner decision and a worker failure

One synthetic owner started a measured mission with 16 available slots. Three processes each offered 12 workers. The owner had opted in to review increases through 36. Only the scheduler could request the increase. A separate test client used the owner's demo identity to approve the exact terms once the forecast and the three process reports agreed. The harness has no automatic approval path for live deployments.

These are CPU-intensive, independent [invitation checks](matrices.md) on one 18-core Mac. Each worker tests distinct combinations through the WebAssembly checker. The [activity rule](capacity.md) requires verified outcomes and observed progress. A worker can be active while sharing a core. This measures overlapping tool activity, with no inference calls or external writes. It does not show 25,000 simultaneous workers.

The [two-pool trial](paired.md) tests a larger tree and simultaneous loss of 20 jobs. Its short and long windows have different declared minimums from the runs below.

## Thirty minutes through a failure

On December 30, 2026 the team sustained **at least 24 active workers at every instant for 1,800 seconds**. The first run verified all 18,966,528 distinct inputs. The API and test workers then shut down and the driver removed temporary credentials. A fresh process repeated every execution and matched all 36 grades. The second pass took about 85 minutes. A separate V8 execution and ranking calculation agreed on 4,713,408 allowed and 14,253,120 denied outcomes.

| Window | Target | Minimum | Mean | Peak | Time below target |
| --- | ---: | ---: | ---: | ---: | ---: |
| [Declared 30 minutes](results/expansion/planned.ndjson) | 24 | 24 | 35.314 | 36 | 0 s |
| [Entire mission](results/expansion/elapsed.ndjson) | 25,000 | 0 | 34.638 | 36 | 2,315.143 s |

The mission began at 14:26:46.823162 UTC. Its measured interval ran from +20 s to +1,820 s. The [frozen manifest](results/expansion/matrix.ndjson) assigned 526,848 combinations to each of 36 workers. The [receipt](results/expansion/receipt.json) contains the owner decision, process history, second customer's latencies and both counts.

* At +3.044 s the pilot observed the synthetic owner's approval of 36 slots. The original 16 were leased and 20 more jobs fit the forecast. This choice was scripted for the test.
* At +100.414 s the driver killed a process holding 12 jobs. The workers had reported 871,488 ungraded cases. At +122.761 s all 12 jobs had new attempts on the replacement process. None of the interrupted attempts earned activity credit. Of 50 settled attempts, 36 returned accepted job grades, 12 expired and two supervised the mission.
* Worker 26 had a break between credited intervals from 1,089.183504 s to 1,090.205737 s after the measurement began. Both counters removed those 1.022234 s. The longest gap between observations inside any credited interval was 949.104 ms. Activity requires verified progress within one second. These workers shared CPU cores on a single machine.
* A second customer finished 30 onboarding missions. Including polling, median delivery was 2.112 s, p95 was 3.438 s and the slowest took 3.534 s. The one launched during replacement took 1.569 s. These measurements do not establish a production service level.
* This trial used local tools, synthetic data and separate process credentials. It demonstrates the declared 24-worker target. The 25,000-worker demonstration and funded customer trial remain open.

## Short measurement

On December 30, 2026 the team maintained **at least 24 active workers throughout a predeclared 45 seconds**. The highest count was 36. All 1,492,992 distinct checks passed across 36 jobs. Only complete, accepted grades earned activity credit.

| Time after launch | Recorded event |
| --- | --- |
| 0 s | Mission created. The interval started at +20 s and was fixed before execution. |
| 2.016 s | Owner approval observed. The scheduler had reported 16 leased and 20 additional eligible jobs. |
| 30.256 s | The runner killed one of the three worker processes. Across all workers, 153,120 provisional checks had been reported and zero grades accepted. The runner retired the affected process login. |
| 55.591 s | All 12 interrupted jobs were assigned to the replacement. Its process, pool, login and attempt IDs differed from the originals. |
| 65 s | End of the declared interval. |
| 199.306 s | All jobs accepted. The 50 settled attempts include opening and closing the lead, 36 accepted jobs and 12 expired attempts. |

A second customer on a separate process finished an onboarding exercise during recovery in 5.427 seconds including CLI polling. The runner checked that each customer's credentials failed to retrieve the other's mission. The one peer measurement cannot establish a latency distribution.

| Interval | Minimum | Mean | Peak | Below target |
| --- | ---: | ---: | ---: | ---: |
| [Declared 45 seconds](results/expansion-short/planned.ndjson), target 24 | 24 | 26.618 | 36 | 0 s |
| [Full mission](results/expansion-short/elapsed.ndjson), target 25,000 | 0 | 30.470 | 36 | 199.306 s |

The largest gap between credited progress observations was 977.35 ms. The limit was one second. A gap above this limit splits the interval. Any startup, idle time, queue time, supervision and ungraded attempts earn zero credit. A source change, a late decision and self-approval each fail the independent check on the [approval and process record](results/expansion-short/receipt.json).

### What failed first

Two attempts stopped before the scheduled process loss. With 12 CPU-intensive jobs sharing four Go execution contexts per process, the first logged a cancellation with no specific cause. After [adding stop categories](matrices.md#following-an-offline-replay) a second run stopped with an unconfirmed lease renewal. Neither supplied a complete grade. The short measurement allowed 14 Go execution contexts per process to give the controller room alongside 12 active guests. Poll deadlines, lease duration, job checks and progress thresholds stayed fixed. These attempts identify an operational risk. They cannot isolate the cause of the first stop or predict capacity for another machine.

## Reproduce

```sh
# Check the archived plan and grades without starting the service.
make expansion-audit

# Run a fresh short trial with process replacement and independent replay.
make expansion

# Use a 30-minute measurement and recheck all 18,966,528 cases.
make expansion-window
```

The two live commands create a disposable database on the [project's private socket](../README.md#run-locally). They start a loopback API, four initial worker processes and a replacement, and can occupy many cores for an extended period. The longer run admits only the declared matrix, with 36 jobs of 526,848 cases and 12 retries. Each attempt has a 3,600-second limit. The final replay compares up to six groups at a time. Current drivers [stop the service before replay](evaluations.md) and keep their files in a new ignored `.local/corpus-…` folder.

The short archive predates that shutdown change. Its replay ran in a separate process while the idle service still existed. The [audit](../scripts/resilience.py) reconstructs the pending approval in the original field order, checks the policy digest, compares the process ledger and recomputes activity from both exports in Go and Python. A separate [V8 calculation](../scripts/verify-queue.mjs) checks the source bytes and every invitation outcome against an independent ranking rule. The original process loss, machine clock and decision times remain operator-supplied evidence. Reproduction checks consistency. It cannot certify those historical events.
