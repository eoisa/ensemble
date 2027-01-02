# Retire one workspace

Use `make retirement` to rehearse with synthetic records. The test owns three temporary databases on the private project cluster. It never selects a development workspace for removal.

A [Linux run](https://github.com/eoisa/ensemble/actions/runs/52847003748) stopped when the drill could not establish exclusive access. The fixture now checks from a separate database that its sessions have drained before each offline command. A negative test keeps an extra client connected. The operator command still refuses live clients and never retries a removal.

**A successful retirement removes the selected workspace's logical records from one PostgreSQL database.** It also blocks the reuse of that workspace identity, its dedicated worker login names and its registered billing identities in this database. Other workspaces of the same customer remain separate. The whole database needs an offline maintenance window.

This is an irreversible operation. Customers control the decision to request it. An operator must independently verify authorization, retention obligations, unsettled work and a plan for copies before approving the exact inventory. The browser, API login, workers, board and agents have no command to execute removal.

## What survives

| Location | Scope of the operation |
| --- | --- |
| Active database | Remove every row for one tenant and workspace across the [49 reviewed tables](../internal/core/retirement_schema.go), including application workflows and slots, private threads, messages, forum review assignments, snapshots, artifacts, claims, cases, sessions, decisions, financial records, worker history, recalls, outbox records and derived lookup tables. |
| Identity registry | Retain a type, identifier fingerprint, approval digest and timestamp per blocked identity. A trigger refuses reuse. Keep access restricted. Short identifiers can be guessed from hashes. |
| Operator evidence | Keep approvals and receipts according to the agreed policy, outside the restored database. The review and inventory can identify the customer. |
| Other copies | Revoke external credentials. Account for backups, replicas, WAL, exported patches, bundles, browser downloads, provider records, GitHub, broker storage and operational logs separately. The command cannot remove them. |

PostgreSQL may retain old row versions after a logical delete. Normal vacuuming makes storage reusable. This procedure supplies no evidence of physical sanitization, key destruction, external deletion or compliance. See [PostgreSQL vacuuming](https://www.postgresql.org/docs/17/routine-vacuuming.html) and [logical backups](https://www.postgresql.org/docs/17/backup-dump.html).

There is no automatic expiration by data class. Establish retention periods and treatment of shared, disputed and legally held material before accepting customer records. A workspace retirement also removes its local audit evidence. Resolve all permitted record preservation separately.

## Request and withdrawal

1. Reconcile costs and uncertain publications, resolve open incidents and retire [dedicated logins](database-identity.md). Stop worker traffic. Treat missing provider receipts as unresolved.
2. Pause the workspace. In **Workspace** an administrator with recent authentication can choose **Review retirement**, supply a reference to the customer's request and type the exact tenant and workspace. Keep sensitive details out of the reference. Confirm only after reviewing the data classes above.
3. Save the returned request ID. Any currently authorized admin can withdraw this request while the service is online. A new request has its own ID. Reopening the workspace, a policy change or suspending the requester invalidates the authorization. Reinstatement or another freeze cannot revive it.
4. The window lasts **one hour** from the request. The transaction verifies the deadline again after removal. If time runs out the entire transaction rolls back. Arrange a new review if necessary.

`GET /v1/workspaces/{space}/retirement` returns the administrative state. A fresh admin uses `POST` to that resource with the ordinary origin, session and idempotency protections. Both actions include the exact tenant, space and workspace revision. For example, a request body for a paused workspace might be

```json
{"action":"request","tenant":"acme","space":"product","revision":4,
 "case":"acme-42","authorizeWorkspaceErasure":true}
```

A withdrawal references the current request

```json
{"action":"withdraw","tenant":"acme","space":"product","revision":4,
 "request":"retirement_example"}
```

These routes are unavailable to terminal and service accounts. An API request can create the review record only. Commands issued from a forum post, a mission or a model response have no authority over this process.

## Offline operator review

Stop all services and consumers for this database and prevent reconnection. Fence traffic outside the application. Remove the retiring workspace from service configuration before any restart. Use a protected operator environment and set `ENSEMBLE_ADMIN_URL` to the exact database with the original migration owner. Check the target installation independently. Cloned databases can share details such as names and object IDs.

```sh
umask 077
ensemble retirement inventory acme product > inventory.json
```

Read the entire inventory. Check the database, tenant, workspace, requester, case, request ID, expiry, blocked conditions, collections and counts. Check the configuration of every other workspace that shares the outage. Blockers include any open admission, missing configuration, pending recovery, active worker binding or lease, active mission, open incident, outstanding balance, unsettled expense, or uncertain external write. Review queued work and all external receipts even after the list is clear.

The offline owner supplies a separate review, for example in `review.json`. Set each flag only after obtaining the corresponding evidence. These are operator attestations. No software check can confirm the actions taken outside Ensemble.

```json
{
  "tenant": "acme", "space": "product", "request": "retirement_example",
  "case": "acme-42", "evidence": "ops-910",
  "customerAuthorizationVerified": true, "retentionAndHoldsCleared": true,
  "remoteReceiptsReconciled": true, "credentialsDisabled": true,
  "backupsAndCopiesCovered": true
}
```

```sh
ensemble retirement plan review.json > plan.json
```

Inspect the plan against the independent request. Save its `expectedReceipt` before proceeding. The approval binds the operator review, database name, OID, database login, the current request and the ordered count and digest of every collection. It includes a stream of sorted row fingerprints, so an edit with no change in count invalidates the plan. Empty tables participate. The CLI never prints the underlying records.

Only after independent approval, use the reviewed `approval` value. **This step deletes data.** Never pipe the planner's output directly to the apply command.

```sh
ensemble retirement apply review.json --approve APPROVED_DIGEST > receipt.json
ensemble retirement verify acme product --proof EXPECTED_PROOF
```

The expected proof comes from `expectedReceipt.proof`. Compare the returned receipt to the saved value. If a response was lost, verify first and keep the database isolated on failure. A repeated apply cannot delete a different workspace or recreate an old request.

## Database protections and recovery

The [operator transaction](../internal/core/retirement_owner.go) takes the deployment lock and [exclusive table locks](https://www.postgresql.org/docs/17/sql-lock.html) with no wait. It checks other clients, the migration history, owner, exact collection list, [row policies](https://www.postgresql.org/docs/17/ddl-rowsecurity.html) and unexpected delete triggers, rules or incoming foreign keys. It binds the request to current membership and deployment, recomputes the plan and compares the exact approval before writing. Each delete has explicit tenant and space predicates, including when a privileged owner could bypass row security. Every affected count must match. The [identity guard](../internal/core/migrations/053_retirement.sql) uses a restricted [definer function](https://www.postgresql.org/docs/17/sql-createfunction.html#SQL-CREATEFUNCTION-SECURITY). A failed check rolls back both the data changes and the registry.

The [proof](../internal/core/retirement_proof.go) checks zero live rows and every expected blocked identifier. Store that value in an independently protected inventory. During [recovery](restore.md), verify **every** previously retired scope against the candidate database before reopening. A pre-retirement backup lacks the required receipt. Restore a suitable later copy or keep the database offline while an authorized operator addresses the missing erasures. A recovery checkbox alone supplies no such proof.

These guards rely on the trusted database owner and service. A malicious database administrator can change functions, grants and data. Fingerprints detect changes relative to the separately held evidence. They are unsigned and do not authenticate the evidence holder.

## Drill evidence

The fixture creates three workspaces covering two customers. It seeds a private discussion, review grant, incident, public excerpt, model request, open spot check, credential and model account fingerprints, worker binding, sessions, tasks, a late settlement, a publication, worker recall and supporting evidence. The test exercises a live-client refusal and an active login refusal, invalid attestations, a same-count edit, an unknown table and a forced failure during deletion. It verifies rollback by regenerating the entire plan, compares every collection for the sibling and peer, attempts all four kinds of identity reuse and restores two real PostgreSQL dumps. The first copy must fail verification. The second must pass, then fail after one expected identity record is removed.

A [Linux rehearsal](https://github.com/eoisa/ensemble/actions/runs/52974443004/job/164018089823) stopped at the offline check despite three earlier local passes with per-table maintenance thresholds. The error alone does not identify a blocker. An external check for idle clients cannot guarantee that an [immediate exclusive lock](https://www.postgresql.org/docs/17/sql-lock.html) will succeed.

The rehearsal now creates its own PostgreSQL instance in a private temporary directory with [only a Unix socket](https://www.postgresql.org/docs/17/runtime-config-connection.html) and [ordinary automatic maintenance disabled](https://www.postgresql.org/docs/17/runtime-config-autovacuum.html) for its short lifetime. No existing database service is reconfigured. The disposable instance includes the three databases, catalog tables and test logins. Its configured server shuts down at the end of the test. On 31 December 2026 three pairs of simultaneous local runs all passed. Each rejected the extra client, exercised the rollback, counted all 47 collections, checked both unaffected workspaces and verified both backup generations. The 1 January 2027 rehearsal also seeded private app workflows and claims, checked all 49 collections and verified both backup generations. Production still requires an offline database. No deletion is retried automatically.

Run `make test` for revocation, stale requests and role checks. Run `make e2e` to exercise request and withdrawal through the console.
