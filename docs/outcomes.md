# Change outcomes

Open **Change outcomes** in the sidebar or run `isa outcomes`. The report answers two questions. How often did this team finish a requested change, and what did all the work in that group cost? Choose a route, select an outcome and open a mission to see the evidence or resume work. The [review queue](attention.md) is the place to find outstanding decisions across the full history.

## Who and what counts

`GET /v1/outcomes` takes no parameters. It uses the current person and workspace even for administrators and security reviewers. Both terminal access modes can read it. Service accounts and internal actors cannot. The browser uses its existing workspace binding and discards results on a change of identity.

The report reads the most recent **100 missions** you started, ordered by opening time with the mission ID as the tie breaker. It returns `scanned`, `excluded` and `more`. If `more` is true there are older starts outside the window. Reports, questions, focused repeats and evaluation workloads take space in the window but stay out of the change totals, including their costs. This is a recent sample. A large evaluation campaign can push every change out of view. Search [mission history](attention.md#find-an-older-mission) for earlier work.

The service reads the owner index first and projects a bounded set of current mission records. It verifies the owner on both sides. An [index of selected public events](../internal/core/migrations/057_change_outcomes.sql) supplies the delivery timestamp and a short action history. No scan of all workers, event records, forum posts or per-call charges is required. Each request counts once, including all its attempts and revisions. The forum flag records the setting on that request. It cannot establish whether the forum helped.

| Route | Included work | Delivery requires |
| --- | --- | --- |
| `practice` | Scripted local exercise | Accepted change and completed simulated publication |
| `device` | On-device model change | Accepted change and completion of any simulated publication |
| `connected` | Connected change kept in the workspace | Accepted change |
| `publish` | Connected GitHub handoff | Accepted change and matching branch, PR, check and issue receipts |

Acceptance requires an independent passing verdict on the selected candidate. The report checks for delivered state, a selected candidate and a delivery event at or after the start. It does not rerun checks, inspect a live PR or issue an export grant. A service pointed at test doubles still reports the route it was configured to use. Check the deployment before treating a receipt as external. [Private owner checks](owner-checks.md) occur locally after delivery and cannot be inferred here. Merges and product impact require separate evidence.

## Which changes needed no recorded follow-up?

Use **Show these deliveries** under **Change outcomes**. For each route, the view counts the qualifying deliveries against all of your change requests in that route and window. The filter narrows the list while keeping the denominator and costs fixed. A personal example would be two deliveries out of three requests, with one delivered without recorded follow-up.

For the narrower count, the change must be a qualifying `initial` delivery with no open reservation on that mission. A limit approval or rejection, goal edit, clarification, resume or block on that mission disqualifies it. A partial control history also disqualifies it. The API returns `withoutFollowUp` as a boolean per item and a count per route.

The count measures these recorded controls only. It can include multiple automatic repair attempts under one grant. Read-only questions, forum advice, private discussions, initial launch consent and outside assistance are outside this measure. Reentry can result from recovery. This report cannot prove a person never helped or that a user accepted the change.

`perDeliveryWithoutFollowUp` divides the **entire route's settled spend** by this narrower count. It is absent when there are no qualifying deliveries or any charge remains reserved on that route. For example, suppose an initial delivery costs $3, a delivery after a limit approval costs $1 and an unsuccessful request costs $2. The group spent $6, or $3 per delivery and $6 per delivery without recorded follow-up. Neither figure attributes all the spending to the individual successful mission.

## Reading the numbers

The delivery fraction uses **every change in the selected route** as the denominator, even when the work is still in progress. Picking a filter changes the list below the figures. It leaves the population, delivery fraction and cost totals fixed.

* `initial` means delivered on revision one and execution generation one. A team can try several edits, receive an approval or make many model calls in that generation.
* `reentered` means delivered after a generation or revision change. An operator pause and resume counts. It does not prove a model failed or a person rescued the team.
* `active` includes work in progress and publication waiting for receipts. `waiting` includes blocked, paused and partially published missions. Failed, cancelled and other closed requests lacking a selected delivery are `closed`.
* `withheld` supersedes the other statuses for a withdrawn revision. Its title is hidden. Delivery credit disappears. Spending remains. [Export](intake.md#review-a-delivered-git-commit) checks authority again at the time of use.

Each request and group includes `activity`. Only public service events for limit approvals and rejections, explicit objective changes, clarification answers, resumes, blocks and delivery are eligible. No private events or discussion text travel with them. A resume can follow any pause, including an administrative one. The service uses the newest 64 eligible events per mission. `limited` marks counts that reached the cap and may be lower bounds. Delivery time includes waits from the original mission start. These counts do not measure human minutes or prove unattended operation.

`spent`, `held` and `perDelivery` are integer millionths of a US dollar. The last is total settled spend, **including unsuccessful and unfinished work**, divided by the number of deliveries, rounded to the nearest millionth. It is omitted until there is at least one delivery and no outstanding reservation. The amount can change as new work settles. Zero local provider charges leave hardware and hosting unpriced. Practice charges are simulated. Connected charges follow configured workspace rates.

For example, four change requests cost $3, $1, $2 and $2. Two delivered, one stopped and one is blocked. With no outstanding holds, the group reports 2 of 4 and $4 per delivery. If one delivered source is later withdrawn, the same $8 becomes $8 per delivery.
