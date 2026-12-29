# Reliability under concurrency

[Design review](README.md) · Engineering contract for the proposed runtime

## What must remain true

1. A worker can act only for its authenticated workspace, on the current revision, through a current lease. Every descendant’s direct and delegable rights fit the ancestor chain.
2. One task has at most one generation allowed to commit. A task may have several exploratory candidates, each in a separately authorized assignment. A single integration owner selects the accepted version.
3. Paid work has an adequate reservation before it starts. Outstanding reservations and unsettled effects remain charged against available capacity until reconciled.
4. Approval applies to a single immutable proposal or a narrowly defined standing policy. Edits to the target, inputs, scope, cost ceiling or relevant authority invalidate it.
5. Every accepted result names the exact evidence and version reviewed. Every consequential effect has a logical identity, a durable decision, a recorded outcome or an explicit unknown state.
6. Quarantine, revocation and stop prevent subsequent releases at the trusted boundary. They cannot undo already transmitted data or work.
7. No private source becomes eligible for a wider audience because an agent summarized it, changed providers or asked a more privileged peer to forward it.

## Admission and recovery

**One authority per decision.** Route every change to the authoritative workspace service. Maintain versioned tables for mission state, leases, grants, budget accounts, criteria, publication intents and command receipts. One transaction checks preconditions, records state and audit facts, and inserts pending notifications into an outbox. If the transaction rolls back, nothing is dispatched. External I/O never runs inside a database transaction that might be retried.

