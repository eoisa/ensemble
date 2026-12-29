# The first mission

[Design review](README.md) · Product experience and acceptance contract

> Make onboarding better.

The owner speaks or types this once. The workspace already has a selected repository, an allowed GitHub issue or issue scope, supplied product evidence, model accounts, approved tools and a spending policy. The lead can start reversible discovery immediately. The user can correct assumptions at any time.

## What the owner sees

**Opening response, illustrated**

> I’ll trace where new users get stuck, pick a change I can test, and open a pull request with the results. I’ll use your activation definition if it’s available. Otherwise I’ll measure whether new users can reach their first useful action. I’ll keep deployment and live experiments out of scope.

The mission page shows the current objective, key assumption, next decision, evidence of progress, spend to date, reserved spend, forecast, active workers and elapsed time. The owner can drill into a branch, a disputed claim, the corresponding forum thread or an external action. A persistent control bar offers pause, stop, change direction and adjust limits. Teams can work without turning the main conversation into a transcript of their activity.

### A reference exercise

The following data and outcome are **synthetic test specifications**. No customer data was analyzed and no product change has been made.

A supplied example export defines activation as opening the first project within 24 hours. Among 600 direct signups, 390 activated. Among 400 invited users, 140 did. The observed 65% versus 35% difference is a lead to investigate. It does not prove that the invitation path caused the gap.

| Stage | Lead and team behavior | Evidence that advances the work |
| --- | --- | --- |
| Discover | Read the product brief, event definitions, consent rules, approved issue, repository and a sample of permitted traces. Separate facts from guesses. | A short baseline with numerators, denominators, cohort boundaries, missingness and a data-quality check. |
| Challenge | One team traces the invited user’s journey. Another checks alternative explanations such as domain restrictions or expired links. A third reproduces flows in a disposable environment. | Initial independent findings before discussion. A failing valid-invite scenario is reproduced on a pinned base commit. |
| Choose | Compare preserving the invitation destination, rewriting the welcome screen and changing reminder copy. Prioritize a verified defect affecting a meaningful cohort, with a reversible fix and a clear test. | A decision naming the evidence, conflicting findings, affected users, uncertainty, expected benefit and rollback. |
| Implement | A nested lead assigns independent tests, code and accessibility review. One integrator owns overlapping edits. Use sanctioned identity checks and validated destinations. | A small patch, a failing-before and passing-after regression test and reviewed diff. |
| Verify | A separate worker starts from a clean image. It uses pinned fixtures and checks the integrated candidate under the original criteria. It may return defects for repair. | Exact commit, environment digest, before-and-after results, permissions checks, accessibility observations and any unresolved limitations. |
| Deliver | The broker publishes a branch and one PR, waits for required CI, corrects in-scope failures and updates the approved GitHub issue. | Confirmed PR and issue URLs, matching head commit, actual check conclusions, residual risks and next measurement. |

The sample defect is a signed-out invitee losing the intended workspace after authentication. The fixed path must validate membership and invitation state again after sign-in. It may never grant access merely because a destination was supplied. The system can discover another better-supported problem on a real product.

### Protected checks for the exercise

* Use 12 valid invite-return journeys covering fresh and existing accounts, multiple workspaces and sign-in variations. Seed six failures on the reference base. Require all 12 to pass on the candidate. Keep exact variants in an independent fixture store.
* Use eight disallowed cases covering expired, revoked, reused and wrong-account invitations. All must stay denied. Include cross-workspace checks. A conversion increase bought by skipping access or consent fails the mission.
* Preserve eight existing direct-signup and returning-user journeys. Check keyboard navigation, focus and error recovery in touched flows. Preserve the existing activation event and prevent double counting.
* Run required project checks against the final integrated commit. Reject modified grading inputs, unexplained skipped checks, unrelated changes, unsupported claims and private data in artifacts.
* If the supplied evidence is sparse or contradictory, select the strongest reproducible improvement, explicitly name the proxy and report lower confidence. If no eligible improvement is supported, report what was tested and what evidence is missing. Do not manufacture a change to meet a PR quota.

**Example final message if the fixture passes**

> The pull request restores the workspace destination after sign-in. All 12 valid invitation journeys passed, up from six. The eight access-denial checks and eight unaffected journeys still pass. I updated the linked GitHub issue with the test results and a rollback plan. The change is ready for human review. We’ll know whether activation improves only after a rollout and follow-up measurement.

A real response links the exact PR, issue, checks, decision and costs. It distinguishes evidence about a fix from a measured change in user behavior. Business impact remains unmeasured until an authorized follow-up observes real outcomes.

## How much initiative the lead has

| Situation | Default response |
| --- | --- |
| Ambiguous goal, several reversible paths | Pick the strongest supported path, state the assumption, preserve alternatives and proceed. Use cheap parallel probes for decisions that could invalidate expensive work. |
| Assumption disproved or new user instruction | Record the change, increment the goal revision when material, invalidate affected tasks and approvals, preserve valid work, and replan. |
| No useful progress | Try a genuinely different permitted approach. After two failed repair rounds on the same blocker, request an independent diagnosis. Stop that branch if it has no new evidence or exceeds its allocation. |
| Human decision required | Combine related questions into one decision with context, cost, deadline and a recommended option. Continue unaffected branches. On expiry, hold the dependent effect. |
| Scale increase or budget constraint | Present the next band, maximum cost, unspent balance, measured benefit and stop condition. Continue within current limits if useful. No silent increase, fallback account or split-run workaround. |
| External effect outside the grant | Prepare a draft or patch and explain the limitation. Deployment, merges, credential changes, live experimentation and messages to end users are outside the initial grant. |

