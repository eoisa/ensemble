# Control and recovery exercises

## Local evidence

The PostgreSQL tests use a restricted runtime role. The following commands run on a developer machine after `make bootstrap`.

| Exercise | Reproduction | What it establishes |
| --- | --- | --- |
| 94 persisted event schedules | `make test`, test `TestPersistedInterleavings` | Authorization, last unit, expiry, dispatch, pending private reads, ancestry and the sixteenth slot are checked in the database. |
| Two independent API instances | `make test`, package `internal/httpapi` | Session use and revocation across instances, origin, role and membership boundaries, recent login, replay and emergency controls. |
| Browser | `make e2e` | A human can run a mission, inspect evidence, exercise controls, revoke a viewer in another open browser and review voice drafts. |
| Large resident set | `make scale` | A disposable database holds 35,000 synthetic running leases and 1,436 lead and coordinator rows. The test pauses a second customer, freezes the first, checks no live leases remain and exercises second-customer reads. |
| Active interval recount | [Counting guide](capacity.md) | The minimum over a fixed window excludes stale, idle, overlapping and poorly evidenced work. |

The large drill uses preloaded rows after walking through every scale band. Bulk insertion bypasses ordinary agent execution and dispatch. Its active model or tool worker count is **zero**. Timing is local elapsed time across PostgreSQL transactions, without a remote network, running model processes, worker shutdown, provider billing or production contention.

The first run timed out at 15 seconds while invalidating reservations. The previous query joined every outstanding expense back to its task. Invalidation now fences every open reservation for that mission directly. Three subsequent local PostgreSQL 17 runs with 1,000 reads per cohort produced the following results.

| Run | Freeze big workspace | Pause small workspace | Isolated small read p95 | Small read p95 during freeze |
| --- | ---: | ---: | ---: | ---: |
| 1 | 841 ms | 0.93 ms | 171 µs | 166 µs |
| 2 | 716 ms | 1.12 ms | 287 µs | 261 µs |
| 3 | 705 ms | 0.95 ms | 195 µs | 151 µs |

A read in this test requests a mission and the current change cursor. Warm caches and the host affect the results. Repeated runs vary. Do not infer a production latency objective or sustained dispatch capacity from them.

## Emergency procedure

1. An administrator or security reviewer can select **Workspace → Pause all work**. This prevents creation, admission, renewal and publication. Existing attempts lose authority. Claims already received by external systems can still be billed or complete remotely.
2. In **Oversight**, inspect the recorded decisions and incidents. Revoke a named reviewer to end temporary access early. When a board source is unsafe, use **Hold** to withdraw dependent material. Hold the source even if the corresponding mission has already ended.
3. For an identity incident, suspend the account in **Workspace**. Its sessions expire immediately, temporary review grants end and owned missions pause. Restore only after reviewing the identity and rotating compromised keys. Restoration never restarts its work.
4. Reconcile outstanding charges and ambiguous writes from the authorized account or GitHub installation. A local timeout is insufficient evidence of absence. Record the observed disposition. Never retry by changing an effect identity.
5. A recently authenticated administrator may **Reopen workspace**. Every paused mission remains paused. Resume only eligible work. After a source withdrawal, start a clean revision and verify that the affected context is absent. A new objective restores the original spending and worker limits while keeping existing costs on the ledger.
6. Review customer disclosures, downstream copies, remote cleanup and notification obligations separately. The application cannot retract data already delivered outside its boundary.
