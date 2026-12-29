# Counting simultaneous work

The engineering target is 25,000 distinct authorized workers performing real model or tool work at once, under one person. The proposed demonstration uses one mission over a continuous 30-minute window and a concurrent small workload in a second customer account. This repository includes a schedule simulator and an offline interval counter. A passing simulation or recount alone cannot certify live capacity.

## Run the schedule experiment

```sh
.local/bin/isa capacity simulate --scenario all
.local/bin/isa capacity simulate --scenario one-pool-lost --trace
.local/bin/isa capacity recount --trace examples/intervals.ndjson
```

All commands work offline without a configured server. The first command emits one JSON object per scenario. The simulation uses 35,000 logical residents, 14 pools, two provider assignments, integer-second start offsets from a PCG with seed 29 and a 1,800-second window. Each period contains 30 seconds of hypothetical model work, 18 seconds of hypothetical tool work and 12 idle seconds. One seed gives the following reproducible results.

| Synthetic schedule | Minimum | Mean | Peak | Seconds below 25,000 |
| --- | ---: | ---: | ---: | ---: |
| Staggered | 27,916 | 28,000 | 28,098 | 0 |
| Synchronized starts | 0 | 28,000 | 35,000 | 360 |
| Loss of one pool | 25,921 | 26,000 | 26,084 | 0 |
| Loss of two pools | 23,898 | 24,000 | 24,102 | 1,800 |
| One provider lost halfway through | 13,921 | 21,000 | 28,098 | 900 |
| 25% of workers revoked halfway through | 20,920 | 24,500 | 28,098 | 900 |
| Replayed observations for half the workers | 27,916 | 28,000 | 28,098 | 0 |
| Unusable evidence for 20% of workers | 22,322 | 22,400 | 22,485 | 1,800 |

This checks assumptions about scheduling and accounting. It performs no inference, database work, tool execution, billing or physical concurrency test. The PCG experiment is separate from the [original sizing analysis](design/capacity.md). Run `isa capacity simulate --help` to vary the settings.

## Recount supplied evidence

The first line of the [sample](../examples/intervals.ndjson) freezes the tenant, workspace, principal, mission, number of assignments, required concurrency, window duration and maximum permitted gap. Each following line contains a distinct assignment under the same sponsor, with attempts in increasing lease-generation order. Even an assignment with no observations needs a record. Each attempt binds a worker to a role, grant time and earliest deadline, revocation, cancellation or finish. Include all replacements. Relative times use signed nanoseconds from the predeclared start of the window.

An independent collector must derive each interval from trusted provider or runner records. Split spans across excessive gaps before exporting them. The counter rejects unknown assignments, duplicate assignment IDs, malformed fields, mixed owners, inconsistent attempt order and a record count differing from the manifest. Each interval needs an explicit clock uncertainty and maximum telemetry gap.

* Only `worker` attempts can contribute. Eligible evidence types are `stream_output`, `provider_execution`, `runner_cpu`, `runner_io` and `test_progress`. Opaque queued requests, waiting, coordinators and missing evidence get no credit. The collector must exclude artificial waits and duplicate work.
* Every grant ends when superseded. Clip each observation to the authorized interval, shrink both ends by the clock uncertainty, then intersect with the window. Union all intervals per worker. If model and tool evidence overlap for a worker, the model category receives the shared time.
* Evaluate every half-open interval using coalesced endpoint changes. `belowTargetNs` records all time below the target, including subsecond dips. `--trace` adds the exact minimum within each second. In the example, one nanosecond without a worker fails the continuous overlap check.
* The tool labels arbitrary files `supplied_records_unverified`. It cannot authenticate their origin, independently determine task value or verify that omissions and duplication were caught at collection time. Protect source records and the precommitted job manifest separately. Only the diagnostic overlap predicate is computed here.

Before making a capacity claim, meet the [acceptance criteria](design/capacity.md#what-a-capacity-test-report-must-include), including approved customer limits, unique useful work, quality outcomes, second-customer control latency, stop, recovery, cost reconciliation and independent review. Exact provider execution evidence is currently unavailable from the nonstreaming gateway. Its in-flight reservations earn no active-worker credit.
