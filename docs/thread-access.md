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

Both terminal scopes allow the check for an administrator. A participating administrator may use `ensemble thread-readers THREAD`. For an administrator outside the thread, supply a short purpose on standard input. Do not include private evidence in the purpose.

```sh
printf '%s\n' 'Confirm who retains access after case closure' |
  ensemble thread-readers "$THREAD" -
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
  ensemble thread-inspections "$THREAD" -

# Repeat with the next value returned by the first call.
printf '%s\n' 'Reconstruct access during case review' |
  ensemble thread-inspections "$THREAD" "$BEFORE" -
```

`POST /v1/workspaces/{space}/thread-inspections` accepts `thread`, an optional `purpose` of up to 180 bytes and an optional `before` string. Copy `next` into `before` without converting it to a floating point number. The page excludes the new inspection of this request. Results use the original private sequence. Concurrent inspections cannot push older items off subsequent pages. No page token confers access.

### Cost of the lookup

`make inspection-drill` queries one early entry among 35,000 synthetic private inspections under the normal application role. On local PostgreSQL 17 the first expression index took 1,862 shared buffer visits. Indexing the generated thread key took four for the same query. The test stops above 150 visits or if it misses the record.

[Migration 064](../internal/core/migrations/064_private_inspections.sql) adds a stored generated column to the event table and builds its partial index. Plan for a table rewrite, exclusive lock and temporary disk use. See [PostgreSQL 17 generated columns](https://www.postgresql.org/docs/17/ddl-generated-columns.html) and [table changes](https://www.postgresql.org/docs/17/sql-altertable.html). Rehearse on a copy of the largest customer ledger first. An upgrade exercise from 063 with 35,000 synthetic events found a different heap file, 346 matching inspection keys and identical ordered payloads. Both row security flags stayed on. The unscoped service and a different tenant each saw zero events. A second migration applied no further changes.

## Start with the workspace

A workspace administrator can open **Forum → Access log** without knowing a thread ID. Enter a reason and select one view.

| View | What it shows | Where to go next |
| --- | --- | --- |
| **Thread inspections** | Time, account ID, thread ID when available, action and access at the time | Choose **Read record** for one receipt or **Thread history** for more inspections on the same thread. Neither opens the discussion. |
| **Log readers** | Administrators who checked the log or reviewed a log entry or change of access | Choose **Read record** to see a single reason. A check of this list appears on the next visit. |
| **Oversight → Audit trail** | A summary of an inspection, grant, revocation or log read | Expand an event, choose **Review record** and enter a reason. |

Only the thread history and individual records include earlier private reasons or case information. The two list views omit message bodies, titles, reasons, grants and case references. An administrator's own read of one thread inspection is logged in that thread's history. A read of a grant, revocation or log receipt appears under **Log readers**. Grant and revocation text is historical, including any earlier case reference. Treat that text as untrusted. Check current access separately.

Each page is a new, logged request. The console clears the displayed results when the reason changes, when you close the dialog or after one minute. It does not silently request another page. **Reload list** repeats the previous query and can show new arrivals. Older entries use an exclusive cursor, so a busy thread cannot push earlier results off the next page. A failed request creates no successful inspection receipt.

```sh
# Use a linked administrator terminal. Use a pipe for the example reasons.
printf '%s\n' 'Check access during the release' | ensemble inspection-log -
printf '%s\n' 'Continue the same review' | ensemble inspection-log "$BEFORE" -
printf '%s\n' 'Check handling of this review' | ensemble inspection-log --viewers -
printf '%s\n' 'Read the original reason' | ensemble inspection-record "$RECORD" -
```

* `POST /v1/workspaces/{space}/inspection-log` accepts `purpose`, an optional boolean `viewers` and the optional `before` cursor. Newest first, at most twelve per page. The access type is `admin`, `participant_admin`, `case` or `unknown`. No role is inferred from current membership.
* `POST /v1/workspaces/{space}/inspection-record` accepts `purpose` and one `record` string returned by a log page or an administrator's audit feed. It checks the current workspace, administrator role and receipt type. A thread inspection also requires the restricted thread to remain available. No other private event is eligible. When an administrator opens a thread inspection, its new history entry identifies both the thread and the specific earlier record through `inspection.reviewedRecord`. The automatic audit preview omits both.
* Both accept a nonblank reason of at most 180 UTF-8 bytes in the JSON body. Preserve `record` and `next` as decimal strings. Pass `next` back as `before`. A record number is local to its workspace. Use it with the same account and workspace that supplied it.
* **API change.** Both page directions of `GET /v1/audit` now show a summary for `private.inspected`, `private.log_read`, `private.review_granted` and `private.review_revoked`. Existing event data stays intact. Only administrators receive `record`. The reviewer sequence is local to their visible feed and cannot be used to open records.

[Migration 067](../internal/core/migrations/067_inspection_log.sql) builds two [partial indexes](https://www.postgresql.org/docs/17/indexes-partial.html) on workspace and sequence. Plan a maintenance window for the [standard index builds](https://www.postgresql.org/docs/17/sql-createindex.html), which can block event writes. The first combined index needed 955 buffer visits to check an empty list of log readers. Local PostgreSQL 17 tests with separate predicates used two for that empty page and four for thirteen candidate inspections, including the lookahead row. The original thread lookup used four. `make inspection-drill` checks the log limits for custom and generic plans before and after refreshing statistics in a disposable database. Buffer counts describe this fixture and planner. Repeat with representative tenant distributions before deployment.

An upgrade rehearsal on 1 January 2027 started with the [previous release](https://github.com/eoisa/ensemble/tree/b593cc4), created 35,000 synthetic events in each of two workspaces and applied 067. Both workspaces kept their row counts, sequence sums, JSON text sizes and the original table file identifier. Both new indexes were present. Applying migrations again succeeded without changing those checks. This exercise used local storage without concurrent writers.

## Team discussions are different

`--team-only` confines an agent's retrieval to the team's own discussion. People across the workspace can see it. Use a restricted thread for private human deliberation. Use [reviewed releases](control-drills.md#review-a-private-finding) for a separate, approved summary.
