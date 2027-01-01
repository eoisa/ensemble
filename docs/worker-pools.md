# API and worker processes

`ensemble serve` starts the API with in-process workers by default. An API-only process can accept, pause and inspect missions while every worker is offline. Execute work separately with `ensemble worker`. All processes share a PostgreSQL database and the same approved workspace definitions. Give each pool only the workspaces and credentials it is approved to handle.

For a dedicated process, follow [Bind a process to one workspace](database-identity.md). Set `ENSEMBLE_POOL_LOGIN` to the approved database login and use a single-workspace configuration. Run `make isolation` to test two separate logins, retirement and replacement.

Each worker process gets its own [workspace-specific ID](processes.md). Run `make fleet` to interrupt a dedicated worker mid-evaluation, retire its login and verify the replacement's grades with an independent replay.

Worker pools use [bounded heartbeat groups](staggered-renewals.md) for running assignments. Renewing a lease does not establish work or extend the mission deadline.

## Check the worker processes

In **Workspace → Worker check-ins**, administrators and security reviewers can check which processes reported to this workspace recently. Use **Inspect check-ins** to match a process ID to the [attempt ledger](processes.md). The API is `GET /v1/fleet?after=EXECUTOR_ID`. Run `ensemble fleet` for the first 16 entries, then `ensemble fleet EXECUTOR_ID` using `next`. Every page includes the totals for the full workspace at the time of that read. Refresh the first page to see newly started processes.

| Field | What it counts |
| --- | --- |
| `recent` | Processes that reported within 30 seconds in the current deployment |
| `quiet` | Processes last heard from 30 seconds to ten minutes ago |
| `exclusiveSlots` | Configured slots in recent processes bound to only this workspace |
| `sharedSlots` | Configured slots in recent processes that can also serve other workspaces |
| `assigned` | Dispatch callbacks assigned here in those samples, including planning, waiting for a model, verification and publication |

A process may share a database login while serving one workspace. Conversely a process serving several workspaces can count its configured capacity in each. Avoid summing shared slots across workspaces. Only this workspace’s assignments appear in its reports. An API-only replica contributes no slots.

A zero count can indicate no workers, a lost database connection or a blocked scheduler. A check-in can still appear for 30 seconds after a crash or revocation. A change to deployment version or restore incarnation excludes the previous samples immediately. Work authorization always uses current permissions. These counts cannot establish availability, billable usage or simultaneous useful work. Use [activity and the interval ledger](capacity.md) for observed overlap.

The scheduler takes an initial sample and then one roughly every nine seconds, including while its slots are occupied. A bounded background queue drops old samples. Writes have a three-second deadline and use a database timestamp. A missed check-in cannot authorize a task or wake workers. The browser refreshes while the workspace is visible and clears old details on failed reads. Processes remove up to 16 expired records per new report. A workspace without workers can retain expired rows until another process reports.

