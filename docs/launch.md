# Check a mission before starting

Choose a product source and enter the goal. An administrator using **On-device model** or **Connected** can select **Check limits** in the composer. Close the check to keep editing. **Start checked mission** submits the reviewed draft. **Start mission** still works directly. If the owner asked to wait, the button saves the question and leaves the first assignment unissued.

A check is a read. It validates the draft against the current deployment and source inside a read-only database transaction. The service receives the goal but creates no mission, forum thread, approval, model request, expense or publication. It makes no provider or GitHub request. The check cannot establish that an external account has credit, that a worker is free, that a repository is reachable or that work will finish within the limit.

## Read the result

- **First call** is the most the lead can hold for one model turn under the approved route. Total expense depends on all agents, retries and later calls. The workspace figure deducts existing charges and holds. Local inference uses a call allowance and zero model dollars.
- **Free slots** uses the scheduler's workspace and per-owner limits, including work in other missions. Recent check-ins count processes visible to this workspace. A process can be busy, can stop after its last check-in and can run many assignments. Only [activity records](capacity.md) measure concurrent work.
- **Models and account limits** lists eligible roles, their maximum per-call charges and tokens, remaining rolling-minute requests and tokens, and remaining concurrent calls. Roles in one pool compete for that same allowance. Numbers identify pools within this response only. Account credentials and billing identifiers stay on the server. A report excludes the builder.
- **Source and permission** shows the snapshot base, deliverable and forum audience. If publication is on, check the selected repository, branch, issue, exact file allowlist and CI correction count. No merge or deployment is included.

The check shows the first applicable constraint on starting the lead. It distinguishes missing prices, mission and workspace budgets, account review, provider waits, account quotas, occupied slots, missing check-ins and an explicit owner decision. A positive result is a snapshot. The scheduler evaluates the actual call again under lock at dispatch. A negative result leaves the draft editable and does not change ordinary admission policy.

For a connected GitHub request with multiple editable paths and detached function checks, `assignFiles: true` means each builder must receive one approved source file. Review [the file assignments and shared context](connected-portfolio.md#what-the-lead-can-authorize) before proceeding. The check ID changes when this policy changes.

For a connected GitHub publication with detached checks, choose **Save launch receipt** before submitting. Use this file in [the pilot review](pilot-review.md#before-launch). Saving the file leaves the draft unchanged and makes no external call. The API includes the same document under `pilot` when eligible.

## Local terminal

Use a demo administrator with [the device service](on-device.md) running. This example checks the built-in project without creating anything.

```sh
export PATH="$PWD/.local/bin:$PATH"
ensemble preview --device --change --team-only "Make onboarding better."
```

To start, copy the returned `id` and keep all options, source, identity and goal the same. Choose a unique `ENSEMBLE_REQUEST_ID` for this submission. Reuse that key and identical body on a lost response.

```sh
ENSEMBLE_REQUEST_ID=onboarding_trial_01 ensemble run --device --preview-id "$DIGEST" \
  --change --team-only "Make onboarding better."
```

A paired hosted terminal cannot create a model-backed mission or preview one. Use the connected browser as described in [terminal authority](terminal.md#authority).

## API and replay

1. An authenticated human administrator posts the ordinary model-backed mission body, without `previewId`, to `POST /v1/workspaces/{space}/mission-preview`. The browser sends the current view header. Normal origin, session and workspace checks apply. The response is private and uncached. Monetary fields use millionths of a US dollar.
2. Submit the same body with `previewId` set to the returned `id` using `POST /v1/workspaces/{space}/missions`. Use a fresh idempotency key and keep it for retries. The normal start authorization still applies, including fresh sign-in where required.
3. On a changed request or deployment, discard the preview and review current terms. A lost response is different. Retry the original submission before creating another one. The browser retains that submission in the current draft. After navigating away, inspect recent missions first.

The server recomputes a digest from normalized input, workspace and owner, safety revision, configuration version and incarnation, source content, model and checker bindings, role choices, tool permissions and publication terms. Worker counts, reservations and current rate limits can change without altering this digest. A successful checked start records `mission.preview_matched`. The ID is a consistency check. It conveys no permission, does not reserve funds, does not deduplicate separate intentional starts and cannot replace the idempotency key.

For one controlled customer trial, the operator can [limit the workspace to one checked start](pilot-review.md#limit-a-workspace-to-one-pilot). In this mode a second independent request cannot use the same launch, even on a different API replica. Repeating the original submission still uses its idempotency key.

## Verification

The [core tests](../internal/core/launch_test.go) compare changing account use and check-ins, test a freeze and reopen, reject edited terms, and verify that a read leaves the event head unchanged. [Two API handlers](../internal/httpapi/launch_test.go) check session, view, binding, replay and private response handling. [Browser tests](../web/tests/launch.spec.ts) change the destination, drop responses and retry both submission paths. `make hosted` exercises two authenticated API replicas, a separate worker, private publication settings and a later read-only investigation. Its provider and GitHub responses are simulated.
