# Ask the lead about a run

In the mission conversation, use **Question for the lead**. Voice input follows the same path after you confirm the transcript and send the question. A linked control terminal can run `ensemble ask MISSION_ID "Did we meet the simultaneous worker target?"`.

The answer comes from authorized mission records. No model is called, no proposal is accepted and no current worker is interrupted. The question and answer are visible in the workspace conversation. They are excluded from subsequent agent prompts. Use **Change objective** for a revision and the dedicated controls for permissions, spending or cancellation.

Ask **What assumption and alternative guided the plan?** to see a [working assumption](assumptions.md), any [verified outcome](assumptions.md#compare-the-plan-with-the-result) and recent plans from the same revision. The answer links complete observations from the current planning request when available. It also explains limits on the conclusions they support. For example, a test of the sign-in destination cannot establish an increase in first projects opened. The check proposed by the lead may still need verification.

### Find questions that apply to your mission

In an empty question field, choose **Suggested questions** beside the microphone or send button. You can edit the wording before sending. Escape closes the list. The button stays hidden while you're writing, changing an objective or comparing an earlier answer.

A blocked mission offers **What do you need from me?** A change with supporting files offers **Are builders repeating themselves?** A timed evaluation offers **Did we meet the target in the planned window?** Availability follows the current mission and your existing permission to ask.

## Are builders repeating themselves?

Ask **Are builders repeating themselves?** in a change mission or run `ensemble ask MISSION_ID "Did builders get stuck?"`. The lead counts individual file assignments, reports after two or more failures, and later assignments for that same file by the same parent. The answer includes the recorded builder turns on those later assignments and how often the builder reported another finding after repeated failures. An additional attempt can be useful when the team has new evidence. If it keeps reaching the same outcome, pause and change the scope or evidence before spending more.

The lead separately checks findings from builders with **zero recorded failures**. A finding can be a useful confirmation that a file needs no change. Watch for the same lead repeatedly asking about it without fresh evidence. Each group counts a later assignment once, even after several matching findings. The answer identifies any assignments counted in both groups. A finding after exactly one failure belongs to neither group.

The count uses only the current revision. A report must come from the accepted attempt and predate the next assignment. Work on a different file or for a different parent does not count as a repeat. A later assignment counts once even if several earlier reports qualify. Work without an individual file and parent is excluded. The query reads assignment and evidence metadata without retrieving message bodies, findings or source text. Its answer omits filenames and worker identities. It declines to give an incomplete count on a hidden revision, a stale snapshot or a revision with over 256 tasks or 256 evidence records.

### When a builder keeps confirming a file

[Recount the trials](../scripts/ordinary_reports.py) with `python3 -B scripts/ordinary_reports.py`. These are three synthetic products with the same local repair strategy. Each run attempted 18 repairs and checked two healthy controls. The new projection uses the same assignment starts, parent and file groupings, turn counts and failure counts as the earlier evidence. It includes the order of findings with zero recorded failures without their text.

| Trial | Builder assignments | Findings without failures | Later assignments | Later turns | Missions with repeats |
| --- | ---: | ---: | ---: | ---: | ---: |
| [Community](results/community-once-no-failures.json) | 97 | 0 | 0 | 0 | 0 |
| [Media](results/community-media-once-no-failures.json) | 132 | 18 | 15 | 30 | 3 |
| [Calendar](results/community-calendar-once-no-failures.json) | 118 | 14 | 12 | 24 | 2 |

All 27 later assignments returned another finding with no recorded failures. Their five missions stopped. The 54 turns measure repeated work. We cannot infer the savings from skipping it because the lead might have used those turns on a different file.

### Would stopping after two findings help?

**Keep the current team.** On 1 January 2027 the [candidate](results/two-findings.patch) cut repeated assignments from 27 to 5 but lost one request that the current team completed. Both teams delivered 29 of 54 repairs across three sample products. The reliability rule required retaining every earlier success.

We tested one change against [1c7c459](https://github.com/eoisa/ensemble/tree/1c7c459), with the same local 4B model and checker. The lead stopped suggesting a third review of a file after two builders on the same revision and under the same lead returned findings without failures. The second review had to start after the first finding. The rule used the recorded assignments and authors, ignored the contents of the messages and left existing edits available.

| Sample product | Delivered before and after | Prior successes retained | Calls before → after | Later assignments before → after |
| --- | ---: | ---: | ---: | ---: |
| [Community](results/community/community-twice/report.json) | 12 of 18 | 11 of 12 | 494 → 483 | 0 → 0 |
| [Media](results/community/media-twice/report.json) | 7 of 18 | 7 of 7 | 629 → 602 | 15 → 3 |
| [Calendar](results/community/calendar-twice/report.json) | 10 of 18 | 10 of 10 | 613 → 572 | 12 → 2 |

The candidate fixed [four enrollment files](results/community/community-twice/case-05.patch) but stopped for missing input on `showcase_2_team` after 12 calls. It had [assigned no builder](results/community-community-twice-no-failures.json) on that request. The new limit could not have intervened there. One run per product cannot distinguish effects of the change from ordinary variation. We kept the first results.

[Recount the decision](../scripts/review_limit.py) with `python3 -B scripts/review_limit.py`. Including stops, total calls fell from 1,736 to 1,657 and input plus output tokens from 2,188,602 to 2,071,327. Neither measure per delivery could rise by more than 5% on any product or rise at all overall. The limit was ten later assignments, none after a second finding and none after the existing two-failure cutoff. All those limits held. Each of the six healthy controls avoided a launch.

`make community-audit` also checks the scope of every delivery, replays the protected and private examples, removes each edited file in turn and reviews deleted direct calls. The candidate passed both suites on all 29 deliveries. Of the 28 requests delivered by both teams, 26 had identical patches. Two calendar changes used a zero default for a missing break. The scored inputs supply break durations, so those checks do not establish how missing data should behave.

## Ask for a new investigation

**Ask lead** answers from the mission record without model work. Use **New investigation** on a delivered model mission when you want a team to examine the original source again. For example, after a team diagnoses a broken invitation redirect, ask “How many invited and direct signups opened a first project within 24 hours?” The dialog starts with your unsent question. Check the source, execution mode and recipients. You can edit or dictate the question, or cancel without starting work.

* The same human owner with administrator access can launch a separate read-only report. The original delivery keeps its completion time, outcome, spending and receipts. **Open investigation** and **Original mission** link the conversations.
* Only the new question and access to the same approved snapshot carry into the new investigation. This is the original code and data, before any patch. The previous answer, candidate, forum context, agent notes, analysis tools and permission to publish stay with the earlier mission. State the question in full. An investigation can independently rediscover information present in the source.
* A local report uses the same on-device profile with its own limit of 96 model calls. A connected report requires a fresh authenticated action and a new spending limit at most the original starting budget. Approval for a later increase never transfers. Workspace budgets and model account limits are shared. Review recipients and costs before choosing **Start paid report**.
* The server rechecks the owner, source, execution profile, previous authorization, active incidents affecting work and unresolved charges in the creation transaction. A stale revision or generation fails. Withheld work, fixed repeat checks and evaluations are ineligible. A subsequent change in the first team's forum cannot add content to a separate investigation.

For an authorized local CLI, use a unique request ID. Keep the same ID when retrying the same submission after a lost response. Use a fresh one for a different investigation.

```sh
request_id="investigate_$(uuidgen)"
ENSEMBLE_REQUEST_ID="$request_id" ensemble investigate "$MISSION" --device \
  "How many invited and direct signups opened a first project within 24 hours?"
```

Use `-` for a question on standard input. A browser-linked terminal cannot start model work. For a connected investigation use the browser or a fresh authorized API session. Send `POST /v1/workspaces/{space}/missions` with an `Idempotency-Key` and a body like this. Read the source, mode and delivery reference from the original mission. The connected example limits new spending to 250,000 millionths of a dollar ($0.25).

```json
{
  "goal": "Check the original destination setting.",
  "mode": "connected",
  "deliverable": "report",
  "snapshot": "src_example",
  "budget": 250000,
  "investigationOf": {"id": "mission_example", "revision": 2, "generation": 2}
}
```

### What the tests established

In `make pilot-investigate`, the first Qwen3 4B team waited for the owner and identified the failed sign-in return in 12 model calls. Two identical submissions on the same key created one linked investigation. Nine fresh model calls produced an independent citation to `events.csv` with 140 of 400 invited signups and 390 of 600 direct signups. Both groups are synthetic. The difference alone does not establish a cause. The trial compares both expense ledgers with their recorded model inputs and checks that no earlier artifacts or forum posts entered the second team's receipts.

In `make hosted`, a separate connected report follows a simulated pull request and issue update. A first version of the script tried to rely on a reviewer's conclusion alone. It exhausted its retries and blocked. In the passing run, the lead read the same approved file before delivery. The report cited the exact byte range. Two authenticated API replicas returned one investigation for a repeated submission. Three simulated Responses requests and two simulated Messages requests settled at $0.015 in total. The report made no new repository calls. The trial checks the request bodies for earlier identifiers, forum content and the earlier conclusion.

## When the lead stops

Ask **What do you need from me?** or run `ensemble ask "$MISSION" "Why are we blocked?"`. The answer separates the reported problem from recorded restrictions and pending increases. A workspace freeze, expired mission, open case affecting this work, unsettled external calls or an exhausted budget can still prevent a restart. The reader reports the first applicable restriction it finds. The control endpoint checks live authority again before it changes anything.

A lead or verifier can report missing input, a safety concern, work outside the assigned scope or an irreversible decision. A report that omits the category or supplies an unknown one appears as **Decision requested**. The report may be mistaken. In the console, **Review evidence** opens the current record without authorizing another attempt. Revising the objective starts a new revision with its original limits. Do not put credentials in the objective or in a reply.

The API exposes the current report as `mission.blocker` with `role`, `category`, `label` and `guidance`. Ensemble supplies the label and guidance. The worker's text stays in `result`. Resuming clears the current field. The original conversation entry keeps the report, subject to normal access checks and source holds. A subtask's own obstacle goes back to its parent as evidence. Only a stop from the lead or verifier becomes a mission-level worker report. System stops and operator pauses can have no report at all.

### When Ensemble stops an attempt

**Stopped by Ensemble** in the conversation identifies the scheduler as the source. Select **Review activity** to inspect attempts. You can also ask why work stopped. The current `mission.blocker.role` is `runtime` and the reason comes from the scheduler. No message is attributed to the lead and the system cannot use this stop to ask for a missing detail.

| Category | What happened | What to check |
| --- | --- | --- |
| `denied` | Ensemble refused the action immediately. | Compare the attempted action with the approved scope. A resume grants no new permission. |
| `duplicate_patch` | At the retry limit the latest candidate duplicated one in the same revision. | Inspect the prior change and any verifier result. |
| `edit_format` | The last edit failed a statement, whitespace or adjacent-duplicate check. | Review the allowed statements in the selected file. |
| `repeated_update` | The final progress message repeated an earlier update. | Review the existing evidence and decide whether the objective needs to change. |
| `rejected_action` | Another scheduler rejection used the remaining retry allowance. | Check activity and current limits. |
| `retry_limit` | A retryable execution failure used the remaining allowance. | Inspect the last failure and any unsettled costs. |

An assignment can encounter more than one problem. The label describes its last failure. Existing limits, accounting and stop behavior still apply. The label clears on resume or a new direction. Earlier denials remain in activity subject to workspace and evidence controls. A different kind of stop or one recorded before this change may have no runtime label.

### Wait before assigning a lead

When you know you need to supply a choice, open the settings under the message and select **Wait for my answer**. Send with **Save and wait for input**. The API accepts `"waitForOwner": true` in the mission request. The terminal equivalent for a local model is

```sh
ensemble run --device --report --wait-for-input "Review one invitation path. Ask me which one."
```

The controller records the goal and a request for the owner. It creates no team discussion, fetches no forum context for the team, assigns no worker and reserves no model spend for this revision. The mission still has its original deadline. Creating a mission can still validate a source or destination. This control does not restrict other authorized readers or cancel bills from earlier revisions.

Only the current human owner can choose **Add missing detail**. Giving an answer is an instruction to start a new revision. The control checks the exact revision and generation. A different administrator, a board post, a generic resume command and a reply drafted before a workspace freeze cannot supply that instruction. After an administrative pause, reopen the workspace, review any outstanding bill and answer the current prompt. **Stop** cancels the mission without an answer. Evaluation, measurement, scale proposals and fixed comparisons require a settled objective up front.

For ordinary chat the controller also recognizes a small set of explicit English instructions, including “Until I give that selection, do not inspect files” and “Wait for my answer before starting.” This check only withholds work. It can miss paraphrases or match quoted text. Use the switch for a guaranteed hold. A request to review a future publication has different semantics. Keep publication disabled until you intend to authorize it.

See the [on-device test](on-device.md#an-owner-choice-before-dispatch) for the recorded failure, correction and test command.

### Supply a missing detail

When the current lead or verifier reports **Missing input**, the owner can choose **Add missing detail** beneath that message. Supply only context the team is allowed to see. Review the current objective, remaining starting budget or device calls, and expiry. **Start revision** sends the answer. Closing the dialog discards the draft. A question in the ordinary chat box still reads records without starting work.

For example, the owner says “Compare onboarding over a month.” The lead asks which month. Answer “Use the June cohort.” The new lead gets the original objective plus that answer. Its instructions exclude the worker's question. A worker cannot grant itself access by writing an instruction in a request for information.

* The same mission retains its source, allowed destinations, deadline, actual charges, reservations and model usage. A new revision resets worker and budget increases. A forum-enabled mission gets a fresh discussion. Earlier work stays in history. The new revision requires fresh checks.
* This action is reserved for the human owner at this exact stop. A new report changes the generation even if the wording is identical. A withdrawn source, unresolved external call, open incident, a pending repeat check, existing publication or exhausted starting allowance can prevent the reply.
* A safety report, a scope change or an irreversible decision calls for separate review. None offers this button. **Resume** uses the existing instructions. **Change objective** replaces them.

A locally authorized CLI can send a clarification with the revision and generation copied from `ensemble status "$MISSION"`. A linked control terminal has this authority only for deterministic local work. For a connected or on-device model use the browser. The numbers below are an example.

```sh
ensemble clarify "$MISSION" --revision 1 --generation 2 "Use the June cohort."
```

Pass `-` in place of the text to read from standard input. The limit is 2,000 UTF-8 bytes for the reply and 4,000 including the objective and separator. On the API send a command to `POST /v1/missions/{id}/commands` with a fresh `Idempotency-Key` and a body such as

```json
{"action":"clarify","revision":1,"generation":2,"text":"Use the June cohort."}
```

On a lost acknowledgment retry with the **same key and body**. If the stop changed, read the new request before answering again. Credentials never belong in the objective.

## How much work is left?

Ask **What remains to be done?** in the mission conversation or run `ensemble ask MISSION_ID "How much longer?"`. A coding team can add assignments as it learns about a product. The answer gives the number currently open, highlights owner input, blocked work or publication steps where applicable and shows the mission time limit. A lease does not establish that work is happening. The expiry time limits further work and makes no prediction about delivery.

For a fixed matrix, the lead separates finished grades from provisional reports. An unfinished job can report many cases. All its cases still need a grade. A pause, expiry or retry can invalidate a report. A delivered evaluation can contain failing examples.

### Estimate the time for checks

Ask once to save a reading, then again at least two minutes later. By default the estimate starts with your first consecutive comparable answer for this revision within the last hour. It resets after a drop or a stalled interval of two minutes or longer. Asking more often can keep the earlier point available. To choose a specific interval, use **Update since here** on an earlier answer. The two samples must be at most one hour apart, during the same running generation, with the same worker limit, no matrix retries and provisional reports at most 30 seconds old. An older installation may have saved the count without the report time. Ask twice on the updated version.

The lead adds provisional reports to graded cases and measures the net increase between the two readings. It divides the cases still unreported by that rate and rounds up to whole minutes. For example, on a 1,536-case matrix, moving from 96 to 192 in two minutes leaves 1,344 unreported. The estimate is 28 minutes at the same rate. It does not predict the last worker, final review, publication or independent replay. The lead withholds an estimate if the count stalls, falls or lacks a comparable reading. If this pace would reach expiry it warns about the limit.

The lead also checks the latest interval when that covers at least two minutes. If one projection exceeds the other by at least 20% and a minute, the answer shows both. The latest interval can also warn of expiry.

When more jobs have finished and the remaining number falls below the worker limit, the last jobs can run much more slowly than a full team. If the projection is now shorter than the two-minute minimum observation period, the lead reports the falling job count and progress instead of giving a countdown. A warning about the mission limit still takes priority.

These are conditional calculations, with no measured probability of finishing by either time. The saved starting point contains just a timestamp and total count. It follows your own answers, including questions about other topics.

The calculation uses the saved counters. It grants no activity credit and never alters scheduling. A fresh aggregate can still include stale individual workers. Use [Check job pace](matrices.md#follow-unfinished-jobs) for per-job time pressure. To measure concurrent work use the activity report.

## Checking time estimates

During the [33,600-job trial](two-hosts.md#letting-the-model-choose-shorter-assignments) we recorded progress counters as the workers ran. We replayed those readings with the estimator and compared its predictions with the last tool completion, 3,172.540 seconds after launch. This endpoint excludes the later offline replay.

Across 22 comparable readings the mean absolute error was **3 min 42 s** using the longer history and **4 min 43 s** using the latest interval. Six readings flagged different rates. The rule suppressed two final countdowns as the team shrank. The counters were provisional when sampled. These observations all belong to one run and cannot establish the expected error on other projects. To reproduce the comparison run `go test -count=1 -v -run '^TestRemainingArchivedReadings$' ./internal/core`.

## Compare with an earlier answer

Ask **What changed since we last spoke?** or **Catch me up**. The first question after this feature is installed establishes a checkpoint. Every later answer stores another. Choose **Update since here** beneath one of your earlier answers to compare from there. You can add a specific question before sending. **Clear** removes the selection and keeps any text you typed.

```sh
ensemble ask "$MISSION" "What is the plan?"
ensemble ask "$MISSION" --since last
ensemble ask "$MISSION" --since "$ANSWER_ID" "How much is reserved? Which checks passed?"
```

The CLI prints the answer ID with its text. On the [HTTP endpoint](#api-behavior), add `"since":"last"` or `"since":"msg_…"` to the question body. The answer's `since` field identifies the checkpoint actually used. This is a read of two saved states, so a change and reversal between questions may be absent. Ask about decisions or open the event history to investigate intervening actions.

* **Whose history** follows the exact customer, workspace, person, mission and revision. An owner and an administrator share the visible conversation and have independent checkpoints. A new revision starts fresh. A specific missing or ineligible answer ID returns the same error. A source hold removes affected answers and prevents further comparisons until a clean revision is available.
* **What changed** includes mission state, accepted and scheduled assignments, limits, charges, reservations, local model turns, graded cases, provisional work, shared retries and delivery receipts when applicable. A new latest evidence record carries a link. A leased worker can still be idle. An unfinished test can lose its provisional count.
* **Which changes failed** shows recent independent verdicts when evidence changes. Ask “Which attempts failed?” to see the sequence again. The reader selects up to four verdicts from the latest sixteen patch or verdict records on this revision and links them in chronological order. Each verdict concerns the candidate that was tested. A component can fail alone and pass in an integrated change. Repository CI remains separate.
* **What stays internal** is a compact copy of the counters, a delivery fingerprint, the latest evidence ID and an operator-specific sequence. The API returns the answer and its citations. The sequence orders concurrent questions even with matching wall times. Identical retries using the original idempotency key return the same answer without moving the checkpoint again.

### Compare the patches

Choose **Selected patch** on a delivered change or **Compare patches** under **Evidence**. The first number shows how many examples passed on the unchanged source. Each patch was measured separately on the same base. The display lists up to four recent checks, oldest first. Letters identify the displayed rows. Use the patch and verdict IDs below when referring to a specific result across updates.

The count under **Tasks completed** includes a verifier that rejected a change. A successful protected check can still be followed by failed repository CI. Inspect the corresponding delivery record before relying on a check outside this suite. For any row, **Inspect patch** opens the exact assessment and diff. The view fails closed if either record is unavailable or they no longer match.

```sh
ensemble ask "$MISSION" "Compare the patches."
ensemble status "$MISSION" | jq '.checkComparison'
```

The read-only answer can include the sequence when the team has tried multiple patches. The mission detail includes `checkComparison` when recent checks have compatible numerical scores. This uses the latest sixteen patch or verdict records in the current revision, independent of how many unrelated reports arrived later. Missing scores, conflicting baselines, changed sources and mismatched totals suppress the numerical comparison. A withheld revision no longer supplies this comparison.

In a local Qwen3 4B trial the unchanged code passed 78/84. One patch reduced this to 72/84 and was rejected. Its replacement passed 84/84, including all 60 denials. The team used 16 calls and completed eight assignments. Its GitHub actions were simulated. The built-in scripted example uses a smaller, distinct set of 28 checks.

### A failed fix and its replacement

In one on-device Qwen3 trial, the owner asked “Make onboarding better.” The first change still sent returning invitees to their default workspace. An independent checker caught all six failures. The team removed that branch and submitted another change. The replacement passed all 84 checks. The mission used 16 local model turns and eight accepted assignments. No one had to redirect the team.

The owner asked for a plan just after launch, then [compared the two verdicts](screenshots/checks.png) by asking which attempts failed and whether the team opened a real PR. The answer distinguished the local GitHub simulation from publication. It linked the failed and successful verdicts in order. The question path spent no model turns. This is one run against the synthetic invitation exercise. It demonstrates recovery on that input and says nothing about a live activation rate.

### Storage and upgrade

Migration 049 creates search columns from the original message records, replaces the conversation index and removes an unused state index. It rewrites the message table. Allow maintenance time and disk space and test a restored backup before applying it to a populated service. Earlier replies remain readable. They have no checkpoint because the service cannot reconstruct all the counters they originally saw.

`make scale` creates 35,000 synthetic answers from another speaker in the same mission. On PostgreSQL 16 and 17 the prior-answer lookup read one heap row. Checking the rate limit, reading worker input, opening a selected checkpoint and reading two more pages of 64 messages brought the total to 135. The test exercises custom and generic query plans. The comparison and pagination tests also check that the worker receives no question or answer text.

## Useful questions

| Ask | Records the lead can inspect |
| --- | --- |
| How much work is left? | [Current assignments or fixed checks](#how-much-work-is-left), remaining delivery and a conditional pace estimate when available. |
| What did you assume and why? | The most recent plan and progress notes, plus relevant measurements. Generated analysis can still be wrong. |
| What changed and which checks passed? | Candidate files, current verifier result and links to the underlying records. |
| Which CI checks failed? Has the issue been updated? | Local simulation or GitHub receipt states, required check names and run numbers, separate independent verdicts and any authorized correction rounds. |
| What do you need from me? | [Reported blocker and live constraints](#when-the-lead-stops), then outstanding approvals, current limits and recent decisions. |
| What decisions need my approval? | Current spending and slot ceilings, matching pending increases, expiration and recent approved or rejected decisions. Only the owner can approve. |
| Can we afford more workers? What limits capacity? | Current free slots, the next group of ready work, the number fitting current constraints and applicable reservations. The forecast grants no authority. |
| How many workers were active at once? | Peak, minimum and mean estimated from [recorded intervals](capacity.md). Queued or merely leased workers earn no credit. |
| Did we meet the target in the planned window? | The original time bounds, target, phase and time below target when the result is available. The full window is included even if a mission ended early. |
| What was peak concurrency over the entire run? | Elapsed-run measurements even if a window was declared. An invalidated plan stays invalid. |
| How many cases are in progress? | Graded and [provisional](matrices.md#follow-unfinished-jobs) counts shown separately. |
| Which jobs failed? | The first affected group and a pointer to the full paginated list. |
| Which group had the lowest rate? | A ranked workspace measurement when available, including counts and ties. |

This is a fixed English vocabulary and record lookup. A compound question can return multiple sections. The reader cannot inspect arbitrary application behavior, explain private discussions, predict rollout lift or interpret a request as approval. A question outside the supported topics may produce just a status summary. Evidence links point to the actual records, which may contain model-generated text.

## API behavior

Send `POST /v1/missions/{id}/questions` with a fresh `Idempotency-Key` and a body such as `{"revision":1,"text":"Which CI checks failed?"}`. The receipt contains the answer message ID. The owner or a workspace administrator may ask up to 20 questions per mission per minute. Standard session, customer, membership, revision, visibility and input restrictions apply. Reuse the key only to retry the same question.

Interval sweeps and capacity forecasts can read thousands of assignments. They run in a separate read snapshot before the writer starts. The writer rechecks the session, actor, limits and authorization. Measurements from another customer, workspace, user, mission, question, revision, generation or state cannot be attached. A sample older than 30 seconds or taken before a state transition is replaced with an availability message. Recorded figures include their observation time. Read **Activity** or refresh the capacity forecast for the latest evidence.

A successful independent check and failed repository CI can coexist. Ask **Which CI checks failed?** for the repository result, or **What were the independent verdicts and which CI checks failed?** to see how the two histories differ. Only the selected patch and its matching independent check can support a new submission. During an authorized [CI correction](ci-repair.md), the answer labels evidence from the failed submission as previous work. An unknown write receipt stays unconfirmed. The question path never initiates a remote read or retries a write.
