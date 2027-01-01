# Test every combination of a finite input set

A short file can describe millions of JavaScript calls. The same matrix format can also test a [bounded Boolean policy in CEL](policy-checks.md). The service requires a fresh administrator, an explicit choice of that exact set and a time limit. Registration only stores the job definitions. **Starting the evaluation and replaying it both execute the supplied code.** Use a reviewed checker in an isolated worker environment, following the [deployment guidance for protected evaluations](evaluations.md#controls-and-receipts).

Use an input matrix when every combination is valid and an independent rule can predict a Boolean answer. For irregular input sets or a result such as a seat count, use [listed cases](evaluations.md#how-to-supply-cases).

For a second team to test an actual code change, see [Check every combination after a repair](check-delivery.md#check-every-combination-after-a-repair). This local flow uses the unmodified source to approve a matrix and independently replays the changed function before exporting the review bundle.

## Try a seat limit

With `make start-checks` running, go to **Workspace → Protected evaluations**. Download **Input matrix**, choose the [file](../web/public/invitation-matrix.ndjson) and register it. In a new mission, open **Practice run → Product source** and choose **Invitation eligibility**. Inspect the manifest and confirm the combined worker time. Starting the mission hands the lead four jobs.

The program admits someone when `used <= limit`. The rule requires `used < limit`. Only active accounts with consent and an unexpired invitation can expose this mistake. There are ten valid combinations of day and expiration, and three combinations where used seats exactly equal the limit. Expect **30 mismatches** among 1,536 combinations. **Evidence** should show 1,506 passes. Jobs 1–3 each have 374 of 384 correct. Job 4 has all 384 correct. The offline replay should succeed even though the program contains a bug.

For the loopback CLI, inspect the exact file and its manifest before importing. Keep the `digest` value from `check` separately. Compare the receipt. The ID to approve is the full manifest digest, which covers both the program and expected outcomes.

```sh
export PATH="$PWD/.local/bin:$PATH"
source_file=web/public/invitation-matrix.ndjson
ensemble corpus check "$source_file"
ensemble corpus import "$source_file"
ensemble run --corpus SOURCE_ID --matrix-id MANIFEST_DIGEST "Check invitation eligibility"
ensemble watch MISSION_ID
ensemble mismatches MISSION_ID
ensemble intervals MISSION_ID > .local/invitations.trace
ensemble capacity recount --corpus "$source_file" .local/invitations.trace
ensemble corpus replay --progress --matrix-id MANIFEST_DIGEST "$source_file" .local/invitations.trace
```

The API uses the [same endpoints](evaluations.md#controls-and-receipts) and adds `matrixId` to the launch body. Neither a checker digest, a program digest nor the hash of the input rules alone starts a run. Replacing the product source in the console clears the confirmation. The terminal pairing flow cannot authorize this work. For a predeclared measurement use `--planned` on the export and `--plan-id PLAN_ID` on recount and replay.

### Following an offline replay

Use `--progress` to write an initial record, updates every 30 seconds and a final record to standard error. Redirect standard output separately to save the replay result. Each diagnostic gives `comparedJobs` and `comparedCases` for groups whose complete grade matched the export. `unfinished` maps job numbers to the count of inputs in completed non-final pages. A diagnostic can disappear with its process. It cannot grant a grade, resume a job or establish when a worker was active.

A failed matrix group distinguishes cancellation, the caller's deadline, the job's own time budget, one page reaching its six-second checker limit and an incomplete verification. During live execution, a worker also distinguishes withdrawn access, an authorization read failure, an authorization check reaching its two-second limit and an unconfirmed lease renewal. A late authorization response cannot keep a call running. Only aggregate progress and a fixed error category leave the checker. A group that stops early earns no grade. Require the command to exit successfully and compare the final result with the intended plan.

## Define the expected outcomes

The upload is one UTF-8 NDJSON record. Use the same name, brief, base, one-file program, path, function, authorization, provenance, jobs and cases fields as a listed evaluation. Add a `matrix` object. Omit case lines. The first record can contain up to 96 KiB and the canonical matrix up to 32 KiB.

| Field | Requirement |
| --- | --- |
| `axes` | One to eight arguments in function order. Give each a unique ASCII name starting with a letter, followed by letters, digits or underscores, up to 48 characters total. |
| `values` | One option for an axis. List 2–128 distinct strings, exact integers or booleans. Use one type per axis and at most 48 bytes per value in canonical JSON. |
| `range` | The other option. Two inclusive integer endpoints within ±1 billion, in increasing order. Include at least two and at most ten million values. |
| `anyOf` | One to 16 alternatives. Each contains one to 16 comparisons that must all hold. Every axis must occur in a comparison. |
| Comparison | Supply `left` as an axis name and `op` as `eq`, `ne`, `lt`, `le`, `gt` or `ge`. Supply either `right` as a different axis name or `value` as a constant. Types must match. Only integers can be ordered. |
| `allow` and `deny` | One in-domain tuple for each expected outcome. Registration evaluates both against the rules. These examples need no additional jobs. |
| `jobSeconds` | Integer from 1 through 3,600. Every attempt has its own wall-clock deadline. |
| `retries` | Optional shared allowance of zero through the lesser of 1,000 or the number of jobs. Defaults to zero. |

Use 1–35,000 jobs, with 2–4,000,000 cases in each. The declared case count must equal the product of the axis sizes. Index the tuples from zero with the first axis varying fastest. Job `j`, numbered from one, starts at `floor((j-1) × cases / jobs)` and ends immediately before `floor(j × cases / jobs)`. Every worker receives an independent copy of the input rules and a specific range. The controller checks the range against the precommitted digest at partitioning, issue, acceptance and offline recount. Coordinators receive neither the program nor the rules.

The host computes expected answers in Go. A worker generates at most 96 examples at once. For JavaScript, each page uses a new anonymous WASI instance with an additional six-second timeout and 128 MiB of guest linear memory. Each case uses a fresh JavaScript VM. Job progress must arrive in order. A bad page, interruption or timeout prevents a partial grade from counting. No model or GitHub route is available. The program and test inputs stay out of public receipts.

**Distinct tuples can still be redundant.** A rule author could introduce an irrelevant comparison, or a program could ignore an argument. Separately review the relevance of the dimensions, expected results, ownership of the supplied material and resource consumption before authorizing a large run.

### Test one object per combination

For JavaScript, set `"objectInput": true` inside `matrix` to pass a single flat object. Every axis name becomes a property in the declared order. Rules, positive and negative witnesses and input ranges use the same axis order as positional checks. Follow the [field name and input rules](function-checks.md#test-an-event-object). Keep `objectFields` off the outer definition for generated matrices. CEL policy inputs keep their own format.

## Follow unfinished jobs

The console, `ensemble watch MISSION_ID` and questions such as “How many cases are in progress?” show provisional counts during longer jobs. The worker reports the most recent complete page at lease renewal, ordinarily every ten seconds. These are counts of attempts at checking cases. They disclose no grades or inputs. They can lag, especially around a crash. The browser combines this provisional figure with already graded cases in the **Cases checked** bar.

The counter is scoped to the current executor and attempt. It can only advance to a valid page boundary before the final grade. Equal reports change nothing. A regression, a partial page or an invalid lease rejects the whole renewal group. Once a job settles its provisional count leaves the total in the same transaction. An interruption can decrease the count. Pausing discards unfinished progress. Only complete grades contribute to **Evidence** and **Activity**.

### Check whether unfinished jobs could run out of time

On a running matrix mission, choose **Check job pace** or run `ensemble pace MISSION`. The mission owner, an administrator or a security reviewer can take this sample. `GET /v1/missions/{id}/pace` accepts no query options. The browser does not repeat the scan in the background.

* A mission with a declared activity window also reports `supply` while measurement is scheduled or underway. Its `plan` identifies the owner's request, `phase` is `scheduled` or `counting`, `open` is the number of distinct jobs still without an accepted grade and `shortBy` is the positive part of `target - open`. The display warns when every remaining job is needed, then shows the minimum shortfall. After a pause changes the generation, a revision changes or the window ends, ordinary pace readings continue without applying an old target.
* For example, 10,001 accepted grades out of 35,000 jobs leave at most 24,999 jobs for a target of 25,000. Even perfect execution cannot sustain that target for the rest of the window. An open job can be awaiting verification, unassigned or expired. Seeing enough open jobs proves nothing about concurrency. Retried jobs count once. The sample never requests new work, delays a grade, changes an approval or adjusts the evidence window.
* Count graded jobs, unassigned jobs, expired leases and unexpired assignments separately. Other roles never contribute. The three percentiles summarize the reported fraction of cases for each unexpired assignment. Each job has equal weight. Missing page reports count as zero. The API expresses fractions in basis points, so `5785` means 57.85%.
* Compare an attempt only after a quarter of its budget and at least 30 seconds. A single-page job cannot report progress before grading and is excluded from that comparison. For other jobs, subtract ten seconds of reporting delay from the age and add 96 cases of allowance to the reported count. Flag a job if this adjusted fraction is still below the elapsed fraction of its time budget, capped at 100%.
* `pastBudget` counts unexpired assignments old enough to have used the whole allowance since issue. It can overlap with `behind`. An assignment can wait before its worker starts the timeout clock. The estimate uses the database's record of issue and recent renewals. It cannot prove a timeout, completion or concurrent work.
* A warning is a reason to check machine contention, the distribution of work and the cost of a new run. It cannot extend a deadline, approve new retries or change a grade. Pausing discards provisional work. Preserve the sample with its timestamp before making a decision.

#### Example with 28,000 unfinished checks

At 19:54:11.512 UTC on 31 December 2026 a model-led run on [84749f9](https://github.com/eoisa/ensemble/tree/84749f9) had nine accepted grades, 1,991 unassigned jobs and 28,000 unexpired checker assignments. A read-only database sample captured the following **provisional** signal.

| Observation | Result |
| --- | ---: |
| Assessed assignments | 27,998 |
| Behind pace under the above rule | 27,473 |
| Cases reported toward ongoing assignments | 41,429,393,632 of 64,138,178,289 |
| 10th percentile, median and 90th percentile progress | 63.76%, 64.53%, 65.26% |
| Oldest time since issue | 2,420.621 s of 3,600 s |

This reading was collected during development by a separate query. The [fixture](results/pace-window.psv.gz) has one line per unfinished job. The pipe-separated integers record Unix time in milliseconds, job ordinal, cases assigned, cases reported, age in milliseconds and milliseconds remaining on the renewable lease. The job time allowance is separate from the lease. Run `go test ./internal/core -run TestMatrixPaceRecordedWindow -count=1` to recompute the warning and check every job size and page boundary. This sample establishes neither completed work nor a floor on simultaneous workers.

### Check deadlines during a burst of assignments

A first `ensemble pace` request during the 33,600-job trial timed out after 15 seconds. The application log showed a canceled database statement. A new reading 74 seconds into the run succeeded and found 28,000 unexpired leases. Background statistics changed during that interval. The service had no captured execution plan for the original timeout.

`make pace-drill` inserts 28,000 leases and 28,000 matching receipts **in the reading transaction** on a disposable database. This keeps the new rows invisible to a concurrent [statistics update](https://www.postgresql.org/docs/17/routine-vacuuming.html#VACUUM-FOR-STATISTICS). It forces [custom and generic planning](https://www.postgresql.org/docs/17/runtime-config-query.html#GUC-PLAN-CACHE-MODE) in turn, checks progress and compares [transaction-local row counts](https://www.postgresql.org/docs/17/monitoring-stats.html#MONITORING-PG-STAT-ALL-TABLES-VIEW) on the two tables. Those counts cover sequential rows read plus index rows fetched. They exclude page reads and other tables. This drill exercises a particular growth pattern, with a single reader. It does not impose a latency guarantee on an active service.

With the [old query](https://github.com/eoisa/ensemble/blob/e83aac0/internal/core/pace.go), this drill reached the 15-second statement timeout in the first, custom-plan reading. On the same Mac, the new query took 169 ms with the custom plan and 161 ms with the generic plan, each reading 56,000 rows across these two tables. A second run took 544 and 182 ms respectively, with the same row counts. Every reading accounted for all leases, with half the examples reported in each case. The tests also rejected a missing receipt and seven changes to its identity or range. These observations come from separate disposable databases during other local work.

The deadline query looks up the unique attempted assignment [for each lease](https://www.postgresql.org/docs/17/queries-table-expressions.html#QUERIES-LATERAL). It verifies the receipt's mission, revision, task, attempt, checker and range before including progress. A missing or mismatched receipt rejects the reading. No new grants, time extensions or partial successes result from this check.

### Compare worker pools

An administrator or security reviewer can select **Check job pace** then **Compare worker pools**. Each of these buttons reads the active workspace once. **Refresh job pace** keeps the breakdown visible. The same view is available via `ensemble pace --pools MISSION` or `GET /v1/missions/MISSION/pace?pools=1`. A mission owner without one of those roles can still see aggregate pace. The extra view exposes executor pool tags, so the server checks the role on every request.

Select **Watch pools** to check immediately and then five seconds after each response while this tab stays visible. **Stop watching** leaves the most recent sample on screen. The panel retains the most recent deadline warning during that watch, including which pools appeared in the reading. The next quiet sample marks it as an earlier warning. The counts apply to a single reading. Adding them would double-count leases.

The watch ends after 30 minutes, on leaving the view or after a failed, out-of-order or ten-second request. Hiding the tab or a failed watch clears the displayed pool data. A new watch requires another click. This is a staff view with no background process. A failure can occur between readings, and signals can be delayed by a busy service or browser. Every request checks the same workspace and role as **Compare worker pools**.

Each row covers one pool with unfinished assignments. **Due soon** counts unexpired leases that will end within ten seconds of the database reading unless renewed. An expired lease no longer contributes to the median. A reassigned job appears under the new pool. A pool without unfinished work disappears entirely, so keep the timestamp if investigating a failure. The list shows up to 32 individual tags ordered by expired count, then due soon, then behind pace. Remaining pools share one row, with the median calculated over their jobs. The shared executor and older untagged receipts have separate labels.

When a pool has leases due soon, `firstDueMillis` gives the shortest remaining interval in that row at the database snapshot. It also covers the combined **Other pools** row. The server rounds down to whole milliseconds. Zero means less than a millisecond to go. A lease at its deadline is already expired and contributes no future time.

The warning compares the earliest such interval with the duration of the entire read on the browser. The browser uses the longer of its local elapsed clocks, rounded up. It never subtracts the server clock from the workstation clock. A four-second request with three seconds remaining at sampling **may** have arrived after the deadline. The outbound request could also account for the delay. The reading cannot prove that the lease expired, was renewed or still has time left. The retained warning preserves the timing of the original request. If an earlier service supplied only some or none of the due intervals, the warning says timing is unavailable.

High counts in one pool can help locate a stopped process. Check service health and the [replacement receipts](policy-loss.md) before concluding that work was lost. This view cannot renew a lease, assign credit, expose job inputs or approve another attempt.

The local burst drill with 28,000 leases and 28,000 matching receipts took 137 ms with grouping using a custom query plan and 124 ms using a generic plan. Both used the shared executor. These single measurements check the cost of the query. They do not measure warning delivery under load.

## Bound the cost

Hosted workspaces default to matrix execution disabled. Set the following `matrix` object inside a workspace’s pinned `evaluator` configuration to enable a small run.

```json
{"cases":1536,"jobSeconds":30,"workerSeconds":150}
```

These are per-mission upper limits for case count, time per attempt and total authorized worker time. The operator must allow at least `(jobs + retries) × jobSeconds`. Four jobs with one retry at 30 seconds need 150 worker-seconds. This is a conservative execution ceiling for the checker. It excludes registration, orchestration, storage and offline replay. Multiple missions can consume additional resources. The demo defaults to 2 million cases, 180 seconds per attempt and 3,600 worker-seconds per mission. The existing workspace concurrency limit, scale approvals, lease renewals and emergency controls remain in effect. Configure infrastructure limits separately. Tool usage does not debit a model account.

### Recovery within the approved allowance

[The process loss experiment](policy-loss.md) traces interrupted work through lease expiry, fresh assignment, accepted grades and offline replay.

An interrupted job must restart from its first case. Issuing the replacement lease consumes one retry from the mission's shared allowance. Pausing does not restore retries. An exhausted allowance blocks incomplete work once outstanding attempts have settled. A predeclared measurement becomes invalid on pause. Resuming the same mission cannot restore that measurement.

The host can restart a sealed, read-only matrix job when its two-second authorization check or five-second lease renewal times out. It discards the interrupted grade and all its time intervals. If the attempt can still settle, the first failure sets a two-second delay. A second sets four seconds. The third failure of the same job blocks it even with a larger shared allowance. A fresh worker must pass admission and preflight with current permissions and an unused retry. A concurrent pause or stop fences the old worker. An expired lease still follows the separate reclamation path.

Only a host timeout can request this recovery from a running checker. Explicit denials, other authorization failures, malformed checker results, guest limits, job deadlines and manual cancellation all keep their existing stop behavior. No model request, publication or other external action is retried by this rule.

`make checker` holds a workspace write open across the worker's scheduled heartbeat after a real authorization. It exercises the scheduler, PostgreSQL and the protected invitation checker. With one retry, the replacement earns one grade under its own attempt identity. All four grades total 1,506 passes in 1,536 cases. A second trial injects an authorization timeout and holds a workspace write open until the replacement's real lease renewal times out. The mission blocks, retains only completed siblings and refuses more work. The test owner stops it to inspect the final intervals.

[Migration 034](../internal/core/migrations/034_matrix.sql) replaces validation constraints on the job and grade tables. Allow time to validate existing rows under lock. The 64-bit implementation can represent up to 140 billion cases. A disposable registration test persisted 35,000 ranges with that combined size in 0.74 seconds and 5,504,300 bytes of range payload. This measures registration only. The test never executed those cases.

### When many jobs fail at once

If thousands of free matrix checkers reach an unrecoverable deadline together, each pool immediately reports one failure. Other checkers can [confirm individual returns in batches](failed-checks.md) once the service has recorded the stop. This does not change the deadline or authorize more attempts. The worker must still settle its own job if the confirmation is missing.

## Measure sustained work

`make matrix` uses a local disposable database. Four workers check 32,000 combinations in a three-person invitation queue, then a separate process replays each group. The implementation sorts the queue by tier, waiting time and arrival order. The expected result comes from comparisons between the last applicant and each earlier applicant. The test also submits a small onboarding request in a second workspace while the four reservations are live.

`make matrix-window` is an intentionally long local drill. It enables 15,185,664 combinations on the disposable first workspace and authorizes four jobs for up to one hour each with no retries. It predeclares a 30-minute window starting 15 seconds after launch and a target of **three** simultaneous workers. Offline replay can take another hour. Both commands keep reports under the printed `.local/corpus-…` path. Check `planned.json` for time below target and `replayed.json` for reproduced grades. A successful command can report a missed overlap target. The two outcomes are separate.

Only fully accepted worker grades can contribute to the [activity ledger](capacity.md). Each worker can count once at an instant. The collector compares host-observed timestamps of completed checks across pages and splits at gaps above one second. It trims clock uncertainty, including drift over the whole invocation. Queued work, heartbeat packets, parent reductions and offline replays earn no credit. These measurements rely on a trusted collector. They cannot establish exact CPU occupancy between observations or validate 25,000-worker scale.

## A measured half hour

For a separate trial with process loss and recovery during the window, see [37,044,000 protected checks](resilience.md).

On December 30, 2026 a single Apple M5 Max ran the [queue example](results/queue-matrix.ndjson) at revision [cdf8acd](https://github.com/eoisa/ensemble/tree/cdf8acd). Each of four separate worker assignments completed 3,796,416 checks using the pinned WASI tool. No model calls contributed. A second workspace completed the small onboarding exercise in 0.782 seconds including polling.

| Observation | Target | Minimum | Mean | Peak | Time below target |
| --- | ---: | ---: | ---: | ---: | ---: |
| [Declared 1,800 seconds](results/matrix-window.ndjson) beginning 15 seconds after launch | 3 | 4 | 4.000 | 4 | 0 s |
| [Whole mission](results/matrix-elapsed.ndjson) including startup and completion | 25,000 | 0 | 3.991 | 4 | 2,294.840 s |

The largest gap between observed checks in a credited span was 115.558 ms. All 15,185,664 results matched in the service and again in a separate WASI replay. The [summary](results/matrix-window.json) includes the plan identifier and replay result. Replaying a grade checks the computation. The original timing remains operator-supplied.

Run `make matrix-audit` without a database or model. The Go CLI verifies the assignment manifest and recounts the traces. A [Python check](../scripts/matrix.py) aligns the two time origins, computes the overlap independently and tests that a one-nanosecond shortfall fails. A [Node check](../scripts/verify-queue.mjs) matches the archived JavaScript against a local function byte for byte, runs that function in V8 for every combination, and compares each answer with the last applicant's rank. The counts also follow from summing over the prior applicants' possible ranks. Exactly **3,772,080** invitations qualified and **11,413,584** did not. None of the audit scripts evaluate arbitrary strings from the archive.