[Migration 041](../internal/core/migrations/041_worker_checkins.sql) applies PostgreSQL [row policies](https://www.postgresql.org/docs/17/sql-createpolicy.html) and [column permissions](https://www.postgresql.org/docs/17/sql-grant.html) to the samples. A dedicated login can only report against its own active pool tag. The service derives a different process ID for each workspace. The public readiness probe, model inputs and event feed receive no process reports.

An optional [separate matrix checker](checker-process.md) lets a dedicated worker renew leases and receive stops while its child evaluates [CEL policies](policy-checks.md) or JavaScript. The [two-pool interruption test](paired.md) exercises the process boundary.

### Find missions without a reporting worker

Open **Worker check-ins** or use `ensemble fleet --check` from a linked administrator or security reviewer terminal. The command prints just the observation time, window, split flag and demand. It exits unsuccessfully if either active stage lacks a corresponding report or if the check cannot be verified. No process names, mission IDs, goals or customer records appear in the summary. An older server that lacks these counts cannot produce a successful terminal check.

| Field in `demand` | Meaning |
| --- | --- |
| `running` | Missions in the running state, including work waiting for capacity |
| `publishing` | Missions in the publishing state, including writes awaiting confirmation |
| `cap` | Count limit per stage. A result equal to the limit means at least that many. The current limit is 100. |
| `taskGap` | At least one running mission and no recent task worker |
| `publisherGap` | At least one publishing mission and no recent publisher |

In a combined deployment a worker reports for both stages. A split publisher can report while every task worker is unavailable. A missing publisher can also strand a mission after the code passes verification. A positive report proves neither capacity nor progress. The check is per workspace. It does not wake workers, expire assignments, authorize another call or change the [owner's queue](attention.md).

If a gap appears, check process startup, the deployment revision, database access and the configured role. For publishing, verify that the approved private examples are still mounted at the configured path before restoring the worker. Inspect the [publication record](publication-trace.md) before considering any repeat action. A missing check-in alone cannot establish whether a request reached the provider.

#### Read cost with 35,000 past missions

The `make scale` exercise reads the process summary and the same three queries used by the scheduler and publisher. On a local PostgreSQL 17 database with a generic plan, the first idle summary visited 70,000 mission rows. Each of the three work queries visited another 35,000. With [migration 065](../internal/core/migrations/065_active_stages.sql), all four visited zero mission rows for the same idle case. With 500 running and one publishing, the warning visited 101, the scheduler 500, the publication probe one and the publisher one. The counts come from [transaction-local table statistics](https://www.postgresql.org/docs/17/monitoring-stats.html#MONITORING-PG-STAT-ALL-TABLES-VIEW). They exclude index traversal and worker reports.

The two [partial indexes](https://www.postgresql.org/docs/17/indexes-partial.html) use the exact running and publishing conditions. They add write work when a mission changes. Plan the migration during a maintenance window. Ordinary [index creation](https://www.postgresql.org/docs/17/sql-createindex.html) can block mission writes while it scans existing records. No role, policy or grant changes.

## Stopping an in-flight call

A committed pause, stop or freeze invalidates the affected grants in PostgreSQL. A stale result cannot advance that mission. A second mechanism tries to end expensive work early, even when the API and worker have no shared memory or broker.

* While a real adapter is busy, the [worker](../internal/execution/revocations.go) checks the active generations for that workspace every 750 ms. Calls sharing a generation and phase use one entry. With 500 assignments for one mission, the query checks a single mission. The worker checks up to 512 entries per query and shares a two-second deadline across all pages. A failed page cancels every remaining call in that snapshot. Explicit revocations take precedence. An idle process does no cancellation polling.
* The [read](../internal/core/revocations.go) checks the deployment and workspace, the mission phase, revision, generation and expiration. A missing mission, revoked generation, frozen workspace, read failure or two-second read timeout signals cancellation on the calls present at the start of the check. Later calls have their own cancellation handles. A failed read can interrupt legitimate work. The scheduler treats uncertain receipts conservatively.
* A poll only requests cancellation. It cannot grant permission or renew an assignment. The normal preflight, 10-second renewal, receipt checks and per-request publication constraints still apply. A provider might finish or charge a cancelled request. An accepted write can still become visible after a pause. Never infer that a disconnected socket reversed a remote action.
* A known late charge still settles. The result is discarded. A missing receipt keeps its maximum reservation. An uncertain GitHub effect requires read-back. Follow the [connected service runbook](connected.md#provider-waits-and-hard-limits) before resuming.

`TestWatchBoundary` checks cross-customer isolation, pause and immediate resume, publication, expiry and malformed input. `TestWatchCoalescing` runs 500 calls, a concurrent replacement, a second customer and a delayed response with a virtual clock. `TestInFlightRecall` uses two PostgreSQL pools without notifications. Its synthetic adapter returns a known late charge. `TestPauseInterruptsHTTP` sends a model-shaped request with a synthetic key to a loopback TLS server, waits until the server has read it, then pauses from the second pool and observes the disconnect. It requires exactly one request and the entire outstanding reservation. Run `make test` to repeat these checks.

## Local exercise

Run `make setup` first. In the first terminal, start an API without a worker. Stop any previous listener on this checkout's port first.

```sh
eval "$(scripts/db env)"
unset ENSEMBLE_ADMIN_URL
ENSEMBLE_API_ONLY=1 .local/bin/ensemble serve
```

In a second terminal, start a worker with four execution slots. Repeat the command in another terminal for an independent pool.

```sh
eval "$(scripts/db env)"
unset ENSEMBLE_ADMIN_URL
ENSEMBLE_WORKERS=4 .local/bin/ensemble worker
```

Submit a mission from the console or the CLI. The scheduler checks the database periodically, so there is no broker dependency. Stop either process with Ctrl+C. A crash can leave a paid request unresolved. A replacement has to follow the same lease and billing checks.

## Optional JetStream notifications

Set `ENSEMBLE_NATS_URL` in all processes. Use `nats://127.0.0.1:4222` only in the local demo with a loopback-only broker running JetStream. Connected deployments require an approved `tls://` endpoint and a path to a NATS credentials file in `ENSEMBLE_NATS_CREDS`. Keep credentials outside URLs and the checkout.

| Variable | Default | Scope |
| --- | --- | --- |
| `ENSEMBLE_NATS_NAMESPACE` | `primary` | Dedicated stream and subject for one deployment. Use a distinct NATS account for a distinct trust boundary. |
| `ENSEMBLE_WORKER_GROUP` | `default` | A shared durable pull consumer. Give different workspace partitions separate groups. |
| `ENSEMBLE_NATS_REPLICAS` | `1` | Use `3` with an appropriately provisioned cluster. All participants must agree. |
| `ENSEMBLE_WORKERS` | `8` | Concurrent execution slots per worker process, from 1 to 512. The only exception is a [dedicated policy checker](checker-process.md#larger-policy-pools). The workspace, owner, mission and customer account caps still apply. |
| `ENSEMBLE_API_ONLY` | `false` | When true, `ensemble serve` needs no model or GitHub private keys. Workers do not need the interactive OIDC secret. |

Every producer or consumer needs permission to bind the stream `ENSEMBLE_<namespace>` for subject `ensemble.<namespace>.work`. Worker processes bind consumer `workers_<group>`. Use a dedicated account with the necessary stream and consumer creation, pull, reply, acknowledgment and publish permissions. Reject conflicting existing stream definitions. The stream retains at most one hour or 64 MiB of hints. The 3-minute broker deduplication window is a traffic optimization. See the upstream [JetStream pull consumer guide](https://docs.nats.io/learn/jetstream/pull-consumers) and [Go client](https://github.com/nats-io/nats.go/tree/main/jetstream).

The transaction records one wakeup per work-changing commit. A publisher coalesces outstanding sequence numbers, sends an empty message with an opaque deduplication ID and advances the outbox only after a matching acknowledgment. Private thread reads, sign-in events and informational chat do not enter this queue. A worker processes a hint by checking its own approved scopes. The queue never supplies identity, workspace claims, goal text, actions, credentials or billing authority.

The polling fallback remains enabled. The consumer acknowledges a wakeup when the local scheduler is signaled. A lost wakeup, duplicate delivery or restarted worker cannot bypass a current database lease. Availability of the control database remains a hard dependency. Monitor broker disconnect warnings, outbox growth, oldest unsent work and time to admission. This implementation scans assigned scopes on wake and periodically. Measure that cost before adding many idle tenants per process.

## Reproduce the outage drill

`make pools` builds the binary, installs a pinned `nats-server` in the checkout if required, creates synthetic identities and starts an ephemeral loopback broker, API and two worker processes on random ports. It verifies a stored message has no payload, replays its deduplication ID, completes a mission, stops one pool and the broker, runs another mission through database polling, restarts the broker, checks the outbox and completes a third mission. Every publication is simulated. The test shuts down its own child processes.

## Capacity for a quiet customer

In a pool with at least as many execution slots as distinct customers, the scheduler keeps one slot available per customer. A busy customer may use every surplus slot. It can spend its reserved slot on any of its workspaces. Adding more workspaces for the same customer cannot increase its reservation. The scheduler separately applies the same rule to the eight simultaneous workspace lookups. Both reservations are local to the worker process. They cover scheduler admission only. Model quotas, database access, infrastructure and upstream outages can still delay a request.

For example, one pool with four slots and two customers allows either to occupy three slots while leaving the other a way to start. A pool with three slots and four customers rotates queued workspaces without a dedicated execution slot. Size pools or partition customers so that guaranteed capacity fits both limits. When there is only one customer, all slots are usable.

`TestCustomerReserve` exercises both blocked lookups and blocked execution. The busy customer controls 18 workspaces. A quiet customer must still complete 20 requests before any of the long operations return. `TestCustomerUnderSaturation` holds simulated provider calls in a real database workflow, then starts another customer's onboarding mission. It checks all four simulated publication receipts before pausing the first mission and reconciling its late returns.
