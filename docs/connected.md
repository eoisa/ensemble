# Connected mode

The default configuration is a synthetic, loopback-only demo. Connected mode is a separate deployment. It needs an operator-controlled HTTPS origin, a dedicated PostgreSQL database and identities. The demo switcher and live credentials are mutually exclusive. Start with an isolated development organization and synthetic inputs. Do not copy real data or credentials into public issues or commits.

For a workspace that can open pull requests, consider [running publication separately](separate-publication.md). It keeps the GitHub App key away from model workers. The combined worker remains available without `processLogins`.

An administrator can enable [two model readings before a protected evaluation](account-readings.md). The launch requires a review of the exact catalog and both account charges. A fixed evaluation remains available without this option.

## Service setup

1. Build with `make bootstrap build`. This embeds the console in `.local/bin/ensemble`. The installed binary can run outside the checkout.
2. Create a dedicated database, a migration account and a login role named `ensemble_runtime` without superuser, schema ownership or row security bypass. Give the migration account permission to create the `ensemble` schema and grant its tables to the runtime. Use your secret manager to supply separate `ENSEMBLE_ADMIN_URL` and `ENSEMBLE_DATABASE_URL` connection strings. Use authenticated, certificate-verified TLS across a network.
3. Set `ENSEMBLE_CONFIG` to an existing protected configuration file based on the example below. Run `ensemble init` with both database URLs to apply checksummed migrations and provision new workspaces. An existing deployment must match the configuration. Follow the [update procedure](#change-an-existing-deployment) for changes.
4. Remove the administrator connection string from the runtime environment. Run `ensemble serve` behind a reverse proxy that preserves the exact configured Host, supports unbuffered server-sent events, restricts request rates, terminates TLS and routes only the approved origin. `ENSEMBLE_LISTEN` defaults to `127.0.0.1:7310`. Keep the application listener private. Sessions use opaque credentials verified against the shared database. The callback may land on a different replica. The one-use challenge and completed session both survive API process restarts. See [emergency controls](control-drills.md).
5. Register `https://ensemble.example.org/auth/callback` at the configured OIDC issuer. Identity is the issuer and exact subject. The server verifies the token, redirect, nonce, state, PKCE verifier and authentication time. Browser approval requires a recent interactive login. Integrations can use service-only bearer tokens for ordinary API operations. Store only a SHA-256 digest of a high-entropy random token in `keyDigest`. Send the original via the Authorization header. Service identities can participate in workspace discussions. Restricted threads only admit human members. This check also applies to previously stored memberships. An API key alone cannot approve a limit change in connected mode.

```json
{
  "demo": false,
  "origin": "https://ensemble.example.org",
  "oidc": {
    "issuer": "https://identity.example.org",
    "clientId": "ensemble",
    "secretEnv": "ACME_OIDC_SECRET"
  },
  "workspaces": [{
    "tenant": "acme",
    "space": "product",
    "policy": {
      "id": "product",
      "name": "Acme Product",
      "budget": 100000000,
      "maxWorkers": 16,
      "allowLarge": false
    },
    "accounts": [
      {"id":"operator", "name":"Product operator", "role":"admin", "subject":"assigned-by-the-issuer"}
    ],
    "routes": {
      "lead": {
        "provider": "openai",
        "accountId": "acme-openai-product",
        "keyDigest": "replace-with-the-model-key-sha256",
        "model": "replace-with-approved-model",
        "secretEnv": "ACME_OPENAI_TOKEN",
        "inputMicrosPerMillion": 2000000,
        "outputMicrosPerMillion": 10000000,
        "maxInput": 32000,
        "maxOutput": 4096,
        "requestsPerMinute": 10,
        "tokensPerMinute": 100000,
        "concurrency": 2
      }
    }
  }]
}
```

The example uses a single route. Supply explicit entries for `lead`, `coordinator`, `analyst`, `researcher`, `reviewer` and `builder` to use all roles. The verifier is appointed by the runtime. The provider must be `openai` or `anthropic`. Operators must approve each route for every input in the workspace that can be supplied to it, including agent-eligible posts, prior results and the project brief. Use separate workspaces when data or destination policies differ. Use a dedicated approved project or server credential per customer. There is no automatic failover, account pooling, consumer login relay or implicit delegation to a provider-hosted tool.

The [OpenAI Responses API](https://developers.openai.com/api/docs/guides/text) adapter disables response storage. The [Anthropic Messages API](https://platform.claude.com/docs/en/api/messages/create) adapter uses the [2026-10-21 request version](https://platform.claude.com/docs/en/api/migration-2026-10-21). Both use text only and parse one proposed action per turn. The service never receives an agent shell command. Review provider retention and data-residency obligations before any use.

To supply aggregate product counts separately from the repository, use [workspace measurements](measurements.md). Declare grouping, numerator, denominator and the exact population filter at import.

Use [a dedicated database login](database-identity.md) for a worker or API that serves just one workspace. Include login replacement in the rollout plan for changed policies.

## Model accounts and key rotation

Each route needs an operator-verified `accountId`, `secretEnv` and `keyDigest`. The provider and account ID together identify a billing and rate-limit pool. Use one stable ID for the entire pool, including when two roles use different credentials from the same project. Record that mapping in your private deployment inventory. Ensemble cannot discover that two different keys on two differently named accounts share a vendor-side quota. Verify ownership and limits directly with the customer.

Use a high-entropy API key. Keep it in the worker secret store. Pipe its exact value from that store to `ensemble key-digest` on a trusted host. The helper accepts one optional final line ending. It writes one lowercase SHA-256 digest and never accepts a key as an argument. Keep the digest inside the protected configuration too. Do not pipe a password or a low-entropy secret. An operator can perform all of the following checks offline.

```sh
# MODEL_KEY_FILE points to a protected secret mount.
ensemble key-digest < "$MODEL_KEY_FILE"
# Put the resulting digest in the role's keyDigest and set ENSEMBLE_CONFIG.
ensemble validate
# On the worker, with the real environment and local checker mounted.
ensemble validate --worker
```

The first validation reads the configuration and quota policy without needing model credentials. Worker validation also checks the exact credential fingerprints, any local checker, and the optional publication policy and private key. Neither validation opens a database or makes a provider request. Neither proves permission or available quota at the vendor. A worker also checks the actual credential before admission and dispatch. A different key under the same environment name fails closed.

Review shared quota numbers and individual role ceilings with `ensemble model-check TENANT/SPACE`. The [model review](model-check.md) includes an optional, explicitly authorized provider metadata lookup. It never submits a prompt.

Use a pinned model identifier. If an approved request alias resolves to a different identifier on the usage receipt, specify that exact string as `receiptModel`. A missing or unexpected model, missing usage, excessive usage or ambiguous response leaves the maximum charge outstanding. An operator must check the customer account before further work.

To rotate a key on the same account, keep the account ID and environment name, replace the secret and its digest, and follow the [deployment change procedure](#change-an-existing-deployment). The deployment changes, old processes lose authority, and affected missions pause. The prior quota reservations, outstanding charges and rolling minute continue to count. A reviewed rotation alone preserves the mission's approved destination. Changing the account, model, approved receipt model, limits or provider changes that destination binding.

Migration 016 adds write-once ownership records for provider accounts and credential fingerprints, including prior keys. A collision with another workspace or a different account fails installation even if the two operators submitted separate configuration files. On upgrade from a version that identified a quota by API key, drain requests, reconcile uncertain charges and allow one full rolling minute after the last reservation before installing routes. Use one database per coordinated deployment. Independently operated databases require their own dedicated projects or external quota management.

## Browser sign-in

Use [OpenID Connect authorization code flow](https://openid.net/specs/openid-connect-core-1_0.html#CodeFlowAuth) with a single trusted issuer, an exact HTTPS callback, one client audience and [PKCE with S256](https://www.rfc-editor.org/rfc/rfc9700.html#section-2.1.1). Discovery, token and key requests require HTTPS. The production server uses host-only, Secure, HTTP-only cookies. The callback validates a one-use state, nonce, issuer, signature, audience, authorized party if present, expiry and recent authentication time. Browser sessions last eight hours with a ten-minute window for privileged decisions. The initial sign-in state is valid for five minutes. The browser holds the challenge details in a temporary cookie. Only a digest resides in PostgreSQL. Do not log request cookies, OAuth codes or callback query strings.

The ten-minute interval starts at the signed `auth_time` event, clamped to database time. [OpenID Connect authentication requests](https://openid.net/specs/openid-connect-core-1_0.html#AuthRequest) use `max_age=0`. If a browser action returns HTTP 403 with code `reauthenticate`, leave the original tab open. Choose **Prepare sign-in** and then **Continue to sign in**. Use the same identity in the new tab. Return to the original tab to review and submit again. **Confirm identity** beside the account name also starts this flow in advance. The synthetic demo only replaces a test session.

The console posts an empty JSON object to `/auth/confirm` with its current cookie. A separate, single-use challenge binds the prior session digest and start time. The issuer receives no previous token, local routing hints or pending operation. The callback rejects a signed identity that cannot use the original session, a revoked or expired session and an authentication more than one minute before the challenge. A successful response rotates the credential and records the old session’s revocation atomically. See [OWASP reauthentication guidance](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html#reauthentication-after-risk-events). The browser reads `GET /auth/session` to detect a changed session tag. The tag is display-only, and the server still authorizes each new request. The console never automatically repeats a rejected operation.

`TestHostedSignInAcrossInstances` runs an isolated HTTPS identity provider with a temporary signing key, validates PKCE at its token endpoint and races two API replicas on a single callback. It also checks client and subject mismatches, malformed responses, stale authentication, expiry, logout and replay. It races two confirmations with separate codes against one old session and attempts to renew as another valid administrator. `TestRecentProofStartsAtIssuerEvent` checks the time boundary. A browser test simulates the step-up response, rotates a real demo session and verifies the unchanged draft and ceiling until an explicit second submission. Validate discovery, claim semantics, consent and lifetime policies again with the actual customer identity provider.

Administrators can opt into [suggestions for the next worker limit](scale-reviews.md) when starting a mission with a fresh browser identity. Each step needs a new, explicit decision from the owner. Provider limits, budgets and publication rights remain independent.

## Terminal sign-in

Follow the [terminal guide](terminal.md) for a browser-approved connection. A grant is limited to one member and workspace, expires within an hour and remains bound to its approving browser session. Keep `/auth/terminal/*` on the same HTTPS origin. Apply authentication rate limits at the gateway and exclude request bodies, cookies and authorization headers from logs. A terminal credential cannot approve a decision or start connected work.

## Native application access

Register a client in the workspace's `applications` list and follow the [native application guide](applications.md#register-and-authorize-a-hosted-app). Applications can request workflows-only access or explicitly approved full delegation within the user's role. The default registration permits workflows only.

## Change an existing deployment

Running `ensemble migrate` on a current database checks the complete ordered list of file names and SHA-256 digests and verifies the row policies under a shared transaction lock. Ordinary reads and writes can proceed. A missing suffix triggers a separate exclusive transaction that reads the manifest again before applying any changes. A gap, changed digest or unexpected later migration fails the check. Use a matching binary and keep the deployment drain for real upgrades. The two transactions avoid upgrading a held lock. [PostgreSQL documents shared and exclusive advisory locks](https://www.postgresql.org/docs/17/functions-admin.html#FUNCTIONS-ADVISORY-LOCKS).

Migration 014 adds [stored generated columns](https://www.postgresql.org/docs/17/ddl-generated-columns.html) and replaces indexes on tasks, artifacts and expenses. Plan a maintenance window, free disk for the table and index rewrites, and a tested backup. Drain workers first. Apply the migration once with the setup account before starting services that use the new columns. Run `ANALYZE ensemble.tasks, ensemble.artifacts, ensemble.expenses` as the database owner after a large load. See the [PostgreSQL ALTER TABLE notes](https://www.postgresql.org/docs/17/sql-altertable.html) and the [restore drill](restore.md).

Migration 053 adds the offline [retirement registry and identity safeguards](retirement.md). As with earlier deployments, apply the migration before starting current binaries. The migration itself removes no customer data.

Migration 042 moves current deadlines and provisional counts to [a separate lease table](lease-storage.md). Stop admission and drain or pause ongoing missions first. Resolve uncertain external effects and retain billing reservations. Quiesce **all** earlier processes, including API replicas, workers and maintenance clients, before taking the backup and running `ensemble migrate`. A mixed deployment can assign the same work twice because older code sees only the original grant deadline. The migration copies outstanding clocks in its transaction and checks the caller-rights view on startup. A binary rollback by itself is unsafe. Follow the [restore procedure](restore.md) if rollback is necessary.

1. Drain workers, take a backup, and verify **the complete membership list** and all route settings for each workspace in the new file. Deliver the updated file to every instance. Never set `spent`, `held`, `revision`, `frozen` or `suspended` through deployment configuration.
2. Run `ensemble sync` with the checked `ENSEMBLE_CONFIG` and both database URLs from the migration environment. The command applies changes to each listed workspace in its own transaction. An error in a later workspace leaves the earlier successes applied. Reapplying the same file is safe. Removing a whole workspace from the file is **not** a deprovisioning mechanism. Freeze the workspace, drain all of its instances, and revoke external credentials before retiring it.
3. For each changed workspace the command pauses unfinished missions, revokes browser sessions and temporary reviewer grants, and disables omitted members. An operator must explicitly list a disabled account as enabled to restore its configured access. Existing participant suspensions, emergency freezes, bills and uncertain reservations survive. An interactive suspension still needs a human restore. A lower budget cannot erase a liability. A reduced worker ceiling narrows previous approvals.
4. Launch new processes without the migration URL. `GET /readyz` checks the database version pinned to each workspace in the process. A stale process loses access on its next transaction even if a later deployment restores the original file. `GET /healthz` checks basic database liveness only. Stop or replace stale processes. Previously deployed binaries that predate this mechanism must be fully stopped before adopting it.
5. Inspect disputed costs and writes before resuming eligible missions. A connected mission bound to a different provider, verification module or GitHub target cannot resume under changed settings. Start a newly authorized mission for that work.

Each member ID is permanently associated with its issuer and subject or with a service identity in that workspace. Reassigning an ID or giving an existing principal another ID is rejected. Rotate a service token by replacing the digest while retaining the ID. There must be a current administrator. The first upgrade from a pre-binding database requires explicit `ensemble sync` for a hosted workspace. Validate all historical IDs against their actual owners before that first binding. Use an independent database for demo data.

## Budget and limits

An administrator can [check a model-backed draft](launch.md) before starting. The preview lists the lead reservation ceiling, role and account limits, free slots and any authorized GitHub writes. It makes no model or external requests.

Amounts are integer millionths of a US dollar. The illustrative rate card is **not** populated automatically. Configure upper-bound prices including premiums for your model, contract and service tier. Reserve the full input and output limits before every call. Enforce a conservative encoded-byte input bound with additional framing headroom. Unknown charges remain reserved. A customer admin may reconcile by accepting maximum liability. Reported usage is rounded up to the nearest microdollar per request. A paid invalid response still counts.

The same account must use consistent rate limits across roles. Admission uses an atomic rolling minute of request counts and conservative token reservations. A route change invalidates the mission’s binding. Ensemble does not control other applications using a vendor account, vendor-side accounting changes, infrastructure charges or taxes. Host-side spending policies remain necessary.

For optional protected test telemetry, see [the WASI progress contract](capacity.md#protected-test-progress). Previously configured modules do not opt in automatically.

After an interruption, consult the [stop receipt](recall.md). For multiple unknown charges, a workspace administrator can [review up to 1,024 calls together](recall.md#review-unresolved-calls-together) and permanently account for their reserved maximum. The ledger decision does not initiate a payment or resume work.

From a metered response ID, an administrator can [trace the recorded worker, sponsor and amount](model-response.md) without contacting the provider.

For a funded trial, [compare each participating provider account with an independent statement](statements.md). The operator can inspect all revisions, unknown charges and repeated receipt references before accepting the numbers.

## Provider waits and hard limits

When a model account returns HTTP 429 the gateway checks documented error codes for billing and spend limits. OpenAI can return a billing error under HTTP 429, and Claude can identify the monthly cap under `error.details.error_code`. [OpenAI rate limit guidance](https://developers.openai.com/api/docs/guides/rate-limits) · [Claude error codes](https://platform.claude.com/docs/en/api/errors)

* **Temporary throttle.** A database record pauses new requests to that account across roles, missions and replicas. Other pools and customers have independent records. The scheduler respects a valid `Retry-After` in seconds or HTTP-date format. Rejections in one wave can extend a pause. Successive waves add backoff up to 64 seconds plus at most half a second of jitter. A longer provider minimum takes precedence. [HTTP Retry-After](https://www.rfc-editor.org/rfc/rfc9110.html#section-10.2.3) · [Claude rate limits](https://platform.claude.com/docs/en/api/rate-limits)
* **Human review.** Recognized billing or usage errors suspend the affected pool. An unrepresentable wait interval requires review as well. Check the actual provider account before clearing the hold. A missing or unfamiliar error code falls back to the bounded temporary path. A task blocks on its third failure. No worker increases a spending limit, buys credits, switches to another account or changes its approved model.
* **Uncertain charge.** Loss of a success receipt, an interrupted request, an ambiguous stream or a server error can mean work was performed. Ensemble keeps the reserved maximum for reconciliation. It never uses the 429 retry policy to silently replay a possibly billed attempt.

[Active workers check for revocation](worker-pools.md#stopping-an-in-flight-call) across API and worker processes. Cancellation is cooperative. A paused mission may still owe for work sent earlier.

The final preflight uses one fresh model start per account-backed connected attempt. A second dispatch check for the same attempt is rejected. Heartbeats cannot create another start. A hold that arrives after reservation but before this check defers the worker and settles that unsent attempt at zero. An already authorized call may still be in flight. Its reservation stays in force until settlement or operator reconciliation. Attempted requests still count toward the rolling minute even at zero charge. An accepted preflight does not prove that the external provider received anything. Drain older workers before applying migration 019.

Administrators and security reviewers can see affected roles under **Workspace → Model routes**. The mission capacity forecast also indicates waiting periods. After restoring capacity, a freshly authenticated administrator can choose **Review account limit**, enter a short non-sensitive verification note, then confirm. The equivalent request is `POST /v1/workspaces/{space}/provider-review` with the current notice, a listed role and a reason. The notice is specific to the latest report. Review does not shorten a valid provider minimum. It allows otherwise eligible work and leaves blocked missions stopped until deliberately resumed. The API returns no provider error bodies or billing identifiers.

`TestStartOnceAndAccountPause` races two service instances and 16 calls to authorize one start, then injects a throttle among running and reserved siblings. It checks the retry boundary, a second pool, another customer, ledger settlement and duplicate preflight. `TestProviderReviewIsExplicitAndBound` checks role, notice freshness and retained delays. The browser test uses intercepted notices. The real connector exercise uses intercepted provider responses.

## Streaming output

For an approved route, set `"stream": true` inside that role's route object to enable arrival measurements. It is off by default. Each route can use a different setting. It participates in the workspace binding, so changing it follows the [deployment update procedure](#change-an-existing-deployment).

The adapter reads bounded [server-sent events](https://html.spec.whatwg.org/multipage/server-sent-events.html#parsing-an-event-stream). It does not publish partial text to the forum or permit partial actions. The OpenAI adapter follows [Responses streaming events](https://developers.openai.com/api/reference/resources/responses/streaming-events), checks the response identity and event order, and compares text deltas to the completed message. A completed text part alone cannot release a hold. The Anthropic adapter follows [Messages streaming](https://platform.claude.com/docs/en/build-with-claude/streaming), orders content blocks and uses the final cumulative output count. The adapter excludes pings, reasoning and signatures from text timing. Both require a complete receipt within the configured maximum charge and token limits.

Interrupted or ambiguous streams retain their holds for reconciliation. Incomplete answers with valid final usage are charged and produce no action. Unknown frame types or unsupported content can stop a run. Rehearse a route before admitting customer work. Ensemble stores [timing evidence](capacity.md#recount-one-real-local-mission) for authorized, completed actions. These observations cannot establish internal provider execution time.

`TestMixedProviderWorkflow` exercises both modes against scripted HTTP responses and real PostgreSQL, including nested delegation, a protected check and the final ledger. `TestHostedStreams` and the receipt tests exercise malformed, incomplete or inconsistent events. This is a protocol rehearsal. No customer provider account is used.

## Select an improvement before connecting

For a goal such as “Make onboarding better,” [compare candidate areas and detach the selected private tests](connected-portfolio.md). The worker binds the chosen program to an operator-approved baseline. The lead can assign changes to one or more files, then use the same publication controls described here.

## Roles and bounded inputs

The root lead can record a [working assumption](assumptions.md) on any approved `fork` or `note`. This is a hypothesis, an alternative and a proposed check. The runtime attributes it to the accepted attempt and keeps the original in the revision history. The model may omit this field.

For a read-only request choose **Research report**. The runtime removes the builder role across the delegation tree. **Verified change** requires both a configured builder and a checker for the selected snapshot. A lead can delegate only to the configured eligible roles. Changing the source, execution mode or requested result clears the publication checkbox. For publication, the administrator sees the repository, base branch and issue number. The runtime checks the permitted file list before storing a candidate and the GitHub broker checks it again.

The provider request preserves the objective, assignment, live role permissions and output contract. It measures the encoded request, including JSON escaping, against the approved input allowance with 1,024 units of framing headroom. It fails before making a request if the required material cannot fit. A short prompt can omit older results. The latest requested page, the most recent passing and failing verdict references, eligible filenames, peer findings, forum posts and subordinate outputs compete for the remaining space. The byte count gives a conservative bound for this text-only protocol. Actual input and output charges come from the provider receipt.

When separate teams produce changes to different files, planners can [combine checked patches](delegation.md#combining-work-from-several-teams) for a new independent evaluation. The lead must select the exact passing patch it wants to deliver.

Workers can request one observation per turn using the following actions. Source material and results remain untrusted. None of these actions opens a host path or accepts a shell command.

| Action | Observation |
| --- | --- |
| `{"kind":"files"}` | Sorted snapshot paths. Builders see markers for permitted paths. |
| `{"kind":"find","query":"first_project_24h"}` | First UTF-8 byte position of a case-sensitive literal in each matching file. |
| `{"kind":"read","path":"events.csv","offset":0}` | File text. A builder must read each affected file before submitting edits. |
| `{"kind":"brief","offset":0}` | Supplied product brief. |
| `{"kind":"catalog","offset":0}` | Current-revision evidence IDs, types, titles and verdict connections. |
| `{"kind":"evidence","artifact":"ARTIFACT_ID","offset":0}` | Text of that artifact from the current revision. |

Use the returned next offset on the same action. It counts bytes for text and rows for the catalog. A source page is at most 8,192 bytes before model-specific excerpting. The next offset reflects the excerpt actually presented, including when a multibyte character crosses the boundary. Independent reviewers cannot request peer evidence, even by guessing an ID. The verifier sees the candidate under test.

The input record covers the whole authorized job, including retrieved pages that may be shortened or omitted from a given prompt. **Inspect inputs** shows offsets, lengths, file and artifact references, and a digest of each page. The receipt excludes raw text and search strings. The full source snapshot, bounded read results, model history and evidence are sensitive workspace data in the database. Avoid storing secrets in any of them.

[Connected reports](measurements.md#sources-behind-a-connected-report) require a source excerpt or a complete server measurement in the final request. The service labels the lead’s interpretation separately.

### What a builder can edit

A builder can retrieve 8,192 bytes but have room for just a few hundred in the final request. When that happens the remaining bytes cannot justify an edit. Each protected builder needs gapless coverage of the exact original text it proposes to replace. It can cover the text in several reads and in any order. If a hosted builder misses part, the service returns the first missing byte offset so it can request that page. Other assignments, prior generations, file lists, forum quotes and model notes confer no coverage. The deterministic exercise has no model inputs and retains its separate fixed edit rules.

**Inspect inputs** or `ensemble inputs ATTEMPT_ID` shows a list in `request.files` when measured. Each entry points at a specific typed read by `turn`. The file path and byte offset come from that read. Count `bytes` from its offset, starting at zero, and compare the SHA-256 `digest` with those original UTF-8 bytes. Excerpts exclude JSON escapes, line numbers, continuation labels, truncation markers and any added final newline. An empty list means no source bytes attributed to typed file reads in this request. A missing or null list means unavailable.

The trusted adapter checks the final serialized request after truncation. It can credit only a matching file excerpt and the service verifies the read, snapshot, digest, length, permission and UTF-8 boundary. One excerpt cannot credit two repeated reads. The receipt is written at dispatch authorization. A rejected request or lost provider response cannot prove use. Only the live builder’s settled responses with no provider error update the stored coverage for edits. An invalid action can be retried under the existing limits. Independent checking of the resulting candidate is still required.

These receipts measure the structured file observations and forum entries. A model can also see other material, including a brief, summaries and earlier messages. The ranges cannot establish that the model understood the text or that the change solves the human’s goal.

`TestRecordedBuilderExcerpts` rejects an attempted edit beyond the first excerpt, accepts a second read of the missing bytes and admits the revised proposal for verification. `TestBoundedConnectedInput` compares exact excerpts on both hosted protocols. `TestNumberedFileReceipt` covers multibyte boundaries and the local adapter’s presentation. `TestEditCoverage` exercises overlap, gaps, reordering and generation changes.

## Optional analysis tools

Administrators can grant a mission [read-only measurements](analysis-tools.md) from an approved catalog. The agent chooses a tool by key. The program and exact inputs are fixed by policy. Results can appear in the model requests of other roles, so review their recipients as well as who can invoke each program.

## Source and verification

An administrator can [prepare a selection from a Git commit](intake.md) or import [this example](../examples/snapshot.json) under **Workspace → Import JSON snapshot**. Review the destination, file list and SHA-256, then choose **Import to workspace**. The service accepts a UTF-8 map of at most 500 files, 128 KiB per file, 2 MiB in total, plus approved metadata. Imports are visible to the workspace. The path and secret filters are defense in depth. The operator is responsible for minimizing data before upload. Never include a credentials directory, tokens or customer-identifying records.

For a real patch, build a **trusted** WASI verification command independently of the untrusted source. This example reads a declarative policy and tests three requirements.

```sh
GOOS=wasip1 GOARCH=wasm go build -o .local/verify.wasm ./examples/checker
shasum -a 256 .local/verify.wasm
```

Add the following object to the authorized workspace, pinning the imported source ID and exact digest, then sync configuration and restart. Use an absolute module path in a managed deployment.

```json
{
  "sandbox": {
    "module": ".local/verify.wasm",
    "sha256": "replace-with-checker-digest",
    "snapshot": "replace-with-import-id"
  }
}
```

The [wazero runtime](https://pkg.go.dev/github.com/tetratelabs/wazero) instantiates a fresh WASI guest for each of the base and candidate. The checker sees a virtual read-only filesystem, no host mounts, no inherited environment and no network. Each run has a six-second context deadline, 128 MiB of linear memory and 8 KiB of output. The guest prints one JSON object with integer `checks` and `passed` plus a string `summary`. The protected suite must fail on the base, pass on the patch and preserve the check count. Pin a checker with the exact tests appropriate to the repository. This interface is not a general Linux shell, and guest linear memory is not a host-process memory cap.

## Optional GitHub App

Before a funded trial, [check the destination and file digests](github-check.md) against the reviewed Git selection receipt. The preview stays offline. A separate operator command can verify the remote state with a read-only grant.

Keep `github` absent until the selected repository has a safe CI path. An authorized publisher can trigger repository workflows by pushing a branch. Review workflow permissions, third-party actions, credentials, deploy hooks and branch rules before asserting `isolatedCI`. Do not grant the App an exemption from branch protection.

```json
{
  "github": {
    "appId": 123,
    "installationId": 456,
    "botId": 789,
    "keyEnv": "ACME_GITHUB_APP_PEM",
    "repository": "example/product",
    "repositoryId": 111,
    "issue": 7,
    "issueId": 222,
    "base": "main",
    "files": ["src/welcome.js"],
    "checks": {"protected-checks": 333},
    "snapshot": "replace-with-import-id",
    "isolatedCI": true,
    "private": true
  }
}
```

Replace all example IDs. `botId` is the GitHub App bot user ID. Values in `checks` are trusted check-run App IDs. The snapshot’s `base` must be a full Git commit SHA. Every supplied source file must match its remote blob. The initial publisher supports small UTF-8 projects with at most 100 imported files, existing ordinary files only, and complete single-page API responses. The App needs permissions for contents, pull requests, issues and reading checks. Tokens are [scoped to one repository and the current operation](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-an-installation-access-token-for-a-github-app).

**Check the issued grant.** The worker asks for just the numeric repository ID and the permissions for this step. It [validates the token response](https://docs.github.com/en/rest/apps/apps#create-an-installation-access-token-for-an-app) before sending any repository request. Use an installation that returns `repository_selection=selected`, one repository with the approved ID, full name and visibility, an expiry and an explicit permissions object. The worker refuses an expired token, one lasting more than an hour plus two minutes of clock tolerance, or an incomplete or ambiguous response. Keep worker clocks synchronized.

Contents, pull requests, issues and checks must be readable. The only permitted increase is write access to contents for a branch update, pull requests for initial creation, or issues for the approved comment. The worker allows read-only metadata when present. A read-back after a lost response must have a read-only grant. Every request rechecks local authority and the worker checks token expiry before each repository call. The App signing key is still sensitive. Keep it with the dedicated worker and restrict installation access separately.

The broker verifies an exact tree, creates a new mission branch, verifies the open PR, checks the expected head and trusted check identities, and writes one bot-owned issue comment. It has no merge, force-push, deploy, customer notification, issue-closing or user-edit operation. An ambiguous response initiates read-back. If verification is inconclusive, the mission remains partial. Do not clear the hold by changing the idempotency key. [Git trees](https://docs.github.com/en/rest/git/trees) · [Pull requests](https://docs.github.com/en/rest/pulls/pulls) · [Check runs](https://docs.github.com/en/rest/checks/runs) · [Issue comments](https://docs.github.com/en/rest/issues/comments)

By default, a failed check stops publication. The [CI correction guide](ci-repair.md) explains how an operator and a mission owner can opt into one or two independently verified follow-up commits to the original pull request, within the same budget.

After confirmed delivery, an administrator can [compare the record with GitHub](github-audit.md) before human review. This repeats the reads under a separate read-only grant and cannot change the recorded delivery.

### When GitHub publication stops

Open the mission's publication steps and read the first unresolved result. The broker identifies the step without copying any remote error body, source text, account token or API response into its failure message.

| Unconfirmed step | Inspect before continuing |
| --- | --- |
| App installation grant | App ID, installation, key, exact repository grant and permissions for the step |
| Repository or issue | Repository ID, name, visibility and active state. Issue number, ID, repository, open state and lock |
| Base or source | Exact branch and commit, complete Git tree and source bytes |
| Edit, branch or correction | Allowed files, selected candidate, expected parent and prior receipts |
| Pull request or checks | Open PR, author, base, head, required names and trusted check-run App IDs |
| Issue comment | One matching comment by the approved bot on the reviewed issue |
| Publication authority | Current mission, revision, publisher assignment and stop state |

A missing answer leaves the check unconfirmed. It does not show that the remote value was wrong. Before every step, the broker requires explicit [repository](https://docs.github.com/en/rest/repos/repos#get-a-repository) visibility, archive and disabled flags, the reviewed open [issue](https://docs.github.com/en/rest/issues/issues#get-an-issue) in the same repository with an explicit unlocked flag, and the exact [branch reference](https://docs.github.com/en/rest/git/refs#get-a-reference) pointing to a commit. These fields are in GitHub's [versioned REST schema](https://raw.githubusercontent.com/github/rest-api-description/f6e4f83cce295bae027f1e53bb6d36c97c945f5e/descriptions/api.github.com/api.github.com.2026-03-10.json). It rejects repeated keys, including case aliases, in those replies. A matching commit ID on another branch is insufficient.

For [pull requests](https://docs.github.com/en/rest/pulls/pulls#list-pull-requests) and [issue comments](https://docs.github.com/en/rest/issues/comments#list-issue-comments), only a complete HTTP 200 listing with no matching entry can authorize creation. A [404 can indicate missing access](https://docs.github.com/en/rest/using-the-rest-api/troubleshooting-the-rest-api#404-not-found-for-an-existing-resource). The only 404 that allows an attempt is for the exact mission ref, and that operation can only create a new ref. The broker still has to verify the result. Every GET must return one complete response, with no range or [pagination links](https://docs.github.com/en/rest/using-the-rest-api/using-pagination-in-the-rest-api). This limits each search to one page of up to 100 results. Long issue threads may need a new reviewed target. The broker never follows a link in a GitHub response.

The broker requires an explicitly complete [tree](https://docs.github.com/en/rest/git/trees#get-a-tree), distinct comment IDs with authors and bodies, and [check runs](https://docs.github.com/en/rest/checks/runs#list-check-runs-for-a-git-reference) with a matching count, unique IDs and matching head commits. Duplicate JSON keys anywhere in a response stop the step. The [collection tests](../internal/publication/collection_test.go) cover partial replies before a write and failed confirmation after a successful PR or comment. A later complete read can confirm the original write.

The [tests](../internal/publication/targets_test.go) substitute 17 incomplete, inconsistent or ambiguous replies. A first attempt must stop before any repository mutation. An attempt to resolve an earlier uncertain write must remain uncertain. A separate control substitutes the wrong reference after a branch was created and then supplies a valid response. Only the valid read resolves the step. Neither read repeats the write.

### Interrupted publication

If multiple attempts produce patches, the lead must name a single passing candidate. Selection checks the revision, immutable patch ID, base digest, candidate digest and an independent verdict from another attempt. The release service binds every outbound request to the exact dispatch, including the target, prior receipts and whether the operation is read-only. An old permission cannot be used to change the operation.

If the response to a write is lost, the scheduler first tries to confirm the same remote object with a read-only token. An inconclusive result leaves the step unresolved. Choose **Check remote status** on the affected mission to read again. A check requested on a paused mission returns it to paused. Review the result before explicitly resuming. Late confirmations may settle the original step during a pause, even the final issue update, but they cannot resume the mission. Steps confirmed before a pause are preserved. An inconclusive operation can require operator investigation outside Ensemble. A stopped mission closes all subsequent dispatch.

### Rehearse without credentials

Use `make hosted` for reproducible scripted decisions. Use [the optional model rehearsal](model-rehearsal.md) for a live local model making the decisions through both provider request formats. Both substitute GitHub responses. Neither requires external accounts.

Run `make hosted` after local setup. It uses a disposable database in Ensemble's socket-only local cluster and a temporary worker login. The [exercise](../internal/publication/hosted_test.go) sends real HTTPS requests to a loopback service alternating between two API instances. Each has a separate connection pool. A [local issuer](../internal/testkit/identity.go) supplies the synthetic person's sign-in response. The service performs OIDC discovery, a one-use code exchange with PKCE and signature verification. The two customers share a username and workspace name but have distinct tenants and subject identifiers.

1. An administrator imports the sample over HTTPS. The client repeats the same request against the other API instance. Both must return the same receipt. Before explicit configuration, a request to publish is rejected.
2. A reviewed deployment binds the exact imported snapshot, a locally built WASI checker, two synthetic model accounts and a simulated GitHub App destination. The old API fails closed. The new API rejects the previous session. The second customer's unchanged session continues to work.
3. After fresh authentication the administrator reviews the returned destination and launches **Make onboarding better.** The client repeats the submission with the original idempotency key. A second customer cannot inspect or stop the run, and the worker's scoped database login cannot read that customer's workspace.
4. The worker drives the normal engine with scripted OpenAI, Anthropic and GitHub transports. The exercise requires the correct assignment counts, two WASI verdicts, a rate limit and recovery from a lost issue response. All four delivery receipts must agree on the verified candidate and commit. The test retires the worker login, then downloads the patch and compares its digest, source, verdict, process attribution and charges with the ledger. It checks access to the same endpoints from the other account.

In a local run the API reported 17 settled attempts, 42,000 simulated microdollars and zero open reservations. The owner received the checked patch. No external provider, repository, organization identity service or paid account was used. This is a local integration test of the connected configuration. DNS, proxy settings, external identity policy and actual installation permissions still require an authorized staging rehearsal.


Run `make test` to include `TestConnectedMission`, or use the following command after local setup.

```sh
export PATH="$PWD/.local/tools/go/bin:$PATH"
eval "$(scripts/db env)"
go test ./internal/publication -run '^TestConnected(Mission|JointChange)$' -count=1 -v
```

The exercise loads a real snapshot, a compiled WASI checker and a temporary database workspace. It substitutes scripted HTTP responses for both model APIs and GitHub. An independent reviewer receives one rate limit. A coordinator receives a failing verdict for a patch that restores the invitation but removes membership validation. Its next builder corrects the patch against the original base. The checker requires all three conditions. The lead selects only the passing candidate. During publication the issue comment succeeds remotely in the fixture, but the reply is lost. Read-back must find that comment without another write.

The test checks 15 model requests including the rate limit, eight accepted assignments, two protected evaluations, four confirmed publication steps, five repository mutations and no duplicate comment. Every repository request crosses the live authority gate. This tests connector behavior under a specified sequence of decisions. Real model quality, service quotas, GitHub installation permissions and CI remain separate deployment checks.

`TestConnectedJointChange` runs the [two-team example](delegation.md#combining-work-from-several-teams) with eleven model requests, three protected verdicts and two files delivered in the same simulated pull request. Only the combined verdict passes. The scripted issue response is lost and recovered by read-back here too.
