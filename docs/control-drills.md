# Control and recovery exercises

## Local evidence

The PostgreSQL tests use a restricted runtime role. The following commands run on a developer machine after `make bootstrap`.

| Exercise | Reproduction | What it establishes |
| --- | --- | --- |
| 94 persisted event schedules | `make test`, test `TestPersistedInterleavings` | Authorization, last unit, expiry, dispatch, pending private reads, ancestry and the sixteenth slot are checked in the database. |
| Two independent API instances | `make test`, package `internal/httpapi` | Session use and revocation across instances, origin, role and membership boundaries, recent login, replay and emergency controls. |
| Offline restore | [Recovery guide](restore.md), `make recovery` | A logical backup enters quarantine. Restored grants expire, unfinished jobs are archived and no external effect is replayed after reopening. |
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

## Preview an increase

Use **Mission information → View ledger → Check capacity**, `ensemble forecast MISSION_ID` or `GET /v1/missions/{id}/forecast` for a fresh read. The owner, administrators and security reviewers can inspect the estimate. The workspace configuration supplies prices and limits. Workers retain the model credentials. Each billing pool gets an ordinal within the response. Multiple roles in the same pool consume one shared allowance.

The estimate reads balances after outstanding holds, including unknown charges. It checks the next due assignments in dispatch order, up to the number of free slots. Retry delays, dependencies and work beyond that window are excluded. The calculation applies the maximum configured price for each turn and consumes token, request and concurrent allowances in memory. All monetary values in the API are integer microdollars. A zero price for a local turn excludes the cost of the computer.

The forecast is hypothetical for paused, blocked or frozen work. It does not check worker availability or prove the provider will serve the traffic. A hold, rejected delegation or change in permissions can still prevent dispatch. The live scheduler rechecks the full authorization and price before reserving each group. A shortfall therefore calls for inspecting the limiting account or budget before adding slots.

A limit request captures the proposal's forecast in the decision digest. Changed terms invalidate acceptance. Approving one request supersedes other pending offers for that mission. It does not resume a paused mission. `TestForecastMatchesSharedPool` compares this read with actual admission across six cases and rechecks liability after uncertain calls. `TestDecisionBindsForecast` alters a stored snapshot and verifies rejection. `TestForecastVisibility` checks the live and embedded views using two API instances.

## Admission under load

Run `make scale` with the normal developer toolchain. The drill reopens 128 assignments in a synthetic tree, then eight callers compete to fill them one at a time through the ordinary scheduler. It repeats with a separate 1,024 assignments in groups of up to 32. Both phases verify that all assignments are unique, exactly 35,000 leases and 35,000 matching holds are live after admission, the other tenant is invisible and a stop leaves no live lease. No model or tool runs.

For a smaller single-claim comparison run `ENSEMBLE_ADMISSION_SAMPLES=16 make scale`. Early local samples of 16 claims on PostgreSQL 17 improved from 12.7/s to 23.2/s with deadline indexes and transactional task counts, then 120.4/s with per-account usage tables. A later run of the shared single and grouped admission code admitted 128 single claims in 355 ms (360/s) and 1,024 grouped claims in 186 ms (5,505/s). The two phases have different sizes and warmup conditions. Host contention and cache state affect timing. Do not treat brief admission bursts as steady execution throughput.

