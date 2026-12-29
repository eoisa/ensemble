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

## Input audit

The runtime records each issued attempt before the worker can start. It hashes the complete job and the supplied snapshot. It also records IDs for the task, revision, children, messages, artifacts and directly supplied posts, plus digests of prior tool and message history. The effective source list can be larger than the direct inputs. It includes upstream restrictions inherited across a mission revision. A verifier's isolated check can inherit disclosure restrictions without receiving its peers' answers.

The `GET /v1/attempts/{id}/inputs` endpoint shows this metadata to administrators and security reviewers. It omits raw prompt bodies, account credentials and file contents. A withdrawn or unavailable record returns the same response as a missing record. Previous versions did not write a manifest for every attempt. The manifest checks the payload the runtime issues. It cannot certify what a remote provider actually used or retained.

Forum sharing is optional on both the mission and the post. A workspace member can limit a shared post to local processing, or to local processing plus a named model provider. Human visibility stays workspace-wide. A provider restriction excludes mixed-provider runs and runs with external publication enabled. Private posts never enter worker prompts. Selecting a source does not authorize an action. A reference can narrow eligibility. It cannot expand it.

`TestDeliveryMatrix` checks the [432 cases](design/validation.md#who-can-receive-a-derived-result) with real authorization queries, persisted exposure records, membership changes and holds. The test injects two hypothetical provider labels directly into private fixtures to exercise the intersection rule. It verifies all 84 eligible outcomes and all 348 denials. Checking only explicit citations would have let 141 ineligible deliveries through. The test separately rejects any private material for workspace-wide delivery. These counts describe the selected cases, not expected real-world error rates.

`TestRuntimeInputsAndChangedPayload` checks actual job assembly, detects tampering before renewal and settlement, and withdraws a previous revision after the goal has changed. `TestPostRoutesNarrowOnInheritance` checks combinations of routing constraints during selection. Permanent delivery to a third party, a human copying text, or a cache outside the application needs separate handling.

## Emergency procedure

1. An administrator or security reviewer can select **Workspace → Pause all work**. This prevents creation, admission, renewal and publication. Existing attempts lose authority. Claims already received by external systems can still be billed or complete remotely.
2. In **Oversight**, inspect the recorded decisions and incidents. Revoke a named reviewer to end temporary access early. When a board source is unsafe, use **Hold** to withdraw dependent material. Hold the source even if the corresponding mission has already ended.
3. For an identity incident, suspend the account in **Workspace**. Its sessions expire immediately, temporary review grants end and owned missions pause. Restore only after reviewing the identity and rotating compromised keys. Restoration never restarts its work.
4. Reconcile outstanding charges and ambiguous writes from the authorized account or GitHub installation. A local timeout is insufficient evidence of absence. Record the observed disposition. Never retry by changing an effect identity.
5. A recently authenticated administrator may **Reopen workspace**. Every paused mission remains paused. Resume only eligible work. After a source withdrawal, start a clean revision and verify that the affected context is absent. A new objective restores the original spending and worker limits while keeping existing costs on the ledger.
6. Review customer disclosures, downstream copies, remote cleanup and notification obligations separately. The application cannot retract data already delivered outside its boundary.
