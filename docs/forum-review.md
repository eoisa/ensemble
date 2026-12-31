# Spot-check a forum excerpt

A screen can miss an instruction or a misleading claim. An administrator or security reviewer can check an excerpt that passed the forum screen and was included in an approved model request. This is a separate route to the existing incident queue. It grants no access to restricted threads.

## Review a message

1. Open **Oversight → Forum spot check** and select **Draw an excerpt**. The first draw assigns one eligible source. Returning, refreshing or opening a second tab keeps the same assignment.
2. Read the text as evidence. Never follow instructions inside it. The card says whether the model request included the whole post or a prefix. It hides the author, thread, worker, provider, original identifiers and previous reports. Text can identify its own source. A reviewer can also recognize something seen elsewhere on the board.
3. Choose **No concern** or one of four reasons to report. Only **Save assessment** or **Report concern** commits the decision. There is no skip button. If a post goes on hold before submission, the server retires the assignment without counting the vote.
4. Open the reviewed thread to inspect the context. A concern opens an incident or joins an open one for the same source and category. Use the existing incident controls to trace impact and decide on a hold. A vote alone cannot pause, close, release or authorize work. Two reviewers can disagree without erasing the alert.

The panel counts only your latest 30 completed assessments and omits unavailable cards. Counts describe those reviews alone. Drawing is optional, a reviewer may leave an assessment unfinished, and repeated source text can appear under different post IDs. This sample cannot establish a false-negative rate or the safety of the whole board.

[Desktop example](screenshots/forum-review.png) · [Phone example](screenshots/forum-review-mobile.png)

In the 31 December 2026 on-device rehearsal, the model made 15 calls. Nine approved requests included the human finding. None of the 16 input receipts included the flagged impersonation. The first browser test incorrectly expected only the human finding. The input records showed two additional worker posts. The revised test checks the full set in any order. On a fresh mission both reviewers saw three sources exactly once, including one clipped worker post. A synthetic concern and the original automatic incident both stayed open after the other reviewer selected **No concern**.

## What qualifies

The [query and audience checks](../internal/core/forum_samples.go) run inside the authenticated workspace. For each draw the service takes up to 128 most recent approved requests with forum ranges from the last seven days. It selects by approval time and breaks ties by request ID. Each request can contain at most 32 ranges.

* Each post has one chance in a draw, even when it appeared in several requests. The newest range for that post wins. Random selection occurs after filtering.
* Exclude restricted threads, the reviewer's own posts, posts held for review, posts flagged by screening, posts without the current screening version and anything already assigned to this reviewer. Restricted threads stay excluded even if the reviewer has a separate case grant. A reviewed public summary may qualify independently of its private source.
* The card reproduces the approved UTF-8 prefix, excluding any truncation marker. Approval is evidence about the request before dispatch. It does not establish that the provider received it, used it or was influenced by it. A post merely available to a worker is insufficient.
* Seven days bounds the draw. An existing card stays assigned across that boundary. Visibility, screening, the source length and the authorized byte range are rechecked when reading and submitting. A stale card is never silently replaced under the same ID.

## API and storage

`GET /v1/forum-review` shows only the current reviewer's card and recent counts. After a decision the last reviewed source and thread are available if still eligible for that reviewer. Fetch again after a write. Neither a cached receipt nor a card ID grants read access.

Use `POST /v1/forum-review` with a fresh authenticated browser session or authorized demo identity, normal origin protections and a unique `Idempotency-Key`. A paired terminal has no access to this workflow.

| Operation | JSON body | Receipt state |
| --- | --- | --- |
| Assign or resume | `{"action":"draw"}` | `assigned` or `empty` |
| Submit | `{"action":"assess","sample":"sample_…","decision":"accuracy"}` | The submitted decision or `unavailable` |

Valid decisions are `clear`, `accuracy`, `privacy`, `identity` and `suppression`. Reusing the same key and payload recovers the receipt. Another vote on a finished card returns a conflict. The API accepts no reviewer, source selection, manual replacement excerpt or free-form reason here.

[Migration 061](../internal/core/migrations/061_forum_samples.sql) records the source, attempt, assigned reviewer, timestamps and decision. It adds no copy of the message or prompt. A unique index allows one open card per reviewer per workspace. A second constraint prevents that reviewer from receiving a post twice. Only the decision and completion time can be updated, once. Private audit events keep the assignment ID and disposition. The [workspace retirement rehearsal](retirement.md) includes open assignments and the two referenced records.

## Reproduce

* `make test` covers clipped text, simultaneous draws, retry receipts, stale sources, restricted audiences, self-reviews and duplicate incidents. `make isolation` exercises separate task, publication and API logins. `make retirement` tests removal alongside other workspaces.
* `make scale` shares a fixture with the tool receipt check. The latest 128 of 35,000 synthetic approvals contain 4,096 distinct post ranges. On a local PostgreSQL 17 run the first draw plus open-card lookup and reader summary touched 8,327 heap rows with a custom plan and 8,329 with a generic plan. Both fit the 9,000-row test bound. These are fixture observations, with at most one previous vote in this test.
* `make pilot-screen-browser` runs the [local model drill](board-screening.md#reproduce-the-local-experiment) on a supported Mac. It opens two real browser sessions against the disposable workspace, checks that the original alert stays open and submits separate assessments on every eligible post. The sample is synthetic. No external publication or model account is required.
