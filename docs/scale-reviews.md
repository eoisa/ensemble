# Ask for the next worker limit

A lead can meet a hard concurrency limit while it still has a large backlog. The owner can ask the scheduler to flag that moment, review a concrete estimate and make one decision. With no response the team keeps its existing limit. Nothing increases automatically.

## Start a mission

1. Sign in as a workspace administrator. In the new mission settings, choose **Suggest larger limits when all worker slots are in use**. The option starts off. It is unavailable for on-device model runs or a workspace capped at 16 slots or fewer.
2. Enter the highest limit worth considering. An evaluation cannot ask for more slots than it has jobs. Above 1,000 the operator must have enabled large runs and you must confirm the extra checkbox. Confirm the selected input and any separate publication, matrix or measurement options.
3. Start the mission. In a hosted workspace use a fresh browser sign-in. Open **Review queue** to see a request. The mission view shows the amount, why it is proposed, a forecast and its expiration.
4. Choose **Approve increase** to authorize only that step. **Decline** ends the sequence. **End suggestions** cancels an outstanding suggestion and turns off future ones. It leaves existing limits and work unchanged. To halt work use **Pause** or **Stop**. Check [individual returns](recall.md) and outstanding charges afterward.

For a registered corpus on the local demo, an example is `ensemble run --corpus SOURCE --review-slots 24 "Check every invitation"`. Substitute the source ID. A decision matrix still needs `--matrix-id DIGEST`. Use `--review-large` only for a ceiling above 1,000. Linked hosted terminals cannot opt in or approve. Use `ensemble decisions MISSION_ID` to locate the browser review.

For browser integrations, `POST /v1/workspaces/{space}/missions` accepts the optional fields `reviewSlots` and `reviewLarge`. The response from `GET /v1/missions/{id}` includes `mission.scaleReview.through` while enabled and `mission.scaleReview.pending` after a suggestion. The owner can send `end_scale_reviews` with the current revision and generation to the mission commands endpoint. Use the same authenticated session, origin protections and idempotency rules as for other commands.

## What triggers a request

Missions start with at most 16 slots. A 25,000-slot ceiling permits steps to 100, 1,000, 5,000, 10,000 and 25,000. An intermediate ceiling such as 24 stops at 24. The final supported step is 35,000. The owner can also [request a specific change](control-drills.md#preview-an-increase) manually.

A worker looking for work can ask the scheduler to consider an increase. Under the workspace lock the scheduler checks the following conditions.

* The mission is running at its current limit. Every slot has a lease and the ready count is at least the entire increase.
* There is no outstanding suggestion, other current decision, open incident or unresolved external call.
* Processes on the current deployment reported at least the proposed number of configured slots in the last 30 seconds. [Check-ins](worker-pools.md#check-the-worker-processes) can include shared or recently lost capacity. They can suppress a request but cannot grant authority.
* The extra slots fit the owner and workspace limits. Enough work is eligible immediately. The next assignments fit the remaining mission and workspace budgets, provider limits and matrix retry allowance. The forecast stops at a matrix job that cannot be reissued, just as admission does.

The scheduler checks a full backlog at most once every ten seconds per mission. It can miss short bursts. A request records the policy, ceiling, proposed step, owner, revision, generation and forecast in the decision digest. An authenticated owner must accept within 15 minutes. A model output, forum post or process report cannot accept. Every new lease must still pass live checks. A forecast can become stale and never reserves funds.

A rejected, cancelled, expired or superseded suggestion cannot restart itself. The sequence also ends on a pause, objective change, an approved separate increase, reaching the chosen ceiling or leaving the running state. An expired request can remain visible as an ended suggestion until dismissed. No path adds budget, raises provider limits, creates worker processes, changes publication rights, extends deadlines or changes a [measurement commitment](capacity.md).

## Sharing one person's limit across missions

A larger grant belongs to the reviewed mission. For each distinct ceiling, count the owner's live leases in all missions at or below that ceiling in this workspace. The total must fit under the ceiling. Each new job uses space at its own level and every higher level. This keeps the remaining work within its approvals even if any combination of other missions ends. Other people share the workspace and account limits and have their own reviews.

For example, one person runs the following three missions.

| Approved slots | Live leases | Leases at this limit or below | Space at this limit |
| ---: | ---: | ---: | ---: |
| 16 | 10 | 10 | 6 |
| 24 | 12 | 22 | 2 |
| 100 | 5 | 27 | 73 |

Only **two** more jobs can start across the 16- and 24-slot missions combined. Starting six in the first would leave 28 running under a maximum grant of 24 if the largest mission paused. A new default mission shares those two slots. The 100-slot mission can use its remaining allowance subject to the same live accounting.

The forecast uses the same calculation with the proposed ceiling. Admission repeats it under the workspace lock before assigning a batch. Upgrading a running installation leaves existing leases alone. Pause and review active missions first if they were launched together under an earlier version.

## Repeat the checks

* `make review-bands` exercises all six increases through 35,000 in a disposable database. It uses synthetic ready assignments, check-ins and owner responses. This counts admission decisions only.
* `make fleet` uses three real worker processes with eight slots each. At 16 leases, the service proposes 24. A separate test owner checks the digest and accepts. The [process-loss drill](processes.md) then kills one worker, checks tenant isolation and replays each grade.
* `make test` includes `TestOwnerRemainingSubsets`, which independently computes the limit after every possible combination of withdrawals in a mixed workload. It also covers competing workers, denied requests, stale decisions and matrix retries. `make e2e` covers explicit opt-in, changing the requested ceiling, cancelling and phone layout.

The [active-worker target](capacity.md) requires observed model or tool work. Neither a high limit nor a full set of leases proves it.
