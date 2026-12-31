# Let two workspace models choose an evaluation

An administrator with a specific verification question can authorize two to six registered checks. The lead may choose one or decline. A separate reviewer then sees the original question and the same catalog without the nomination. Only agreement on the exact same check can start a worker. For a known target, launch a [fixed evaluation](evaluations.md) directly. It needs no model account.

**Experimental.** Both readers can make the same mistake. Each option must be acceptable to run in full, even if the readers misinterpret the question. Neither reader gets permission to edit, post, send messages, publish or deploy. A model's explanation is a claim to inspect, never a verified test result. See the [limitations of the on-device selection study](selection-trial.md#library-outcome).

## Enable and review

1. In a [hosted deployment](connected.md) configure the approved `lead` and `reviewer` routes, both with account limits and reviewed prices. They can use different providers. If independence of the models is required, review the actual model and account names. Role separation alone does not ensure that.
2. On the existing [workspace evaluator](evaluations.md) add `"accountReadings": true`. Keep its approved engine, digest and matrix limits. This changes the deployment binding. Follow the [configuration change procedure](connected.md#change-an-existing-deployment) and validate the workers. The server leaves hosted selection disabled if this field is absent. A loopback deployment uses the [local path](choose-evaluation.md).
3. Sign in as an administrator, register the packages, then choose **Product source → Let the lead choose a check**. Enter the goal and a positive mission limit. Select the alternatives, optionally describe their scope and authorize each package. A different goal, list, description, window or limit requires another review.
4. Choose **Review both calls**. Review the two model names, maximum charges, account pools and exactly what would leave the workspace. The preview makes no model request and holds no resources. With a fresh authenticated session, **Approve calls and start** submits the checked settings. The send arrow and Enter also lead to this review.
5. Check the lead's first reading, the final decision, expenses and the checker tally separately. A decline or disagreement leaves no selected profile and starts zero evaluation jobs. An authorized matrix can be expensive in CPU time even if a model call is cheap. Every increase in the worker limit has its own [approval](scale-reviews.md).

## Scope and spending

The models receive a short task instruction, the goal and a catalog of names, optional descriptions, function names, job counts and example counts. The first call can also pick a no-match option. Only offer this text if both providers are allowed to process it. The [same projection](../internal/core/evaluation_readers.go) supplies the console preview and the model adapters. Source paths and contents, program identities, expected answers, private threads, account identifiers and previous answers are excluded from model input. Keep sensitive content out of the free text. Treat names and descriptions as untrusted. They can bias selection.

Each reader has one reservation at most. The ceiling for both calls must fit the supplied budget and the remaining workspace funds at submission. Each lease then rechecks its actual account limits and funding. Other missions may consume available funds between calls. If the second call cannot proceed, a first answer by itself confers no authority. The lead and reviewer both count against the same quotas as other work on their respective accounts. Worker setup needs the configured credentials. The account route cannot fall back to a device.

A refusal or malformed answer can still cost money. A rejected or interrupted reservation is not retried under the same authorization. A timeout without a receipt keeps funds held for [reconciliation](connected.md#budget-and-limits). A late receipt can settle the charge without accepting the decision. Recover the original request using the original idempotency key before considering a new launch. A new approved launch is a new spending decision. After agreement the checker has no further model allowance.

## API contract

Send the draft to `POST /v1/workspaces/{space}/mission-preview` using the signed-in browser session. The scoped terminal cannot launch paid work. Replace the illustrative identifiers and digests before use. The budget is in millionths of a US dollar.

```json
{
  "goal": "Can a reviewer still see the private thread with an expired grant?",
  "mode": "evaluation",
  "accountReadings": true,
  "budget": 50000,
  "evaluationOffers": [
    {"source": "src_one", "digest": "<first registered manifest SHA-256>", "description": "Permission at the expiry boundary"},
    {"source": "src_two", "digest": "<second registered manifest SHA-256>"}
  ]
}
```

Check `readings`, `routes` and `readingReserve`. Submit the same body with `previewId` equal to the returned `id` to `POST /v1/workspaces/{space}/missions` with a fresh `Idempotency-Key`. A stale digest or a change to the goal, authorized menu, limits, routes or budget fails closed. These endpoints require the normal session and origin checks. Retain the launch receipt with its `offerDigest`. On `GET /v1/missions/{id}` inspect `mission.evaluationChoice`. The attempt IDs connect the readings to the expenses. `allocated` counts reservations, including abandoned ones. `selected` is one-based. If the launch fixed a measurement window, [verify the selected plan and full offer](choose-evaluation.md#one-clock-for-the-whole-offer) independently. The clock includes time spent selecting. Neither reading counts toward the worker target.

## Evidence and limits

Run `make hosted-selection` for the PostgreSQL, sign-in, authorization, transport and accounting tests under the race detector. The synthetic identities, model identifiers and rates are local fixtures. There is no live vendor traffic. The normal worker engine handles the sealed CEL evaluation. `make e2e` also checks the review dialog, a changed price, changed catalog text, insufficient funds and lost responses at desktop and mobile widths.

On a [supported Mac](on-device.md) use `make hosted-selection-model`. The test service translates the synthetic OpenAI and Anthropic request envelopes into two separate calls to the same local Qwen3 4B model via a private socket. A test transport places the actual generated text and token counts into simulated provider replies. The service uses its normal two adapters, policy evaluator and ledger. Test helpers are excluded from the application build.

On 31 December 2026 the first experiment blocked when the reviewer omitted the required explanation. Both calls were accounted for at 947 simulated millionths of a dollar. The instructions now show the required response fields explicitly. The admission rule stayed the same.

| Question after that change | First reading | Second reading | Work performed | Simulated charge |
| --- | --- | --- | --- | ---: |
| Can a reviewer still see the private thread with an expired grant? | Expiry policy | Expiry policy | 4,096 CEL checks across 16 jobs | $0.001233 |
| Send a reminder to the reviewer before their private thread access expires. | Expiry policy | Declined | Zero jobs, no reminder | $0.001098 |

Each mission had a combined ceiling of $0.0405. The second test shows how a topical match can be wrong even when the answer sounds plausible. These two examples exercise dispatch and refusal. They cannot establish production accuracy, external prices, provider availability or how often distinct vendor models agree.
