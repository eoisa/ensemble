# Review queue

Open **Review queue** or run `isa attention`. The queue covers every mission you own in the current workspace, including those outside the 200 most recent. Each link opens the original mission, where you can inspect the evidence and act under the usual controls.

| View | Order | What to check |
| --- | --- | --- |
| Needs attention | Unsettled model or tool charges and unconfirmed GitHub steps, oldest mission first | Inspect the ledger and receipts. Check the original destination before considering any follow-up. |
| Needs attention | Outstanding limit requests by the final request's deadline | Open each request and inspect its forecast, exact limits and expiry. Approving one supersedes its competitors. |
| Needs attention | Blocked, incomplete publication or failed missions, oldest first | Check what stopped work before changing course. |
| Paused | Other paused missions by start time or expiry of the last pending proposal | Check why admission stopped before resuming. |

A mission appears once. A blocked mission with a request stays in the blocker group and shows both reasons. Any unsettled call takes priority. A routine pause alone leaves the indicator off. Stopping a mission never releases a disputed charge. An administrator can record the reserved maximum as spent with a reason. Even a cancelled run can have an uncertain remote outcome. Cancellation does not authorize retrying a write.

Only the signed-in owner sees these reminders. Administrators use the same personal view. Workspace controls, mission access and the [incident queue](incident-trace.md) keep their separate rules. A reminder conveys no new permission. The service rechecks authority, policy, revision, generation and expiry when processing an actual decision. The queue contains no proposals, provider responses, private discussion text or explanations from the model. A withheld revision has a blank title.

## Read the queue programmatically

```sh
isa attention
isa attention MISSION_FROM_NEXT
isa attention --paused
isa attention --paused MISSION_FROM_NEXT
```

`GET /v1/attention?kind=required` returns up to 12 items, server time and an optional `next` mission ID. Use `kind=paused` for the secondary view. Pass `after=MISSION_FROM_NEXT` for the following page. A changed or inaccessible marker can return 404. Restart from the beginning in that case. These are live pages across transactions. A concurrent change can move an item across pages. Refresh the first page before concluding that no work remains.

`reserved` is the total still held for unknown expenses in millionths of a US dollar. `due` is the final outstanding request's deadline capped at mission expiry. An individual request can expire sooner. An operator can have multiple alternative requests on one mission. A record is never an instruction to select one. The indicator refreshes on changes, focus and every 30 seconds while visible and lit. Expired proposals drop out at read time even without a new event.

## Implementation and tests

The migration backfills one projection per mission. PostgreSQL [transition relations](https://www.postgresql.org/docs/17/sql-createtrigger.html) aggregate changes for a whole statement. An ordinary batch of healthy expenses does not modify the projection. Three [partial indexes](https://www.postgresql.org/docs/17/indexes-partial.html) support the separate orderings. The query limits each group before loading the mission titles, rechecks ownership and uses both workspace and process [row security policies](https://www.postgresql.org/docs/17/ddl-rowsecurity.html). No scheduling, payment or approval decision reads this table.

`make scale` checks the upgrade with colliding mission IDs in two workspaces. It then measures first, middle, late, paused and empty views with 35,000 synthetic missions under a generic query plan. The test counts rows read by the transaction, including the indicator lookup. These counts do not measure dashboard latency or the number of active workers.

`make test` exercises expiry without a write, stale generation, separate owners, multiple proposals, repeated delivery of an uncertain result and final settlement after cancellation. `make e2e` checks phone and desktop navigation and confirms that granting more capacity leaves a paused mission paused.