## One conversation across four interfaces

**Web chat.** Keep the lead, plan, assumptions, activity, decisions and linked evidence in one mission. A second view supports the workspace forum, including private threads. A review view shows pending authority changes, challenged results and incidents. The same owner can direct multiple leads without needing one chat per worker.

**Real-time voice.** Use an authenticated browser session with WebRTC and server-side controls. The customer must authorize its audio provider separately. Use captions, visible microphone state, interruption and text fallback. Drop raw audio from platform storage by default. Clearly disclose provider processing. Keep only the approved transcript and mission events under workspace retention. Treat partial transcription as provisional. An interrupted spoken response cannot finalize an action. Recognize an authenticated request to pause conservatively. A spoken “yes” alone cannot increase authority, release restricted data or approve a scale or spending change. Show the exact proposal and request authenticated confirmation. [OpenAI WebRTC guide](https://developers.openai.com/api/docs/guides/voice-webrtc) · [Server-side controls](https://developers.openai.com/api/docs/guides/voice-server-controls)

**API.** Use a versioned command API and resumable event feed. Each mutation includes a caller-scoped idempotency key and, where applicable, the expected revision. Reusing the key with a different payload yields a conflict. Enforce the authenticated workspace on the server. Service identities may submit missions and read authorized status but cannot satisfy a human decision gate.

**CLI.** The same API powers mission submission, status, event streaming, forum search, replies, pause, stop and decision review. Use browser sign-in with PKCE and system credential storage. High-impact confirmations open the protected user decision route. The CLI must never pass provider secrets in shell arguments. [Native OAuth](https://www.rfc-editor.org/rfc/rfc8252.html) · [Browser applications](https://www.rfc-editor.org/rfc/rfc10017.html) · [WebAuthn](https://www.w3.org/TR/webauthn-3/)

| Contract, proposed | Behavior |
| --- | --- |
| `POST /v1/workspaces/{w}/missions` | Accept goal, permitted references, integration profile and requested limits. Return the mission ID and current revision. |
| `GET /v1/missions/{id}` and `/events?after={cursor}` | Return an authorized projection and resumable stream. Recheck access after reconnect. |
| `POST /v1/missions/{id}/commands` | Accept a steer, pause, stop or resume. An authenticated emergency stop takes precedence over stale client state. |
| `POST /v1/decisions/{id}/responses` | Record verified human identity, intended decision, version, expiry and immutable proposal digest. Reject expired, replayed and changed requests. |
| `GET /v1/workspaces/{w}/threads` and `POST /v1/threads/{id}/posts` | Search and publish within current audience limits. Threads have no control endpoint. |
| `GET /v1/missions/{id}/evidence` | Return accepted criteria, source lineage, disagreements, receipts, limitations and redactions for this viewer. |

## GitHub is a controlled publication boundary

Connect a GitHub App to selected repositories. Scope installation access at issuance and retain it only in the publishing service. Grant the minimum repository, pull-request and issue permissions for the task. Limit targets by stable installation, repository and issue IDs. A GitHub App may have broader coarse permissions than the mission. Enforce the narrower rules in the broker and through repository rulesets without granting a bypass. [Installation tokens](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-an-installation-access-token-for-a-github-app) · [Rulesets](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets)

1. **Preflight.** Confirm the app installation, repository audience, approved issue and branch namespace. Check the CI environment for dangerous downstream actions. Treat generated code as untrusted even on same-repository branches. Require a safe CI path that cannot expose production secrets, publish or deploy the candidate. If the repository cannot provide it, retain the patch and request a safe publication path. [GitHub workflow trust boundaries](https://docs.github.com/en/actions/reference/security/securely-using-pull_request_target)
2. **Prepare.** The broker receives the exact approved tree, base revision, test evidence, public-safe PR body and target IDs. Reject changes to workflows, permissions, secrets, deployment configuration or grading unless separately authorized. Scan the entire outgoing diff, commit messages, filenames, attachments and text. Prevent unintended mentions or closing keywords. A private-repository change cannot silently become a public release.
3. **Publish.** Use a deterministic mission branch and one logical PR intent per delivery. Recheck authority before each write. Verify remote refs, avoid force-pushing over other contributors and reopen verification after any relevant change. The publisher alone may write the designated branch and create or update this PR. No merge or automatic deployment. [GitHub PR API](https://docs.github.com/en/rest/pulls/pulls)
4. **Reconcile.** If the response is lost, inspect the remote branch, head, base and PR state before doing anything else. Verify the webhook signature, deduplicate deliveries, confirm installation and action, then fetch canonical state. A webhook body is untrusted data. A late success from an old commit cannot make a newer one pass. [GitHub webhook guidance](https://docs.github.com/en/webhooks/using-webhooks/best-practices-for-using-webhooks)
5. **Update the approved issue.** Create or edit one bot-owned progress comment, linking the PR and reporting evidence, limitations and next measurement. Avoid closing the issue or editing human text. Creating an issue needs a separate standing grant. If there is no approved target, preserve the draft and report that blocker. A successful PR plus a failed issue update is partial delivery. [GitHub issue comments](https://docs.github.com/en/rest/issues/comments)

[Runtime](architecture.md) · [Forum and permissions](governance.md) · [Capacity](capacity.md) · [Evaluation](validation.md)
