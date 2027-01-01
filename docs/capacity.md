# Counting simultaneous work

The engineering target is 25,000 distinct authorized workers performing real model or tool work at once, under one person. The proposed demonstration uses one mission over a continuous 30-minute window and a concurrent small workload in a second customer account. This repository includes a schedule simulator and an offline interval counter. A passing simulation or recount alone cannot certify live capacity. The [35,000-job local evaluation](evaluations.md#one-full-local-run) peaked at 11 workers and missed the planned target throughout.

The [measured local half hour](policy-trials.md#a-half-hour-with-half-second-evidence) stayed at or above 27,995 concurrent policy checks with a 500 ms progress gap on a single machine. Over the full run including ramp and tail, it spent 378.927 seconds below target. Both passes matched all 48,547,233,792 synthetic inputs. An [earlier run](policy-trials.md#a-half-hour-above-25000) used a one-second limit. The other workspace missed its latency target. No provider calls contributed to the result.

[Input matrices](matrices.md#measure-sustained-work) let a protected evaluation do more than 96 checks per assigned worker. The original upper bound of 35,000 single-page jobs at six seconds each permits at most 210,000 worker-seconds. The 25,000-worker demonstration requires at least 45 million. Longer jobs remove that particular constraint. They still require enough independent work, real execution capacity and evidence coverage across the window. The [four-process interruption drill](processes.md#full-interruption-drill) reached a measured peak of 20. A [separate sustained run](matrices.md#a-measured-half-hour) kept four distinct tool workers active throughout a predeclared 30-minute window. Both remain far below the engineering target.

A [paired observation on separate hosts](two-hosts.md#a-complete-half-hour-on-two-hosts) held a minimum of 27,998 for the full 30 minutes under the same 500 ms rule. The independent replay matched all 30,000 jobs. A separate Linux observer stayed within its service limits in all four samples. The workspace sharing the primary Mac exceeded the relative latency limit throughout those samples. This is evidence for one synthetic workload.

## Size a proposed workload

The sizing command reads a deployment file and a workload on the local machine. This example uses a fictional issuer, placeholder model names and synthetic account limits. Every rate is an assumption. No credential lookup, network connection or PostgreSQL service is needed.

```sh
.local/bin/ensemble capacity plan --config examples/sizing/accounts.json examples/sizing/load.json
```

The [workload](../examples/sizing/load.json) has 14,000 analysts and 3,500 researchers sharing one account. The remaining 17,500 reviewers use another. Each makes one call in a synchronized wave every minute for 30 minutes. The estimate uses 6,000 input and 500 output tokens per call. The reservation calculation uses the [configured maxima](../examples/sizing/accounts.json) of 8,000 and 1,000. Both examples price a million input tokens at $2 and a million output tokens at $10.

| Check | Requested | Limit | Shortfall |
| --- | ---: | ---: | ---: |
| Model charges at assumed usage | $17,850 | $24,000 | $0 |
| Model charges at maximum usage | $27,300 | $24,000 | $3,300 |
| First account, concurrent calls | 17,500 | 16,000 | 1,500 |
| First account, reserved tokens per minute | 157,500,000 | 150,000,000 | 7,500,000 |

The command offers a smaller plan when feasible. It tries a common fraction of each role, rounded down with a minimum of one person or worker per listed role. It searches integer steps up to the original total. For these numbers, 12,307 analysts, 3,076 researchers and 15,384 reviewers fit the conservative test. Their combined maximum is $23,998.26. This preserves the approximate requested mix. Changing role ratios could yield a different total.

To size a deployment, use its `ENSEMBLE_CONFIG` or pass `--config`. Copy the workload file and select the exact tenant, workspace and role names. Set `minutes` between 1 and 1,440, positive per-call token assumptions, and `missionBudgetMicros` in integer microdollars. The effective budget uses the lower of the mission and workspace ceilings. Cost is rounded up to a microdollar per call. The output encodes dollar amounts as decimal strings to preserve precision.

The plan assumes unused accounts, no previous spend and each wave finishing before the next. Include any lead and coordinator calls in the input if they share the wave. Omitted work, tooling, retries and hosting are outside the total. The suggested approval path still needs an eligible workspace and a fresh human decision at each step. Sizing grants no authority. Use the [live forecast](control-drills.md#preview-an-increase) to check existing reservations and the next ready assignments.

## Recount one real local mission

On-device runs use the [llama.cpp server](https://github.com/ggml-org/llama.cpp/blob/master/tools/server/README.md) over a private Unix socket. Use `make start-device` and start an on-device mission. Open its **Activity** tab to see the peak, time-weighted average and distinct workers with eligible output. Use **Update activity measurement** to refresh an open running mission. This view counts settled turns whose actions passed the control service. Current in-flight work is excluded.

`ensemble activity MISSION_ID` reads the same summary. After delivery, cancellation or archival, the mission owner, an administrator or a security reviewer can export the current revision. Save the export within the customer boundary. It contains internal tenant, workspace, owner, mission and assignment identifiers.

```sh
ensemble intervals MISSION_ID > .local/work.ndjson
ensemble capacity recount --trace .local/work.ndjson
```

The API exposes `GET /v1/missions/{id}/activity` and `GET /v1/missions/{id}/intervals?after={marker}`. The latter returns a stable mission manifest, revision and at most 64 assignments per page. Missing or withdrawn sources disable both reads. Every task appears, including those with no recorded intervals. Only attempts with closed observations are included. Empty assignments, unsampled attempts, unknown or invalid returns and interrupted streams earn no credit. The export can reproduce this diagnostic count. It cannot establish independent completeness of a predeclared test.

The adapter timestamps complete, nonempty output deltas with the worker process's monotonic clock. The service brackets a database timestamp on dispatch and another at settlement. It maps arrivals to offsets from mission creation, splits on gaps over one second, and shrinks both ends by the sum of both clock-read uncertainties, the absolute elapsed-time difference across the clocks, an extra millisecond and 100 parts per million of the local elapsed time. A missing bracket, more than one second of uncertainty, a backward jump or more than 192 segments drops the observation. This is a conservative estimate. Buffering and unseen clock changes can still bias it. The system observes delivery of output, without access to the provider's execution clock.

Only successful, permission-checked turns can add measurements. Receipt digests deduplicate replays within a workspace. Observations commit with the corresponding task and expense. Earlier completed work stays historical after a pause. A result returned after loss of authority receives no credit. Lead and coordinator streams can have timing records but never count as workers. The server records only timing and associations in this table. It leaves out content and raw provider IDs. A zero for older or deterministic missions can reflect a lack of instrumentation.

### Protected test progress

The [on-device invitation checker](../examples/invitecheck/main.go) signals the host immediately after each test completes through the single integer WebAssembly import `ensemble_checker.completed`. Only the pinned checker calls this function. The JavaScript under test receives no clock or progress function. The [host callback](../internal/sandbox/progress.go) records its own monotonic timestamps. See the [Go Wasm import contract](https://pkg.go.dev/cmd/compile#hdr-WebAssembly_Directives) and [wazero host functions](https://pkg.go.dev/github.com/tetratelabs/wazero#HostFunctionBuilder).

Both the baseline and candidate must provide the exact ordinal sequence from one to the returned check count with at least two checks, equal suite sizes and valid checker outputs. The service measures each run separately between observed completions. It applies the same timing uncertainty and gap limits as for model output. Reading files, compiling the module, reaching the first completion, the time between runs and settling the receipt receive no credit. A checker that returns an actual failing verdict may have done measurable work. Invalid results, duplicate or overlapping sequences, stale returns and mixed model and tool records receive no credit. The candidate artifact ID deduplicates replayed checks.

For a connected WASI profile, only enable `"testProgress":true` after separately reviewing the pinned module, its test independence and the location of each progress call. Existing checkers continue to work without emitting timings. A counter based on test progress assumes the trusted harness reports completed work faithfully. It cannot prove uninterrupted CPU residency between events. The offline evidence type is `test_progress`. The dashboard and `ensemble activity` expose both mean model and tool occupancy. Local deterministic exercises that lack this instrumentation may show zero measured activity.

For [CEL matrices](policy-checks.md), the dedicated checker records progress **after** the proposed policy returns a Boolean and the checker compares it with the table. The authenticated worker binds this result to one issued job. Authority checks, parameter parsing, time waiting for the first comparison, collection of completed grades and database settlement cannot start a progress interval. An interval can still include a scheduling gap. New policy plans set the limit to [500 ms](policy-trials.md#a-half-second-limit). Historical one-second plans retain their original limit. On time-shared hardware, report this as concurrent progress under that rule. Physical cores and simultaneous provider executions are separate quantities. The [policy trials](policy-trials.md) include completed tests up to 26,000 slots, failures during ramp and settlement, an independent recount and sensitivity to stricter progress rules.

The average includes the entire elapsed mission window, from creation through the observed end, up to 24 hours. Results describe the current revision. An objective change can therefore leave earlier time at zero. The default historical diagnostic has no fixed start delay. Use a planned window to set the clock in advance.

A [dedicated matrix checker](checker-process.md) sends independent monotonic offsets. The controller adds a margin for the uncertain start and end across that process boundary. Receipt of a page, a lease renewal and child startup do not extend the observed interval. The [two-pool interruption trial](paired.md) includes two complete misses and a passing minute.

## Declare a window before work starts

Open **Practice run → Measure activity over a fixed window**. Choose the simultaneous worker target, delay from creation and duration in seconds. You can also use the CLI. This example starts a short on-device investigation with the same model and checker as the onboarding exercise.

```sh
ensemble run --device --forum --change --measure 1 --after 2 --seconds 5 "Make onboarding better."
ensemble activity --planned MISSION_ID
ensemble intervals --planned MISSION_ID > .local/planned.ndjson
ensemble capacity recount --trace .local/planned.ndjson
```

Replace `MISSION_ID` with the returned ID. The last two commands require a terminal mission. Omit `--planned` for whole-mission statistics. The corresponding API takes `"measurement":{"target":1,"afterSeconds":2,"durationSeconds":5}` in the creation request and `?window=planned` on both reads. It has no endpoint for editing a declaration, backdating one, or asking for the best interval.

| Field | Accepted values | Meaning |
| --- | ---: | --- |
| `target` | 1–25,000 | Required workers at every instant |
| `afterSeconds` | 0–3,600 | Delay from database creation time, including admission and approvals |
| `durationSeconds` | 1–1,800 | Full interval evaluated, including idle time |

For the proposed scale test, use 25,000 workers and 1,800 seconds with an explicitly chosen delay. Choosing these numbers never opens a worker slot, starts additional calls or approves an increase. A human with fresh credentials declares the window in the same transaction that creates the mission, before the lead starts. A zero delay includes startup time, normally with zero qualifying workers.

The plan digest covers the scoped owner and mission, creation timestamp, revision and generation, time limits, original mission settings and a checksum of the source and aggregates. The immutable audit event `activity.planned` records the digest. The service checks that original entry at each read. A changed objective or revoked generation, including pause and resume, invalidates the plan. Authorization checks and evidence holds still apply.

The **Activity** tab separates **Planned window** and **Whole mission**. During scheduling, counting and settlement, the planned score is provisional and all time without settled observations counts as zero. A mission ending early keeps the whole denominator. An incomplete delivery cannot pass the operational test. `meetsOverlap` is only the timing predicate. Relative times in planned exports use the declared start. Work that began during the delay can therefore have negative offsets. The counter validates the plan and all assignment bindings and clips intervals only after clock adjustment. Keep the original plan ID and records separately for audit. Checksums do not authenticate a file against malicious replacement.

In one local run with the exact settings above, the mission completed with 84/84 checks, 14 model calls and one test attempt. The planned five seconds had a peak of two workers and a minimum of zero. It fell short of even one continuously observed worker for 2.472246982 seconds. The terminal export reproduced the online summary. These timings depend on local execution. This example demonstrates a failed overlap test alongside a successful patch.

The plan fixes the clock and original input. In ordinary missions, the lead can still discover tasks during work. The resulting list includes every assignment in the revision, including empty ones. For a fixed inventory, use [protected evaluations](evaluations.md). A plan in that mode binds the declared work, case count, original program and checker before the first assignment. `ensemble capacity recount --plan-id PLAN_ID --corpus SOURCE.ndjson TRACE.ndjson` checks job identity against that file. `ensemble corpus replay` also checks the returned grades with fresh execution. The [full acceptance report](design/capacity.md#what-a-capacity-test-report-must-include) still needs external evidence of appropriate work, complete collection and operating conditions.

### Find a shortfall

Open **Activity → Planned window → Inspect by second** after a complete or early finish. The view starts at the first second with a shortfall, or at the first second containing the peak. Step forward, use the slider or jump to the next affected second. The readout shows the minimum and peak count and how long the count was below the target, down to one nanosecond. On a long run each bar combines seconds and keeps both extremes. Even one shortfall in that group marks the whole bar. Each readout still covers just the selected second.

If a completed policy run misses its target, **What limited the count?** reports times for the full planned window. First it counts when too few jobs were left to hit the target. Then it counts when enough jobs remained but too few of their final assignments overlapped. Any remaining shortfall had enough overlapping assignments and insufficient verified progress. The three times cover the entire shortfall exactly once. Moving the slider changes only the single-second readout.

Choose **Whole mission** to inspect observed work outside the planned window. This view needs at least one eligible interval and has no agreed target. A partial last second covers just the observed duration. While a mission is running, refresh for newly settled work.

`ensemble activity --planned --timeline MISSION_ID` requests the same series. Drop `--planned` for whole-mission timing. Use `GET /v1/missions/MISSION_ID/activity?window=planned&trace=seconds` with the same authorization as the summary. Without `trace=seconds` the summary stays compact. No per-worker identifiers are added.

To inspect a saved export offline, use `ensemble capacity recount --timeline --corpus INPUT.ndjson --plan-id DIGEST PLANNED.ndjson` with the independent input and original plan ID. The output under `result` includes the same timing fields. Keep using `--trace` for minima alone. For completed policy evaluations with a miss and one recorded final assignment per job, `shortfallLimits` holds `tooFewJobsNs`, `tooFewGrantsNs` and `tooLittleProgressNs`. An absent breakdown means unavailable or inapplicable. See [policy checks](policy-checks.md) for what the evidence establishes.

For a second staging workspace, add `--quiet-reads QUIET.json --busy-reads BUSY.json` to the planned corpus recount. The [observer comparison](peer-latency.md#check-overlap-against-a-saved-activity-window) checks the latency limits and recounts the active workers over the padded sample and the full window.

Each array in `summary` starts at the beginning of that window. Index `i` covers times from `i` seconds inclusive to `i + 1` seconds exclusive, clipped at the window end.

| Array | Value |
| --- | --- |
| `perSecondMinima` | Lowest observed number of active workers in that second |
| `perSecondPeaks` | Highest simultaneous count, with each worker counted at most once |
| `perSecondBelowTargetNs` | Nanoseconds below `window.target`, including unobserved time |

For a whole mission the API still reports time below the standard reference of 25,000. Only the original planned window can certify a declared target. Preserve the plan, source records and an independent recount for a capacity claim. This view uses the same server evidence as the headline.

### How strict can the progress limit be?

Use the original input, saved plan ID and complete export. This optional diagnostic also works with `--timeline`, offer verification and the other workspace's read samples.

```sh
ensemble capacity recount --gap-analysis --corpus INPUT.ndjson \
  --plan-id "$plan_id" PLANNED.ndjson | jq '{declared:.result.minimumActive, progressGaps}'
```

`progressGaps.wholeSpanBounds` shows minimum active workers and total time below target when the maximum allowed progress gap is reduced to 25%, 50%, 60%, 70%, 80%, 90% and 100% of the declared limit. Ties at a limit count. The final row must agree exactly with the primary recount.

For a successful overlap only, `targetSupport.tightest.maxGapNs` gives the smallest integer gap that supports the target throughout the original window. `firstMissWithOneNsLess` is the first offset that would lose coverage with one nanosecond less tolerance. A zero limit needs no such witness. When the original target fails, `targetSupport` is absent. The command never relaxes the plan or lowers its target.

This is a **lower bound** on active workers at a shorter limit. The export only provides the maximum gap across each interval. If a single gap is too large, the analysis discards that whole interval. Another eligible interval for the same worker can still count. The calculation reuses the lease cuts and clock uncertainty from the original measurement and merges overlapping activity for each identity. It makes no claim that a process occupied a physical core throughout that interval.

For example, the [lead-selected run](policy-trials.md) with a 27,995 minimum supports the target down to 383,809,916 ns by this measure. One nanosecond less would first miss at +1,121.966051698 s. The [separate-host run](two-hosts.md) with a 27,998 minimum supports 403,796,291 ns, then first misses at +1,463.919823239 s. With a 400 ms limit the two lower bounds are 26,839 and 24,520, respectively. Neither calculation changes the recorded 500 ms limit. The earlier failed interruption trial has no supporting cutoff.

## Run the schedule experiment

```sh
.local/bin/ensemble capacity simulate --scenario all
.local/bin/ensemble capacity simulate --scenario one-pool-lost --trace
.local/bin/ensemble capacity recount --trace examples/intervals.ndjson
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

This checks assumptions about scheduling and accounting. It performs no inference, database work, tool execution, billing or physical concurrency test. The PCG experiment is separate from the [original sizing analysis](design/capacity.md). Run `ensemble capacity simulate --help` to vary the settings.

## Recount supplied evidence

The first line of the [sample](../examples/intervals.ndjson) freezes the tenant, workspace, principal, mission, number of assignments, required concurrency, window duration and maximum permitted gap. Each following line contains a distinct assignment under the same sponsor, with attempts in increasing lease-generation order. Even an assignment with no observations needs a record. Each attempt binds a worker to a role, grant time and earliest deadline, revocation, cancellation or finish. Include all replacements. Relative times use signed nanoseconds from the predeclared start of the window.

An independent collector must derive each interval from trusted provider or runner records. Split spans across excessive gaps before exporting them. The counter rejects unknown assignments, duplicate assignment IDs, malformed fields, mixed owners, inconsistent attempt order and a record count differing from the manifest. Each interval needs an explicit clock uncertainty and maximum telemetry gap.

* Only `worker` attempts can contribute. Eligible evidence types are `stream_output`, `provider_execution`, `runner_cpu`, `runner_io` and `test_progress`. Opaque queued requests, waiting, coordinators and missing evidence get no credit. The collector must exclude artificial waits and duplicate work.
* Every grant ends when superseded. Clip each observation to the authorized interval, shrink both ends by the clock uncertainty, then intersect with the window. Union all intervals per worker. If model and tool evidence overlap for a worker, the model category receives the shared time.
* Evaluate every half-open interval using coalesced endpoint changes. `belowTargetNs` records all time below the target, including subsecond dips. `--trace` adds the exact minimum within each second. In the example, one nanosecond without a worker fails the continuous overlap check.
* The tool labels arbitrary files `supplied_records_unverified`. A verified corpus or independent replay changes the label to show which additional evidence was checked. It cannot authenticate their origin, independently determine task value or verify that omissions and duplication were caught at collection time. Protect source records and the precommitted job manifest separately. Only the diagnostic overlap predicate is computed here.

Before making a capacity claim, meet the [acceptance criteria](design/capacity.md#what-a-capacity-test-report-must-include), including approved customer limits, unique useful work, quality outcomes, second-customer control latency, stop, recovery, cost reconciliation and independent review. In-flight reservations alone earn no credit. For provider routes with opt-in [streaming](connected.md#streaming-output), the gateway times text arrivals. It cannot certify which device or remote process was active at any instant.

## Keep the recount usable under load

An early run finished all 37,872 turns and then hit the 15-second database statement limit on the settlement count. A cold PostgreSQL join could repeatedly visit the same history. The current reader intersects settled attempt IDs with issuance IDs for the same tenant, workspace, mission and revision. It folds the separate process, expense, grade and observation records by attempt before grouping by executor. Time spent waiting for a receipt cannot create another worker.

The interval reader first bounds the task IDs in the requested page. Its general path reads only observations inside that ID range, retaining tasks without observations and dropping any orphan. The protected evaluation path matches the exact task and attempt to the grade. A supervisor reads at most its 40 children and one overflow row before ordering them by registered range. A page index must not turn a parent lookup into a full mission scan.

`make scale` checks both full and 65-assignment reads against 35,000 synthetic observation records with a generic plan. It includes stale, missing, mismatched and unsettled records. The test counts rows read under workspace policies. `make cascade` independently reconstructs all 35,000 expected results and receipts after an actual workflow completes. These tests measure accounting work. Their synthetic records do not count toward the concurrency objective.

### The first receipts on a connection

A [Linux run](https://github.com/eoisa/ensemble/actions/runs/52744811414) hit the 15-second database statement timeout before the receipt recount. Loading the fixture in groups of 32 exposed the cost. The [next run](https://github.com/eoisa/ensemble/actions/runs/52748093039) read 107,210 rows through task creation and 612,799,710 through observation insertion. Observation insertion alone took 51.78 seconds. All 35,000 observations use the ordinary four foreign keys.

The [growth test](../internal/core/activity_scale_test.go) reproduces the failure mode on a small, freshly analyzed workspace. It inserts two receipts before the rest on one connection using [generic query plans](https://www.postgresql.org/docs/16/runtime-config-query.html#GUC-PLAN-CACHE-MODE). PostgreSQL's [foreign key checks](https://github.com/postgres/postgres/blob/REL_16_STABLE/src/backend/utils/adt/ri_triggers.c) look up the referenced rows. With sequential scans enabled, a PostgreSQL 17 run had already read 8,407,047 task rows and 8,402,949 exposure rows by receipt 4,098. PostgreSQL 16 exhibited the same problem. The original CI record did not capture the per-table breakdown.

Single and grouped worker settlements now both set [planner preferences](https://www.postgresql.org/docs/16/runtime-config-query.html) for indexed lookups inside the return transaction. A new connection sees those preferences before its first receipt. Both versions loaded all 35,000 records in the dedicated growth test with 247,269 cumulative row reads. The test restores ordinary planner settings before recounting. `make scale` runs this case in a fresh database and the original burst in a separate database after its other drills. The fixture fails above 350,000 reads even when every statement finishes on time.
