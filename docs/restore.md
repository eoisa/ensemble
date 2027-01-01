# Offline database recovery

`make recovery` exercises real `pg_dump` and `pg_restore` commands on two disposable databases inside the project’s private PostgreSQL cluster. It does not back up or restore the development workspaces. It never starts a broker, external publisher, model provider or API.

[Dedicated database logins](database-identity.md) are retired when a workspace enters quarantine. Bring reviewed workspaces back with new credentials and login names. Keep the old login paths disabled, independent of the backup's registry.

For every [retired workspace](retirement.md), use the proof saved outside the database to check the candidate backup. A restored on-disk database can predate an erasure. A missing proof, an unexpected identity or even one restored record requires investigation before bringing any service back.

## Procedure for a managed installation

The commands below change durable state. Use an isolated copy of the database with no external network egress. Keep the original and the copy fenced. Ensure no clients, web servers or workers can reconnect automatically. Restore only trusted archives. The PostgreSQL documentation explains how [pg_dump](https://www.postgresql.org/docs/17/app-pgdump.html) handles backups and why [pg_restore](https://www.postgresql.org/docs/17/app-pgrestore.html) can execute code supplied by the source.

1. Restore a verified backup into a **new database**. Keep the backup, current identity inventory, revocation and erasure records, deployment versions and provider statements under separate access controls. Verify the database ownership and privileges, including the restricted runtime role. Check the target against an independently recorded recovery point.
2. Set `ENSEMBLE_ADMIN_URL` and `ENSEMBLE_DATABASE_URL` to the isolated database. Use an authorized offline migration account that can see the full workspace inventory despite row security. Keep those privileges away from application servers. Supply `ENSEMBLE_CONFIG` with the complete set of restored customer workspaces. Account secrets for models, voice, broker, identity provider and GitHub are unnecessary here.
   Run `ensemble retirement verify TENANT SPACE --proof EXPECTED_PROOF` for every entry in the separately maintained retirement inventory after migration and before quarantine. This check is an offline operator step. The recovery command has no access to the external inventory.
3. Run `ensemble recover CASE_ID` with a **new** incident ID. The command checks for the same target database on both connections, the full workspace list and other connected Ensemble processes. These checks supplement physical isolation. Each workspace enters quarantine in a separate transaction. Keep the entire database offline if any step fails. A retry of the same case during quarantine is safe.
4. Review archived jobs, cancelled application workflows and unknown effects. Restored workflows, including ones paused at backup time, cannot resume. Check application-side writes and charges against their original systems before starting replacement work. A queued write in the backup may already have reached GitHub before the loss. Compare remote branches, PRs, CI and issue comments with their recorded identities. Use external audit records and provider statements to account for every reservation and for any work after the backup. Reapply revocations, holds, suspensions, erasures and security decisions from an independent current record, rotate credentials and run `ensemble sync` if deployment configuration changed. The service **cannot reconstruct post-backup changes**.
5. Keep the database offline if anything remains uncertain. When an authorized operator has completed the review, create a protected file in the form below with one entry per workspace. `additionalMicros` is extra spend in millionths of a dollar which is **not already spent or held** in the restored ledger. It cannot be negative. Provide an evidence reference to the protected review, never credentials or personal details. Apply it with `ensemble clear-restore FILE.json`. A repeated identical receipt cannot charge twice. Any other change to a completed receipt is rejected.
6. Verify all workspaces are frozen, membership and retention are current, outstanding expenses are represented, the old outbox is drained, and no archived effect has been released. Remove migration credentials. Deploy current binaries, inspect `/readyz` and verify account limits and emergency stop access. Reopen each workspace through a fresh administrator session only after authorization. Begin a **new mission** for work still needed after comparing external outcomes. Archived missions cannot be resumed.

```json
{
  "reviews": [
    {
      "tenant": "acme",
      "space": "product",
      "case": "exercise-01",
      "evidence": "ops-2026-001",
      "revocationsReapplied": true,
      "erasuresReapplied": true,
      "remoteReceiptsChecked": true,
      "additionalMicros": 0
    }
  ]
}
```

These fields record an operator attestation. They cannot establish that the referenced review happened. Account for restored private copies, identify all downstream disclosures and follow the customer’s retention requirements outside the application.

## Evidence from the drill

The fixture creates two customers. It seeds a worker reservation, an active lease, a pending approval, a login challenge, a browser session, a temporary reviewer grant and a publication with both a claimed and a queued effect. The exercise restores the snapshot into a second database. It applies the quarantine and review commands twice, checks startup fails during quarantine, confirms both effects are uncertain and verifies that the held amount survives. A test adjustment is counted once and only against the specified customer.

The drill then reopens admission. The scheduler issues zero prior assignments, zero prior publication attempts and zero old outbox hints. A new task can be claimed. `TestRestoreFenceAndReceipt` also verifies stale processes, incomplete testimony, reused case IDs and insufficient budget. This is a local logical-backup exercise. Managed backup durability, physical failover, the maximum tolerable loss of data and real external reconciliation require separate operational tests.