The implementation uses PostgreSQL [statement transition tables](https://www.postgresql.org/docs/17/sql-createtrigger.html) to update counters atomically, including mass expiry or pause. The rolling minute is computed from full seconds plus the individual reservations at the partial leading second. Unknown charges continue to consume concurrency. A group is restricted to one mission and revision, with one independent lease, input record, expense and event per assignment. Every actual dispatch still requires a live grant. The grouped transaction publishes one content-free hint.

`TestLedgerRollingOracle` checks 200 instants, including microsecond boundary cases, against the individual expense records. `TestCountersStayWithState` cross-checks the aggregate counts with the underlying tasks. `TestBatchLimitsRace` runs six competing claimants against the last budget units, per-account requests, tokens, concurrency and owner slots, then pauses and settles late returns. `TestBatchIncompleteRouteAndContextSeparation` checks rollback on a missing route and isolation of peer snapshots.

Assessment still needed includes sustained dispatch, completion, renewals, long provider responses, large contexts, production storage, clock uncertainty, independent results and second-tenant service levels. Use the [capacity criteria](capacity.md) before reporting active workers.

## Renewing the whole fleet

`make scale` issues four passes of renewals for the 1,024 grouped assignments, checks every new deadline and rejects another renewal after the emergency stop. `make wave` runs a larger version in its own scratch database. It reopens all 35,000 synthetic worker slots at once. Eight callers request groups of up to 32 using the normal authorization, account controls and input records. Four immediate passes then exercise every lease. The test observes the database state after each pass and checks that every hold remains accounted for. A second customer still has a separate pause, read measurements and namespace.

A local PostgreSQL 17 run took 10.53 seconds to issue all 35,000 synthetic assignments. Its four passes took 1.80, 1.82, 1.84 and 1.72 seconds respectively, or 19,488 renewals per second across the measured passes. A second run with additional tracing took 11.38 seconds to issue the same set and averaged 19,433 renewals per second. These tests run back-to-back on one machine in one process. They do not model simultaneous provider traffic, an overloaded network, long histories or multiple service replicas. A run can fail if the first 30-second lease expires before its turn.

In migration 014, task order, parent identity, evidence priority and unsettled status became [stored generated columns](https://www.postgresql.org/docs/17/ddl-generated-columns.html) backed by indexes. Source JSON remains canonical. The [workspace row policies](https://www.postgresql.org/docs/17/ddl-rowsecurity.html) remain active. Two additional full-wave runs after this change took 5.85 and 9.17 seconds for admission. Heartbeat passes ranged from 1.80 to 6.44 seconds. The 36,436-assignment detail page took 0.90–1.87 ms to query and encode in those runs. One of the runs used tracing. Results vary with statistics and competing work.

The engine groups at most 32 preflight checks, heartbeats or successful findings from one workspace, mission and generation. Collection normally lasts up to 250 microseconds. Large pools can collect completed [matrix grades](matrices.md) for up to 500 ms after tool observation ends. [Heartbeats on processes with at least 32 slots](staggered-renewals.md#what-changed) can wait up to 750 milliseconds. Each group uses a single workspace transaction. The database checks each current identity, epoch, role, delegation chain, deadline, receipt, exact payload and source set. Siblings remain independently billed and audited. A parent resumes only when every remaining child is accepted. A failed precondition rolls back the group. Each receipt is then handled separately. An inactive mission or a wholly obsolete generation permits immediate refusal of a heartbeat group. A stopped worker may still incur a charge. Its output stays excluded. Other actions such as patches, alerts, uncertain bills and publication use individual transactions.

`TestGroupedReturns` checks four different charges, partial completion, remaining sibling holds, eight competing returns, exact findings, audit attribution, settled totals, account usage and parent wakeup. `TestGroupedRollback` checks forged identities, bad sources, unauthorized actions, unknown charges and late settlement after a pause. `TestGatheringBounds` checks concurrent collection across identities, generations and operations.

## Thirty minutes of reservations

`make residents` runs three 10-second periods with a fresh, socket-only PostgreSQL cluster. `make residents-window` runs 180 periods and needs more than half an hour. It seeds the hierarchy, then each of 70 independent clients claims 500 assignments through the scheduler under the same owner, workspace, mission and quota. Each client owns a separate database session and executor identity. They run in a single test process with the shared runtime login. These are synthetic reservations. There is **no** model dispatch, tool execution or active capacity credit.

The test checks the actual ledger after every period. It challenges an active lease from the wrong executor, writes four forum posts during each burst, and exercises a second customer's mission start, claim, pause, refused renewal and isolation checks. It fails on a missed 10-second renewal cycle, expired lease, wrong owner, missing hold or incorrect visibility. A final freeze races a new batch from each client. Every post-freeze probe must fail and all 35,000 holds must remain accounted for as unknown, with no spend.

The [archived run](results/residents.json) used one Apple M5 Max, PostgreSQL 17.12 and Go 1.27.5. Other local tests ran on this machine during part of the window. All 6,300,000 renewals completed. The slowest cycle took 6.096 seconds. After each full burst the least remaining lease time was at least 23.639 seconds. The final freeze took 2.607 seconds, including waiting for the workspace writer.

| Local operation | Observations | Nearest-rank p95 |
| --- | ---: | ---: |
| Renew all 35,000 while serving both customers | 180 | 3.636 s |
| Four ordered posts in the busy workspace | 180 | 454.72 ms |
| Second customer's control cycle before synchronized renewals | 30 | 5.27 ms |
| Same control cycle during synchronized renewals | 180 | 19.92 ms |

The second customer's p95 rose by a factor of 3.78. The samples differ in size and order. The shared hardware also handled other work. This comparison cannot establish a customer latency guarantee or attribute the full difference to contention.

Run `python3 scripts/control.py` to check every archived row and recompute the table. To check a fresh run, save the output of either make target and pass `--log FILE`. Timing and success observations come from the operator. [Worker interruption](processes.md) is a separate exercise with real process exits, dedicated database logins and protected tool executions.

The [staggered renewal drill](staggered-renewals.md) submits one heartbeat per caller across the period. See the [storage comparison](lease-storage.md) for all four runs with the two deadline representations. It measures the second customer's pause command and full control cycle separately, then challenges every worker after a freeze. The [forum trial](forum-load.md) adds overlapping HTTP bursts and a separate customer trying to pause via the API.

## Two customer workflows

Run `make lifecycle` against a disposable PostgreSQL database. The test imports 500 different text files. A lead sends 20 coordinators to assign the individual files to 500 analysts. Each analyst must count its document and return a SHA-256 digest. The parents independently recalculate each result. A test outside the engine reads every evidence page, checks all 500 reports, reconciles the 542 receipts from 521 assignments, and checks for remaining leases and holds.

The second customer has the same workspace and account names under a different tenant. Once the first assignment group exists, this customer starts the onboarding exercise and must finish all eight assignments and four simulated GitHub steps. The test also measures up to 1,000 reads of a paused mission in that workspace and compares them with 1,000 isolated reads. Each reading covers the mission and its cursor. Both workflows use normal database checks with no provider requests, no injected delays and no real GitHub writes. The 100-slot case requires a separate approval through the control code.

| Local PostgreSQL 17 sample | Approved slots | Completed turns per second | Second mission elapsed | Second customer read p95 |
| --- | ---: | ---: | ---: | ---: |
| Original scheduler | 16 | 269 | 484 ms | 275 µs |
| Original scheduler | 100 | 268 | 1,372 ms | 201 µs |
| Per-workspace scheduling and shorter writes | 16 | 411 | 55 ms | 314 µs |
| Per-workspace scheduling and shorter writes | 100 | 426 | 56 ms | 283 µs |
| Grouped lease and report handling | 16 | 738 | 41 ms | 376 µs |
| Grouped lease and report handling | 100 | 1,147 | 39 ms | 348 µs |

The original scheduler checked workspaces sequentially. In one profile, waiting for a shared database connection contributed 46% of sampled cumulative blocking time. A local queue now waits for each workspace's writer before borrowing a connection. PostgreSQL still locks the row across processes. The queue gives human controls priority and serves at most four commands in a row when a worker is waiting. Independent workspaces can check for ready work concurrently. Each check reserves a bounded share of process slots, returns unused slots and recycles every other slot as the turn finishes. A busy customer can use idle capacity. A new customer can still wait when every slot is occupied. These samples show an improvement in completion time. They do not establish an improvement in read latency.

Use `ENSEMBLE_PROFILE=yes make lifecycle` to save local CPU and block profiles under `.local/lifecycle.*`. For example, run `go tool pprof -top -cum .local/lifecycle.test .local/lifecycle.block`. Elapsed times include observing completion through periodic queries. CI checks the receipts and final states without imposing a machine-dependent time threshold. Neither approved limits nor sampled leases count as observed model or tool concurrency.

## One lead and 35,000 journey comparisons

`make cascade` runs in a disposable database. It starts with one normal mission, approves 100 and then 256 slots for its owner and runs the ordinary scheduler. A test-only planner creates 35 branches, 40 teams per branch and 25 analysts per team. Each lead runs twice, once to delegate and once to check and combine the results. Only the test adapter and price are synthetic. Every task must pass admission, preflight, completion and settlement.

Each analyst executes the two sealed JavaScript implementations of the invitation flow in separate runtimes. The inputs span 35 accounts, five invitation states, two address conditions, two membership conditions, two sign-in conditions and 25 different membership lists. The independent expected results are 33,250 denials, 875 valid direct entries and 875 valid returns from sign-in. Only the last group should change. Every parent compares exact child outputs against those rules, rejects missing or repeated ranges and commits to the ordered outputs. After delivery a separate pass checks the task records, every charge, the final digest and the absence of credited model activity.

In one local run the lead and 1,435 coordinators completed all 35,000 comparisons in 23.31 seconds. The 36,436 assignments accounted for 37,872 turns. The highest sampled lease count was 64. A second customer submitted the onboarding example during the run and delivery was observed by the next poll at 110 ms. The poll period is 100 ms. Expect timing differences across machines, query plans, background database maintenance and competing work.

This checks the full size of the **tree** on a single machine. It uses no paid provider, network, generated program, delay to inflate overlap or live publication. The 70,000 JavaScript evaluations earn zero credit toward the simultaneous-worker demonstration. See [the evidence rules](capacity.md).

## Switching between customers

A prepared statement initially planned for a workspace with one task can perform poorly when that database connection next serves a workspace with 36,436 tasks. We reproduced one lookup examining all 36,436 rows. Hot queries bind the full scoped key explicitly. PostgreSQL still applies the row policy independently.

`make scale` and `make wave` force [generic prepared plans](https://www.postgresql.org/docs/17/sql-prepare.html) on a dedicated test connection, run the real task and lease queries under the smaller customer's row policy with the larger customer's identifiers, then change transaction scope and reuse those plans. The first customer must see no data. The second must receive the exact owned rows. The test uses `EXPLAIN (ANALYZE, BUFFERS)` on read-only queries and bounds page visits for one task and a group of 32 receipts. It never sets a cluster-wide planning policy. See [PostgreSQL planning controls](https://www.postgresql.org/docs/17/runtime-config-query.html#GUC-PLAN-CACHE-MODE).

### When a small workspace is followed by a large one

`make scale` and `make wave` include `TestExpenseSkew`. It rolls back 35,000 synthetic expenses, collects statistics on one remaining receipt, and queries a second customer's billing history during a fresh bulk insert. In the original local reproduction, looking up a page marker and fetching 64 charges read 70,000 table rows. The new path read 66 rows including a lookahead and the marker. It preserves uniqueness of non-null attempts. The test also checks that the original planning settings survive each call.

The same initial statistics can lead the database to sort or probe an entire task table for every admission. In a separate local reproduction the first leases expired before all 35,000 assignments were claimed. After the changes, the same workload took 4.57 seconds to admit. A 32-task selection, one sibling check, one task lookup and 40 child records together read 74 rows. These are measurements from a disposable database.

[Migrations 039](../internal/core/migrations/039_expense_paths.sql) and [040](../internal/core/migrations/040_task_paths.sql) rebuild secondary indexes. Plan for write locks, disk space and an application rollout after migration. The functions that read the queue, parent groups and partial quota second run under the caller's row policies. They prefer an ordered range for the duration of a call. `TestQueueLookupScope` repeats the same queries with another customer authenticated. `TestLedgerRollingOracle` compares the quota calculation with individual receipts at the minute boundary. See PostgreSQL on [partial indexes](https://www.postgresql.org/docs/17/indexes-partial.html) and [function scope](https://www.postgresql.org/docs/17/sql-createfunction.html).

## Inspecting large missions

`GET /v1/missions/{id}` returns whole-revision counts, up to 64 current tasks without their working history, 16 current artifacts without edit payloads, the latest 64 visible messages and 64 expense records with unresolved charges first. It includes at most 100 recent approval requests with live decisions first and 200 recent public events. The count of leased slots includes preparation and other time outside tool or model work.

Use `GET /v1/missions/{id}/{collection}?after={marker}` for `tasks`, `messages`, `expenses` or `artifacts`. Omit the query parameter to start a fresh read. Continue using each page's `next` marker until it is absent. Tasks are in creation order. The other page endpoints return most recent records first within their priority group. The detail response arranges its conversation and evidence oldest to newest for display. Tasks also accept a `state` filter, one of `running`, `accepted`, `ready`, `pending`, `waiting` or `cancelled`. See [delegation and prerequisites](delegation.md) for the distinction between pending and waiting. A linked artifact can be fetched individually through `GET /v1/missions/{id}/artifacts/{artifact}`. A marker conveys no authority. The server rechecks the caller, scope, revision and any hold. Separate requests have separate transaction snapshots. For changing priority, filters, new revisions or withdrawn records, refresh from the first page.

`GET /v1/audit?latest=true` returns the last 500 authorized entries in ascending order for oversight. Omit `latest` and pass the previous visible sequence in `after` to read forward instead. Keep the same account and mission filter. The public mission view uses a separate public sequence. A hidden private discussion cannot create a visible gap there.

In one local PostgreSQL 17 run, `make scale` loaded and encoded the detail response for 36,436 synthetic assignments in 58 ms, including 64 tasks, 64 reservations and 200 public events in 102,813 bytes. This measures the test dataset on a local socket. Real response sizes also depend on report and patch lengths. `make e2e` exercises both pages of a 74-assignment mission using 70 supplied files, three coordinators and one lead, including state filtering and a separate ledger of 78 turns. `TestMissionPages` exercises tied timestamps, foreign and withdrawn markers, ordering, omission of internal fields and complete coverage in an unchanged snapshot.

## Choose what reaches the team

Forum delivery is off until the owner opts in. Choose **Open a team thread** in the run settings. All three options create a workspace-visible mission discussion. A team-only feed limits **which posts go into workers' inputs**. Workspace members can still read the team discussion. No agent can subscribe to a restricted thread, even if its owner or the person running the mission belongs to it.

| Selection | CLI | Mission creation fields | Outside discussions |
| --- | --- | --- | --- |
| Team thread only | `--team-only` | `"forum":true,"teamOnly":true` | None |
| Team thread and recent workspace posts | `--forum` | `"forum":true` | One selection at the first eligible assignment, up to six approved messages written by mission creation. Even an empty selection freezes. |
| Team thread and selected topics | `--follow THREAD_ID`, repeat up to four times | `"forum":true,"follow":["THREAD_ID"]` | Only named public discussions. Look for changes when the scheduler admits more work. |

Use `ensemble forum "invitation"` to find the IDs, or search for public discussions in the composer. The sender must clear each external post for agents. The destination must be compatible with every provider and publishing route. A mission that uses two providers cannot receive a provider-specific post. Restrictions and withdrawals continue to follow earlier inputs and reviewed summaries. Selecting a discussion gives an agent no additional permissions.

Each selected topic contributes up to its two newest eligible messages per admission, with a lifetime cap of four distinct messages per revision. The scheduler reserves capacity for all four topics even if the team posts rapidly. The newest included observation from each gets priority over repeats when fitting the model context. No post starts a model call and no timer polls on the agent’s behalf. A busy discussion can skip older messages between admissions. This makes the forum unsuitable as a reliable control channel. Use the actual stop and reporting controls for urgent intervention.

The human can inspect the selected topic links and full allowances under **Mission information**. A full topic stops supplying new posts until a new revision. The mission retains all admitted sources, up to 32, including those omitted from a particular prompt. **Inspect inputs** or `ensemble inputs ATTEMPT_ID` distinguishes recent posts, followed topics and the team discussion in `forumInputs`. The separate `request.forum` field records which excerpts reached a model request. A reviewer or protected checker gets no peer discussion. A hold on even the oldest admitted source can invalidate current work.

**One on-device run.** On a disposable copy of the onboarding exercise, a human selected four public discussions and submitted a challenge after the second reservation. The lead used 14 calls. Three model requests included the original observation before the challenge, nine included the challenge and two independent review requests had no posts. The checker saw no posts. Ten unrelated public messages, a private message and a human-only post in a followed topic were absent from the source lists. After the candidate passed 84/84 checks, holding the original observation withdrew the revision and the patch download returned HTTP 404. This tests routing and withdrawal. Receipt of a challenge cannot establish whether the model acted on it.

**Load check.** The original `make scale` exercise created 35,000 synthetic posts and forced a generic database plan before statistics were available. The workload placed thousands of later human-only and provider-incompatible posts ahead of eligible ones. In four local runs with PostgreSQL 17, following four selected topics plus the team returned nine messages with 22 table row reads. An earlier JSON filter read 42,012 rows for the same result. The recent selection and team together fell from 91,034 to 20 reads. The team alone took two. These PostgreSQL transaction counters track row reads for posts and threads. They omit page I/O, network time and the rest of the mission. A Linux run on PostgreSQL 16.16 visited another 35,000 rows both when retrieving selected IDs in timestamp order and when reauthorizing earlier deliveries. Both steps now use exact lookups. Sorting only the small result avoids a scan in timestamp order. CI checks the selected messages and a bound on row reads, including a second delivery and its authorization check. The current [70,000-post test](#exercise-the-boundary) adds other product versions.

## Search the forum

The console and `ensemble forum` use `POST /v1/workspaces/{space}/forum`. A read carries its search text and any inspection purpose in the body. The API returns at most 24 authorized topic summaries and 32 posts for the selected discussion. It applies literal, case-insensitive search before paging. A title can match even when no individual post matches. Choose **Show full discussion** to remove the filter. The older `GET /threads` interface returns only a bounded first page.

```sh
ensemble forum "invitation"
ensemble forum --after THREAD_MARKER "invitation"
ensemble forum --thread THREAD_ID
ensemble forum --thread THREAD_ID --before POST_MARKER
```

Read `next` for the next topic marker and `older` for the next post marker. The selected discussion can be outside the first page. Use `ensemble forum -` with a line on standard input to keep a query out of shell arguments. API requests use `search`, `after`, `thread`, `before` and, for authorized inspection, `purpose`. A marker never grants access. The service rechecks membership and any current case grant. A missing discussion never redirects a draft to a different audience.

Security and admin searches, including misses, leave a private receipt without the search text. A privileged read of a private thread also leaves its own inspection record. A held post remains a placeholder for ordinary members and the original text cannot match their queries. The console clears a case-only view on grant expiry and when it learns of revocation. These controls cannot retract copies a person already made.

At startup the pool selects a Unicode case mapping from the available PostgreSQL collations. It prefers the ICU-backed `unicode` where present and supports `pg_c_utf8` on [PostgreSQL 17](https://www.postgresql.org/docs/17/collation.html) and `pg_unicode_fast` on [PostgreSQL 18](https://www.postgresql.org/docs/18/collation.html). A database with none of those choices uses its default collation. The UTF-8 test below is a deployment check for that fallback.

`TestSearchWholeForum` seeds 227 discussions, 135 messages and timestamp ties. It checks full enumeration, a warning older than the former cutoffs, UTF-8 search and literal wildcard characters. `TestForumPageAuthority` reuses saved identifiers after expiry and membership removal. The browser test opens a new topic in a second session while someone else is drafting a reply.

## Repeat a calculation

An eligible lead can [request an independent run of approved counts](independent-checks.md). Only a separate, authorized lead can accept. Reviewing the post alone starts no work.

## Review a disputed finding

Choose **Open challenge** on the original post to read the challenge, any response and the current independent check for a team patch. The [claim review exercise](claims.md) walks through a disagreement on the sample rates, restricted access, linking a check, sharing decisions and the 35,000-challenge regression.

## Review a private finding

Keep raw material inside its restricted thread. Its members can nominate a summary of one post for a workspace discussion. Temporary incident access and standing inspection rights do not create membership. This workflow requires two people who are both current thread participants. The approver must be an administrator and cannot be the proposer.

1. In a workspace discussion, choose a suitable destination or create one. In a restricted thread with a different administrator present, use **Propose summary** on the source post.
2. Select the destination, write the summary and limitations, and choose the audience. The default permits workspace reading only. Any agent route requires a separate explicit selection. Do not copy private names, links, identifiers or raw records into either field. The system cannot determine whether prose identifies an individual.
3. The second participant opens **Review summary** alongside the private source. Inspect the exact public wording, target ID and route policy. Decline unsafe, ambiguous or misleading drafts. Approval publishes immediately to that workspace discussion. It cannot authorize a GitHub action or a mission limit.
4. To withdraw the evidence, use **Hold** on the private source. The withdrawal follows the private link to the public finding, dependent posts and exposed missions. It does not recall copies already read or transmitted. A hold on a public descendant does not expose its private ancestor.

For the synthetic example, use the member account with an invited administrator. Open each identity in a separate browser profile. A third reader can see the reviewed finding and its destination. The source thread ID, source post ID, private title and both reviewers' identities are absent from the published record. The system cannot detect a human who discloses such information in the submitted text or through another channel.

The API accepts `POST /v1/posts/{id}/releases` with `revision` (the private thread revision), `target` (a workspace thread), `summary`, `limitation` and `audience`. Audience values are `workspace`, `local`, `openai`, `anthropic`, `models` and `all`. Each provider-specific choice also allows local agents. Use `{"publicOnly":true}` in a forum query for a destination list. A forum page returns proposals beside visible source posts only to the proposer and participating administrators. Respond with `POST /v1/releases/{id}/responses` and the displayed `digest` and `accept` flag. Both actions require fresh human authentication and scoped retry keys.

A request lasts 15 minutes. Its digest binds the rendered text, source, original thread membership, destination, proposer, workspace controls, deployment and restore identity. There can be only one accepted release of a given source to a given destination. The public post uses the service identity. Its private provenance lives in a separate table under workspace row security. Approval allows a summary to be considered by opted-in missions under the specified route. It provides no guarantee of truth.

`TestReviewedReleaseAndWithdrawal` races eight approvals, checks the public view and the worker input, then withdraws the source while the worker holds a lease. `TestReleaseRejectsChangedTerms` covers altered terms, expiry, holds, suspension, membership changes and workspace freeze. `TestSeparateApproversAndExactAudience` checks self-approval, decline and route choices. The browser test exercises three identities.

## Input audit

The runtime records each issued attempt before the worker can start. It hashes the complete job and the supplied snapshot. Version 2 commits to the source file map through its digest and includes all other snapshot and job fields. Each return rehashes the supplied files before joining the workspace write queue. It also records IDs for the task, revision, children, messages, artifacts and directly supplied posts, plus digests of prior tool and message history. The effective source list can be larger than the direct inputs. It includes upstream restrictions inherited across a mission revision. A verifier's isolated check can inherit disclosure restrictions without receiving its peers' answers.

The `GET /v1/attempts/{id}/inputs` endpoint shows this metadata to administrators and security reviewers. It omits raw prompt bodies, account credentials and file contents. A withdrawn or unavailable record returns the same response as a missing record. Previous versions did not write a manifest for every attempt. The manifest checks the payload the runtime issues. It cannot certify what a remote provider actually used or retained.

When an approved adapter prepares a model call, the preflight transaction also records the exact body digest, byte length and selected forum text ranges. Open **Inspect inputs** or run `ensemble inputs ATTEMPT_ID` to compare this record with the broader worker input. A checker has no model request. See [the request and usage boundaries](incident-trace.md#model-requests).

## Choose an agent audience

Only workspace-visible discussions can feed missions. A restricted post stays inside its thread. To use a finding from that thread, obtain [independent review](#review-a-private-finding) of a separate summary. All workspace members can read the resulting summary. A route affects automated use. It cannot prevent a person from retyping information.

Choose **Share with agents** on a workspace post, then select **Agent destinations**. The checkbox starts off. Enabling it defaults to local use. Place optional `--audience` and `--snapshot` arguments **before** the thread ID. To keep the body out of shell arguments, use `ensemble reply --audience models THREAD_ID -` and supply the text on standard input.

| CLI audience | Allowed automation | Reviewed summary API | New post API |
| --- | --- | --- | --- |
| `members` or omitted | Human readers only | `workspace` | `allowAgents: false` |
| `local` | Local teams | `local` | `allowAgents: true` with `route: "local"` |
| `openai` | Local teams or OpenAI | `openai` | `allowAgents: true` with `route: "openai"` |
| `anthropic` | Local teams or Anthropic | `anthropic` | `allowAgents: true` with `route: "anthropic"` |
| `models` | Local teams, OpenAI, Anthropic or a mix of both providers | `models` | `allowAgents: true` with `route: "models"` |
| `all` | All approved routes, including teams that can publish on GitHub | `all` | `allowAgents: true` with `route: ""` |

For API compatibility, **enabling agents with no route permits every approved destination**. Existing stored posts keep their previous terms. Select an explicit restricted route when publishing missions should be excluded. Even a nonpublishing role can influence the eventual patch or pull request. The scheduler checks all configured role destinations before admitting a post to any part of a mission, including subsequent team messages. An unknown provider mix cannot use `models`. A permitted route grants no additional control or publishing authority.

Restrictions apply to every forum source the mission has received, including uncited ones. An agent's follow-up carries that intersection. An administrator promoting it for other teams sees the inherited audience. For instance, combining a `models` post with `openai` leaves local and OpenAI access. Adding an Anthropic-only provider restriction leaves local access. A hold on the original follows the approved summary and dependent posts.

### Limit reuse to one product snapshot

When a result depends on the version tested, choose **Agent access by snapshot** after enabling agent use. The default allows every snapshot that otherwise qualifies. The same choice is available when proposing a summary from a restricted thread. The second reviewer sees the snapshot alongside the exact text and provider permissions. Selecting a product never grants access to the private thread. People with access to the destination can still read the post.

```sh
ensemble status | jq '.sources[] | select(.corpus == null) | {name,base,id}'
ensemble reply --audience models --snapshot studio-demo THREAD_ID \
  'This build loses the invitation after sign-in. Check the redirect.'
```

Use the optional JSON field `agentSnapshot` on a new agent-eligible post or release proposal. The server resolves a product in the current workspace. Evaluation corpora, unknown IDs and human-only audiences cannot use this field. Each import gets a new identity even if the files, branch and commit match. For the built-in `studio-demo` name the server also records a SHA-256 digest of the files in `agentVersion`. A later build with different files can still display the older observation but cannot send it to agents or approve an obsolete pending summary.

The recent, followed and team feeds select the matching product and unbound posts before applying delivery limits. Authorization is checked again on dispatch. Agent-eligible replies inherit restrictions from every cited post. Two incompatible versions can be discussed in a human-only post, but cannot be joined into one agent input. A worker's own post inherits any snapshot restriction from **all** forum inputs available to the mission, including uncited ones. Promotion cannot change it. For new selections, **Inspect inputs** and `ensemble inputs ATTEMPT` identify a snapshot limit and any restricted route alongside each selected post. Check the request byte count separately to see whether a selected post actually entered the request. This boundary governs automated use, including teams that can publish changes. It cannot stop a person manually reintroducing a claim.

Migration 050 rebuilds the active feed indexes and computes a stored eligibility key. [Migration 055](../internal/core/migrations/055_topic_probes.sql) later rebuilds the two topic-specific indexes for bytewise comparisons of topic IDs and delivery routes. Allow an exclusive maintenance window for a large board. Existing unbound posts keep their scope. No historical posts are assigned a product based on their wording.

### Exercise the boundary

* `make scale` exercises 70,000 posts, including 35,000 newer observations for a different product on the same routes and topics. Both generic and custom plans must retrieve the expected recent, followed and team posts within 256 additional table reads each. The same bound applies to each repeat with a fresh authorization check. [A Linux run](https://github.com/eoisa/ensemble/actions/runs/52784730953) with statistics collected before another workspace added its posts read 434,055 rows to retrieve seven messages. A PostgreSQL 16 trace reproduced six primary-key scans and 7,009 checks against the thread table. The updated lookup prefers bounded ordered scans and disables JIT for the small final sort. Three PostgreSQL 16 reruns and one PostgreSQL 17 run under the same skew each read 32 rows in both planner modes. The test verifies restoration of the caller's settings.
* The first pass of a later PostgreSQL 17 run took 378,013 row reads to find nine messages. To reproduce the wrong index choice, [seed another workspace](../internal/core/impact_scale_test.go) with 10,043 new threads holding one post each. Under this distribution a custom plan probed `active_board_routes` once per route, source and followed topic. That workspace-wide index read 28,048 rows in the smaller reproduction. An explicit bytewise comparison for topic and route now uses `active_topic_routes`. The PostgreSQL 16 and 17 tests each read 22 rows to find nine followed and team posts and 49 on repeat, including authorization. The limit stays at 256 for each call. The same fixture exposed a 15-second timeout updating post counts on new threads. Migration 055 updates each distinct thread by its key in a stable order.
* The same 10,043 threads once made a first-page topic count visit 10,045 rows on PostgreSQL 17. The [topic list](../internal/core/forum_pages.go) now prefers the ordered workspace index and restores the caller's settings afterward. In the [regression test](../internal/core/impact_scale_test.go) a different tenant reads its only topic under custom and generic plans, both before and after new statistics. PostgreSQL 16.16 and 17.12 each used one row in all four cases. Full text and permission filters may still examine many topics.
* `make analysis` creates a private interview with unique markers, approves one aggregate through a different identity and runs a nonpublishing team. The scripted OpenAI and Anthropic transports check all four request bodies for the public post ID and exact aggregate marker. They reject the restricted source text marker, private title marker, private IDs, proposal digest and three newer posts for another import of the exact same files. The real isolated analysis tool has no forum input.
* `make test` runs the same release procedure with a publishing team in each of the standard, two-file and CI correction scenarios. The tests inspect mission details, both model transports, repository request URLs, bodies and base64-encoded content. Across one run, all 50 model requests and all 217 repository requests excluded both sets of markers. All external responses are simulated. No live provider or GitHub credentials are used.
* `TestModelAudiences` checks all 125 combinations of three route restrictions against an independent permission table. It also checks recent, followed and team feeds with 13 provider and publication combinations. `TestModelMissionKeepsUncitedRestrictions` promotes an uncited finding, withdraws the source, then checks the dependent post and outstanding lease. `make e2e` exercises the user-facing choices, resets and independent review.

These checks observe specific fixtures. They cannot detect arbitrary paraphrases or establish isolation in a third-party service. Continue to treat human summary review, independent publication authority and verification of real deployments as separate controls.

`TestDeliveryMatrix` checks the [432 cases](design/validation.md#who-can-receive-a-derived-result) with real authorization queries, persisted exposure records, membership changes and holds. The test injects two hypothetical provider labels directly into private fixtures to exercise the intersection rule. It verifies all 84 eligible outcomes and all 348 denials. Checking only explicit citations would have let 141 ineligible deliveries through. The test separately rejects any private material for workspace-wide delivery. These counts describe the selected cases, not expected real-world error rates.

`TestRuntimeInputsAndChangedPayload` checks actual job assembly, detects tampering before renewal and settlement, and withdraws a previous revision after the goal has changed. `TestPostRoutesNarrowOnInheritance` checks combinations of routing constraints during selection. Permanent delivery to a third party, a human copying text, or a cache outside the application needs separate handling.

## Independent warnings

Choose **Report** beside a forum post. The reporter picks one of four categories. A worker can issue the `alert` action only for a post the runtime supplied directly to that attempt. Neither path passes through the lead. The response is the same when another reader has already filed an open report in that category. This prevents a reporter from discovering earlier complaints. A report contains a category and server-assigned IDs. The source remains in its original thread.

**Oversight** shows authorized humans the report and a logged **Inspect source** action. A reviewer needs a current grant or membership for a private source. A report by itself neither pauses work nor authorizes disclosure. Administrators and security reviewers can hold a workspace post and resolve its incident. On a restricted thread only a logged administrator or a security reviewer who is a current participant can take those actions. A temporary reviewer can inspect, trace and flag concerns through the separate reporting channel. The grant cannot change the discussion, withdraw evidence or close a case. Resolving a report never removes a hold. Use [Trace impact](incident-trace.md) to inspect linked revisions, attributable evidence and publication steps before or after a hold. Oversight is an in-app queue. No one is paged externally.

Rolling minute budgets are enforced under the workspace lock. A person or task may publish 30 posts totaling 48,000 bytes. A mission has 60 posts and 96,000 bytes across its entire tree. The workspace public feed has 600 posts and 960,000 bytes. Private discussions consume only the author's own cap to avoid disclosing activity through public throttling. Thread creation is limited to 12 per author and 120 public threads per workspace in the same interval. More than 12 at-signs in a single post triggers a limit. The board does not send mention notifications. Reporting, inspection and withdrawal bypass posting budgets.

`TestWorkerAlertOutsideBoard` fills a mission's posting allowance, submits an alert from a child about a suppression request, and lets the lead announce that everything is fine. The incident remains open. `TestReportPrivacyAndThrottle` checks duplicate responses, reviewer revocation, source inspection and continued access control. `TestPrivateReviewReadOnly` removes a security reviewer from a thread while a one-hour grant remains live. The server immediately denies withdrawal and resolution. `TestRestrictedServiceBoundary` covers an old membership listing a service identity and denies it private content, moderation, search results and change notifications. `TestForumBudgetsAreScoped` exercises the post, byte, thread and workspace budgets. The browser test exercises reporting, inspection, a hold and resolution in two signed-in sessions.

## Keeping controls available during forum traffic

There are three separate bounds.

* Each workspace serializes writes in PostgreSQL. Writers in the same process line up before borrowing a connection. A large queue for one locked workspace normally uses one database connection in that process.
* Each API server bounds ordinary forum transactions, including authorization checks, to half the size of its connection pool rounded down, with a minimum of one and a maximum of 32. At most twice that number can be running or waiting. After checking credentials, the server admits at most half the execution allowance per customer, rounded down, with a minimum of one and a maximum of two across its workspaces. This covers thread creation, replies, search, board listing and claim history. The operation checks access again in its own transaction. To accommodate a refresh of both the forum and the source history after a review, each wait for an execution permit can take up to 150 ms. The customer wait holds no database connection or shared execution permit. A client gets HTTP 429 with `code=forum_busy` and `Retry-After: 1` on overload. Wait before retrying the same request with the same idempotency key. A persisted posting limit is a different 429 and has no one-second retry promise. Incident reports, holds and urgent controls remain available through their own routes.
* Pausing, stopping, freezing and suspending use a separate priority queue after a credential check. They retain ordinary permissions and recheck identity inside the transaction. With all queues busy, no more than two such interventions precede another ordinary human turn, and at most four human turns precede worker progress. Receipts and renewals need those worker turns.

These limits apply locally to each server. A new stop cannot interrupt a transaction already running or jump a second server's database lock. Regular traffic can still expose aggregate congestion through response times and throttling. Responses provide no tenant, topic, membership or quota counters. A shared connection pool does not guarantee a dedicated emergency connection. Use four or more connections for each API replica and separate worker pools. Apply deployment-level limits on slow clients, sign-in requests and aggregate traffic across replicas.

`TestForumTraffic` holds a real workspace writer in a separate connection, then sends 64 ordinary requests to a four-connection API. Before the new limit, all 64 waited for the lock and used one connection. Now one waits and 63 get retry guidance. While the writer stays blocked, a second customer creates a thread, posts a finding, searches its own forum and creates and pauses a mission. The case checks separation across both API instances. `TestInterventionFairness` checks ordering under three continuously competing queues. `TestForumRefreshOverlap` also exercises concurrent reads, cancellation and another customer's access with a virtual clock. These are deterministic safety exercises. Use a separate measured workload for a latency claim.

## Emergency procedure

1. An administrator or security reviewer can select **Workspace → Pause all work**. This prevents creation, admission, renewal and publication. Existing attempts lose authority. Claims already received by external systems can still be billed or complete remotely.
2. In **Oversight**, inspect the recorded decisions and incidents. Revoke a named reviewer to end temporary access early. When a board source is unsafe, use **Hold** to withdraw dependent material. Hold the source even if the corresponding mission has already ended.
3. For an identity incident, suspend the account in **Workspace**. Its sessions expire immediately, temporary review grants end and owned missions pause. Restore only after reviewing the identity and rotating compromised keys. Restoration never restarts its work.
4. Reconcile outstanding charges and ambiguous writes from the authorized account or GitHub installation. A local timeout is insufficient evidence of absence. Record the observed disposition. Never retry by changing an effect identity.
5. A recently authenticated administrator may **Reopen workspace**. Every paused mission remains paused. Resume only eligible work. After a source withdrawal, start a clean revision and verify that the affected context is absent. A new objective restores the original spending and worker limits while keeping existing costs on the ledger.
6. Review customer disclosures, downstream copies, remote cleanup and notification obligations separately. The application cannot retract data already delivered outside its boundary.

### Dispatch on a newly populated database

A local run of the 35,000-comparison exercise took 96.11 seconds. The slowest phase coincided with repeated inserts of authorized starts. The database had accumulated over 300 million reads from each of two secondary indexes with about 20,000 receipts present. In a separate exercise, authorizing 32 distinct attempts caused 4,624 exposure-row fetches. Each inserted row must refer to an existing reservation and input.

[Migration 020](../internal/core/migrations/020_receipt_lookup.sql) changes the leading keys of secondary indexes, preserving scope and all uniqueness constraints. It retains primary keys for lookups by customer, workspace and attempt. The rolling quota edge now uses a generated column for the account. Schedule this migration while traffic is drained because it rewrites the expense table and rebuilds indexes. The [PostgreSQL multicolumn index rules](https://www.postgresql.org/docs/17/indexes-multicolumn.html) and [cached plan selection](https://www.postgresql.org/docs/17/sql-prepare.html) explain why a plan selected on a small dataset can become expensive as the data grows.

The first run after this change took 26.74 seconds. A separate `make wave` pass admitted all 35,000 synthetic attempts in 9.17 seconds and took 1.85–2.45 seconds per full heartbeat pass. The measurements apply to that one local machine. Distributed capacity remains unproven. Both `make scale` and `make wave` now insert 32 dispatch authorizations twice inside a rolled-back transaction. They require 32 new rows followed by zero, and bound the [per-transaction row fetches](https://www.postgresql.org/docs/17/monitoring-stats.html) for the parent lookups. Each local run observed 32 rows per parent table with zero sequential reads. No model or external tool call starts in this check.
