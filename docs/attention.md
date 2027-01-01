# Review queue

Open **Review queue** or run `ensemble attention`. The queue covers every mission you own in the current workspace, including those outside the 200 most recent. Each link opens the original mission, where you can inspect the evidence and act under the usual controls.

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
ensemble attention
ensemble attention MISSION_FROM_NEXT
ensemble attention --paused
ensemble attention --paused MISSION_FROM_NEXT
```

`GET /v1/attention?kind=required` returns up to 12 items, server time and an optional `next` mission ID. Use `kind=paused` for the secondary view. Pass `after=MISSION_FROM_NEXT` for the following page. A changed or inaccessible marker can return 404. Restart from the beginning in that case. These are live pages across transactions. A concurrent change can move an item across pages. Refresh the first page before concluding that no work remains.

`reserved` is the total still held for unknown expenses in millionths of a US dollar. `due` is the final outstanding request's deadline capped at mission expiry. An individual request can expire sooner. An operator can have multiple alternative requests on one mission. A record is never an instruction to select one. The indicator refreshes on changes, focus and every 30 seconds while visible and lit. Expired proposals drop out at read time even without a new event.

## Implementation and tests

The migration backfills one projection per mission. PostgreSQL [transition relations](https://www.postgresql.org/docs/17/sql-createtrigger.html) aggregate changes for a whole statement. An ordinary batch of healthy expenses does not modify the projection. Three [partial indexes](https://www.postgresql.org/docs/17/indexes-partial.html) support the separate orderings. The query limits each group before loading the mission titles, rechecks ownership and uses both workspace and process [row security policies](https://www.postgresql.org/docs/17/ddl-rowsecurity.html). No scheduling, payment or approval decision reads this table.

`make scale` checks the upgrade with colliding mission IDs in two workspaces. It then measures first, middle, late, paused and empty views with 35,000 synthetic missions under a generic query plan. The test counts rows read by the transaction, including the indicator lookup. These counts do not measure dashboard latency or the number of active workers.

`make test` exercises expiry without a write, stale generation, separate owners, multiple proposals, repeated delivery of an uncertain result and final settlement after cancellation. `make e2e` checks phone and desktop navigation and confirms that granting more capacity leaves a paused mission paused.

## Find an older mission

The home page shows your workspace’s 12 most recently updated missions. Use **Browse mission history**, or type directly in **Search missions**, to search the entire workspace. Results appear in order of creation with the newest first, so an update to a mission does not move its start date. Use **My missions** for the current identity or the filter icon for running and publishing work. Use **Back to recent** to return to the short list. Your unsent objective stays in place.

```sh
ensemble history --mine --running
ensemble history --source SOURCE_ID --mine 'onboarding'
ensemble history 'onboarding'
ensemble history --after MISSION_ID 'onboarding'
```

When the same goal appears several times, compare its product name and update time. Choose **Browse mission history** to restrict the list to a product source. The terminal and API use the exact source ID (`--source` or `source`). Include it again with the next marker. A withheld revision and a test copy created to check a delivery both omit this field and do not match any source filter.

Use `-` as the search term to read a line from standard input. Search text goes in the body of `POST /v1/workspaces/{space}/history`. A read-only signed-in terminal can make this request. The browser and API return a maximum of 16 results plus a `next` marker for the next page. Repeat the same filters and put the marker in `after`. A marker outside the viewer’s workspace or current filter returns a missing-object response. If the mission has changed state or objective, start again.

```json
{"search":"onboarding","mine":true,"running":false}
```

Text matches are literal, case-insensitive substrings of an ID, objective, execution mode or state. The search string is limited to 240 UTF-8 bytes. Results show up to 240 characters of the objective. The service skips the objective of a withheld revision. It never searches reports, private threads, evidence or conversation content for this endpoint. A revision remains subject to ordinary access checks when opened. These pages are live views, so new results can appear before the marker.

[Migration 038](../internal/core/migrations/038_mission_history.sql) backfills update times and adds indexes for the recent and historical views. Allow for the schema lock, backfill, temporary disk usage and index builds. On 35,000 synthetic missions with a generic query plan, one local test counted 200 row reads for the 200-record overview, 36 for a deep 16-item page including marker validation, and zero for an owner with no missions. `TestHistoryBurst` exercises these paths in `make scale`. Free-text searches may scan every matching workspace row to find a rare term.

### Searching one product

[Migration 062](../internal/core/migrations/062_history_source.sql) fills in visible source IDs and builds a [partial, ordered index](https://www.postgresql.org/docs/17/indexes-multicolumn.html) per workspace. Schedule a maintenance window for the backfill and [index build](https://www.postgresql.org/docs/17/sql-createindex.html). The migration temporarily lifts [forced row security](https://www.postgresql.org/docs/17/ddl-rowsecurity.html) on two locked tables inside the transaction and restores it before commit. An [update trigger](https://www.postgresql.org/docs/17/sql-createtrigger.html) tracks changes to the source, revision and withdrawal. Changing the source alone leaves any decision deadline in place. Each lookup, including a page marker, also checks the mission for its current visible source.

With 35,000 synthetic missions and a forced generic plan, the first lookup of three old visible rows fell from 70,000 table row reads to six. An absent source took zero instead of 70,000. Continuing from an older marker took four. `TestHistoryBurst` counts table row reads. It does not measure latency. A broad source with a selective text search may still need to scan many rows. `TestAttentionUpgrade` checks the backfill for two workspaces with the same mission ID.