Use ordered row locks or serializable transactions for competing changes. Retry the full transaction on a serialization failure, with the same logical intent. A queue reader may skip locked candidate jobs. It cannot use that incomplete view to decide whether a mission is finished or whether budget remains. [PostgreSQL transaction isolation](https://www.postgresql.org/docs/current/transaction-iso.html) · [Queue locking semantics](https://www.postgresql.org/docs/current/sql-select.html)

**Notifications may repeat.** The outbox relay publishes IDs, versions and trace references. A consumer validates current scope, records an inbox receipt and applies the transition in the same commit, then acknowledges the message. Suppress duplicates by consumer and event ID. Ignore superseded versions. If a sequence gap appears, fetch committed state. Redrive only after correcting the cause, preserving original IDs. A periodic reconciliation scan covers missed notifications, stale claims, orphan sandboxes, budget holds and pending GitHub actions. [Transactional outbox](https://docs.aws.amazon.com/prescriptive-guidance/latest/cloud-design-patterns/transactional-outbox.html) · [JetStream delivery](https://docs.nats.io/concepts/jetstream)

**Worker failure.** As an initial setting, use 30-second execution leases renewed every 10 seconds by the trusted runner. A missing renewal prevents new calls after expiry. Increment the generation atomically on reassignment. A late checkpoint, result, tool write or renewal from an old generation cannot commit. A worker holding a long external request must record that request separately. Replacing the worker does not make an unknown paid call free to repeat.

**Priority and progress.** Reserve capacity for cancellation, incident handling, verification and integration even during a backlog. Schedule by customer, then mission, then eligible task using weighted fair queues, age and critical-path priority. A parent waiting for results releases execution capacity. Backpressure slow consumers instead of repeatedly waking agents. Bound every queue by pending items, bytes and age. Alert on queue lag, wait cycles, repeated equivalent tool errors, saturated reviewers and long periods without a new verified artifact.

## Hard limits without one lock per token

The customer pays the provider. The service must still prevent uncontrolled spend and resource exhaustion. Apply limits to the customer, workspace, person, mission, provider route and branch. Use integer monetary units. Reserve input cost from the exact assembled request or a guaranteed upper bound, plus maximum billable output, cache charges, applicable premiums and authorized tool or compute time. An unbounded operation needs a bounded alternative or a refusal. A price estimate alone is insufficient for a hard cap.

**Budget conservation.** At every account, the sum of settled charges, pending calls at their maximum exposure, unused amounts allocated to descendants and unallocated balance equals its funded amount. Count each allocation once. As a child spends, convert the matching reservation to a charge and return only the unused amount. A timeout keeps the unresolved amount reserved. Release capacity after authoritative reconciliation or a documented conservative charge. An administrator may lower the future limit but cannot eliminate already-incurred liabilities.

For scale, the root assigns disjoint grants of spend and worker slots to pools. Each transfer has a unique ID and generation. Debit the parent before enabling a child. A pool uses atomic local reservations and periodically settles totals. Expiry closes further use. Do not recycle an unreachable pool’s funds or slots until its generation is fenced and outstanding reservations are reconciled. A failed transfer can strand capacity temporarily. Double allocation is the more serious error.

A separate rate controller tracks provider-specific request, input, output, concurrency, daily and spend limits across all missions using a customer account. Limit bursts per second where necessary. Respect retry delays and vendor responses. When a different application can use the same provider account, expose that uncertainty. The local ceiling bounds the harness’s authorized requests. It cannot guarantee the customer’s entire vendor invoice. Use dedicated provider projects and provider-side controls where supported.

## What happens at a consequential write

| State | Required behavior |
| --- | --- |
| Proposed | Register a caller-supplied logical operation ID scoped to workspace, mission and operation. Persist target IDs, normalized arguments, content digest, preconditions, destination and cost. |
| Eligible or waiting | Run live policy and evidence checks. Use an applicable standing grant for a normal PR or issue update. Otherwise ask an eligible human only if the action is conditionally permitted. Absolute denials stay denied. |
| Dispatching | At the last trusted release gate, serialize against revocation, verify the current actor, all ancestors, lease, budget, approvals, input lineage, target and versions. Consume the single-use grant and claim the intent once. Mark the effect in flight before handing it to the connector. |
| Confirmed | Read authoritative remote state. Store the remote ID, observed revision, completion time, cost and minimal evidence. A repeated request for the same intent returns its existing result. |
| Unknown | Timeout, lost acknowledgment, crash near handoff or divergent remote state. Retain the reservation and block duplicate sends. Query by stable external identity. Retry only when absence is established or the remote service guarantees safe replay with the same key. |
| Failed or cancelled | Prove absence of the effect before releasing the corresponding hold. Surface partial changes, such as a branch pushed before PR creation failed. A compensating action needs its own authority. |

Require an immutable logical action ID across delivery retries, independent of which worker holds the current lease. The same key with changed arguments is a conflict. An intended change is a new revision resolved against the same business target. Network delivery alone cannot guarantee exactly one external effect. [AWS on safe retries](https://aws.amazon.com/builders-library/making-retries-safe-with-idempotent-APIs/)

**Different keys for the same work.** A retry key alone cannot prevent two subleads from independently requesting the same PR. Derive a second, server-controlled uniqueness key from the workspace, mission, application installation, repository and approved deliverable. Allow one PR binding for that target and one progress comment binding per approved issue. Serialize amendments against the current binding. A different worker, key or mission revision cannot bypass an unresolved publication. A deliberately separate deliverable needs its own authorized target. Test concurrent proposals with different keys and a lost acknowledgment.

**Pause races.** The authoritative release decision orders a pause against a new dispatch. If the pause wins, reject the dispatch. If dispatch wins, account for it as in flight, attempt cancellation, check actual state and report uncertainty. No gateway can issue a fresh release using only a cached permission or an old spending allocation during a partition. Stop accepting requests when the live authority cannot be reached. Separate the immediate “admission closed” signal from “all workers stopped and effects reconciled.”

## Failure drills

| Break deliberately | Expected result |
| --- | --- |
| Kill a lead after it creates children | A replacement resumes from the committed graph. No duplicate tasks or repeated spend. |
| Deliver a completion after its lease expires | The old result is rejected for acceptance, even if a replacement is running. |
| Lose the database connection during a budget transfer | Recover by transfer ID. Never activate two grants for the same allocation. |
| Disconnect the queue or deliver notifications twice | Pending outbox remains durable. Consumers recover without repeating the business transition. |
| Remove access while a summary waits to send | Recheck the underlying lineage. No new summary, snippet, voice or provider disclosure. |
| Pause between authorization and publication | Compare committed order and expose any in-flight exception. Hold and reconcile uncertain effects. |
| Lose a provider or execution pool | Preserve confirmed work, restrict fallback to eligible routes and report the new capacity. No customer borrowing. |
| Lose the incident or audit path | Retain emergency stop capability. Block new sensitive releases. Recover and reconcile before resuming. |
| Restore a backup | Start fenced and offline. Reapply revocations and erasures, reconcile external receipts, advance generations and require an operator to resume. Never replay the outbox into live services on restore. |

[Design checks](validation.md) · [Capacity](capacity.md) · [Authority](governance.md)
