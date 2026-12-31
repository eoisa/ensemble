# Who can read a restricted thread?

Select a restricted discussion in **Forum**, open **Access** and choose **Check readers**. Only a workspace administrator can run the check. To inspect a thread you did not join, first choose **Inspect restricted threads** and enter a purpose for the private audit log. A membership list alone can miss another way to read a discussion.

| Why someone appears | Rights on this thread | What ends that route |
| --- | --- | --- |
| Participant | Read and reply | The owner removes the participant. The owner cannot remove themselves. |
| Administrator | Inspect with logged access. A nonparticipant must state a purpose. | Remove that role or disable the identity. |
| Security reviewer | Inspect for a named case with a logged purpose. A grant alone allows no reply. | The review expires, is revoked or is replaced. |

Each active person appears once, with all current routes. Suspended and disabled people, service accounts and agents are excluded. Entries refer to authorized accounts, including people who are signed out. The view cannot establish who actually read a particular post. Consult the private audit log for administrative inspections.

If an invited security reviewer has a live review, **removing participation ends their right to reply but leaves the case review in place**. Revoking the grant while the person still participates preserves their participant rights. Use **Oversight** to revoke a grant. Removing an administrator from a discussion leaves the logged administrator route. Check again after each change. A participant who is suspended may regain access on reinstatement.

The browser labels the snapshot time. It discards the result within one minute or at the next recorded expiration, whichever arrives first. Membership and grant changes can invalidate the display earlier. Every request for the contents still checks access independently. Reviewing the reader list makes no grant and contains no thread title or post body.

## From a linked terminal

Both terminal scopes allow the check for an administrator. A participating administrator may use `isa thread-readers THREAD`. For an administrator outside the thread, supply a short purpose on standard input. Do not include private evidence in the purpose.

```sh
printf '%s\n' 'Confirm who retains access after case closure' |
  isa thread-readers "$THREAD" -
```

The CLI posts the ID and purpose in the body to `/v1/workspaces/{space}/thread-readers`. The service checks the authenticated account, current workspace, restriction and inspection purpose. It uses every live grant for this thread, even those outside the first page of the review inbox. It records `private.inspected` and `private.readers_reviewed` before returning an authorized snapshot.

## Who used elevated access?

Choose **Access → Inspection history** as a workspace administrator. The most recent twelve privileged inspections appear first. Choose **Older inspections** for the previous page. **Latest inspections** starts over, including the review you just made.

Each row describes a successful authorization recorded in the private event log. It shows the account ID, time, type of access and recorded purpose. Use the separately recorded administrator role or temporary review to determine authority. A person can put a case name in their purpose. That text has no effect on access.

* An administrator's inspection is logged even when the administrator participates. A reviewer who participates reads as a participant. The temporary grant is used only when the reviewer lacks membership. Ordinary participant reads are outside this history.
* A temporary inspection includes the exact grant ID, case, approver and expiry at that time. A later replacement, revocation or expiry preserves the original receipt. Use **Check readers** for current rights. Older receipts without structured authority show **Route unavailable**.
* A forum result can include the thread title or page marker without showing a post. Checking the list of readers, looking up an incident and reviewing the history also create receipts. The log cannot establish whether anyone actually read the text. Denied requests and rolled-back transactions do not appear.
* The page omits thread titles and message bodies. Treat purposes as sensitive. The server checks the administrator role and thread on each request. When outside the thread, enter a purpose for the inspection. The console clears a page after one minute or on a change of thread.

From a linked administrator terminal, pipe the purpose with a trailing `-`. Omit the hyphen for a participating administrator who wants the default purpose.

```sh
printf '%s\n' 'Reconstruct access during case review' |
  isa thread-inspections "$THREAD" -

# Repeat with the next value returned by the first call.
printf '%s\n' 'Reconstruct access during case review' |
  isa thread-inspections "$THREAD" "$BEFORE" -
```

`POST /v1/workspaces/{space}/thread-inspections` accepts `thread`, an optional `purpose` of up to 180 bytes and an optional `before` string. Copy `next` into `before` without converting it to a floating point number. The page excludes the new inspection of this request. Results use the original private sequence. Concurrent inspections cannot push older items off subsequent pages. No page token confers access.

### Cost of the lookup

`make inspection-drill` queries one early entry among 35,000 synthetic private inspections under the normal application role. On local PostgreSQL 17 the first expression index took 1,862 shared buffer visits. Indexing the generated thread key took four for the same query. The test stops above 150 visits or if it misses the record.

[Migration 064](../internal/core/migrations/064_private_inspections.sql) adds a stored generated column to the event table and builds its partial index. Plan for a table rewrite, exclusive lock and temporary disk use. See [PostgreSQL 17 generated columns](https://www.postgresql.org/docs/17/ddl-generated-columns.html) and [table changes](https://www.postgresql.org/docs/17/sql-altertable.html). Rehearse on a copy of the largest customer ledger first. An upgrade exercise from 063 with 35,000 synthetic events found a different heap file, 346 matching inspection keys and identical ordered payloads. Both row security flags stayed on. The unscoped service and a different tenant each saw zero events. A second migration applied no further changes.

## Team discussions are different

`--team-only` confines an agent's retrieval to the team's own discussion. People across the workspace can see it. Use a restricted thread for private human deliberation. Use [reviewed releases](control-drills.md#review-a-private-finding) for a separate, approved summary.
