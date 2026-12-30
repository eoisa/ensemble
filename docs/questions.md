# Ask the lead about a run

In the mission conversation, use **Question for the lead**. Voice input follows the same path after you confirm the transcript and send the question. A linked control terminal can run `isa ask MISSION_ID "Did we meet the simultaneous worker target?"`.

The answer comes from authorized mission records. No model is called, no proposal is accepted and no current worker is interrupted. The question and answer are visible in the workspace conversation. They are excluded from subsequent agent prompts. Use **Change objective** for a revision and the dedicated controls for permissions, spending or cancellation.

## Useful questions

| Ask | Records the lead can inspect |
| --- | --- |
| What did you assume and why? | The most recent plan and progress notes, plus relevant measurements. Generated analysis can still be wrong. |
| What changed and which checks passed? | Candidate files, current verifier result and links to the underlying records. |
| Which CI checks failed? Has the issue been updated? | Local simulation or GitHub receipt states, required check names and run numbers, separate independent verdicts and any authorized correction rounds. |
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

A successful independent check and failed repository CI can coexist. Only the selected patch and its matching independent check can support a new submission. During an authorized [CI correction](ci-repair.md), the answer labels evidence from the failed submission as previous work. An unknown write receipt stays unconfirmed. The question path never initiates a remote read or retries a write.
