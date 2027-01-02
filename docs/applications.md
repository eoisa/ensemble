# Building a native Ensemble application

The [TypeScript SDK](../sdk/typescript/README.md) exposes the [version 1 contract](../api/openapi.json) and runs trusted application tools. Use the same package for the web console, a Node service, or an Electron main process. The first client is [Owlfred](https://github.com/eoisa/owlfred). The package is built locally from source. No registry account is required.

Choose how the application delegates work.

* **General-purpose tasks** use `client.tasks` to plan an open-ended instruction, collect selected sources, delegate work and independently review an answer, email or patch. The SDK builds linked application workflows. [Task API and connectors](../sdk/typescript/README.md#general-purpose-tasks).
* **Workspace missions** use the existing server team. Create, preview, steer and inspect them with `client.missions`, `mission.api` and `client.workspace`. These support local practice, connected work and evaluation under the workspace's actual configuration.
* **Application workflows** use a plan and tools defined by the host. The server checks dependencies, admission, claims, costs, review decisions and command ordering. The client runs the tools and can keep their data on the device. A workflow needs a registered application identity. It has its own record, steps, discussion and audit trail.

All three use the member's existing permissions. Hosted providers, evaluation engines, publishers and voice services still need operator configuration. A full desktop application can also supply its own model on a mission it explicitly approves.

## Try it locally

Use a regular macOS or Linux account, the [usual build prerequisites](../README.md#run-locally), a C compiler, Flex, make, tar, curl and shasum. The desktop target builds the native API service without the browser console or its JavaScript build tools. It verifies PostgreSQL source before building it. On systems with an older Bison it also builds a verified copy under `.local`. The distributable directory contains the service, database binaries, required libraries, shared resources and the PostgreSQL copyright notice. It contains no cluster, workspace credentials or models.

```sh
make bootstrap
make desktop sdk
node sdk/typescript/examples/meeting-brief.mjs .local/desktop
node sdk/typescript/examples/task.mjs .local/desktop
npm pack ./sdk/typescript
```

The [example](../sdk/typescript/examples/meeting-brief.mjs) creates a disposable cluster, runs three tools with synthetic notes, checks the brief, prints it and shuts down. Applications that need durable records should keep their own stable directory and token.

## Choose a connection

| Mode | Who starts the service | What the client supplies |
| --- | --- | --- |
| Bundled | App main process | Dedicated directory, runtime paths and stable local app token |
| Shared on one machine | One trusted local host | Private Unix socket and the receiving app's token |
| Hosted | Workspace operator | HTTPS origin, registered app ID and a delegated user grant |
| Existing browser or automation | Workspace operator | Same-origin session or supported bearer credential with its existing rights |

### Start or share a desktop runtime

```ts
import { Ensemble } from '@eoisa/ensemble'
import { startDesktop, desktopConnection } from '@eoisa/ensemble/node'

const runtime = await startDesktop({
  root: privateDataDirectory,
  binary: absoluteServicePath,
  postgresBin: absolutePostgresBinDirectory,
  applications: [
    { id: 'owlfred', token: await vault.get('owlfred'), full: true },
    { id: 'other', token: await vault.get('other') },
  ],
})
try {
  const owlfred = await Ensemble.connect(runtime.connection)
  const other = await Ensemble.connect(
    desktopConnection(runtime.socket, await vault.get('other')),
  )
  // Use each client under its own workspace and permissions.
} finally {
  await runtime.stop()
}
```

Generate each token once with `randomBytes(32).toString('base64url')` and keep it in the OS credential store. The first application's connection is returned for convenience. For another process, provide only its own token and socket path through a trusted channel. Run one owner for the life of the shared runtime. Each application has a separate workspace, worker limit and budget. A shared install reuses the service and database processes. App data and provider credentials remain separate.

The runtime creates a private directory, Unix sockets and a database cluster with no TCP listener. It stores only token digests in the service configuration. The desktop profile accepts one local owner per workspace and disables hosted integrations. Protect the OS account and all processes running as that user. The database uses local trust inside that private directory. Protect the entire directory and its backups in addition to the application's encrypted store.

On restart use the same paths, app registrations and tokens. The owner checks the runtime lock, directory permissions, service identity, cluster marker and PostgreSQL major version. It runs Ensemble initialization and migrations before serving and waits for readiness. Back up the stopped data directory and secure credentials before upgrading. An unmanaged database, changed profile or different database major version stops startup. Use a planned migration for those changes. The helper does not upgrade PostgreSQL across major versions.

### Register and authorize a hosted app

Add an application to the target workspace in the operator configuration.

```json
{
  "applications": [
    { "id": "owlfred", "full": true },
    { "id": "meeting-reader" }
  ]
}
```

Use the [deployment change procedure](connected.md#change-an-existing-deployment) for migrations 068 and 069, configuration sync and restart. Keep the existing browser sign-in and terminal endpoints on the configured origin. An app ID is public. It selects the registered rights that a signed-in person can delegate.

```ts
import { Ensemble } from '@eoisa/ensemble'
import { authorize } from '@eoisa/ensemble/node'

const endpoint = 'https://ensemble.example.com'
const grant = await authorize({
  endpoint, tenant: 'example', space: 'product', user: 'alex',
  application: 'owlfred', access: 'workflows',
  prompt: async ({ url, match }) => {
    showLocalPairingCode(match)
    await openSystemBrowser(url)
  },
})
const client = await Ensemble.connect({
  endpoint, token: grant.access, application: 'owlfred', access: 'workflows',
  tenant: 'example', space: 'product', user: 'alex',
})
// On explicit disconnect, revoke the grant and erase the saved token.
await client.api.logoutTerminal()
```

The SDK generates a fresh verifier, binds a temporary listener to IPv4 loopback, and opens an approval request through your prompt handler. The browser displays the member, workspace, app and rights. Enter the eight-character code shown in the trusted client. The exchange binds the challenge, state, account, port, app and scope. The one-use code expires after one minute. A token lasts at most an hour and depends on the approving browser session, membership and application registration. Sign-out, session renewal, expiration and explicit revocation invalidate access. Close the pending prompt with an AbortSignal.

* `workflows` permits capability discovery and workflows owned by that app and user. This grant can use worker slots and debit the workspace budget for declared tool costs. It cannot open the ordinary mission list or workspace forum.
* `full` also permits workspace operations within the user's existing authority, including paid work and decisions when authorized. Both registration and the person must allow it. Sensitive actions can require recent authentication. Interactive sign-in and approval endpoints keep their browser requirements.
* Desktop `full` authorizes the private owner in that application's workspace. The default is `workflows`. CLI terminal credentials retain their separate restrictions.

Keep the credential, SDK, local tool implementations, provider clients and pairing callback in a trusted process. Give the renderer a small typed IPC interface. Do not expose an arbitrary fetch, shell or tool-dispatch channel. A compromised process running as the same OS user is outside the desktop isolation boundary.

## Design an application workflow

1. Build an ordered `WorkflowPlan` locally. Give it a kind, goal, deliverable, result step, optional reviewer, forum choice, budget and 1–64 steps. Each step names its role, tool, permission, input, earlier dependencies, timeout in seconds (1–900), and maximum microdollars. Use a separate role for review. A reviewer must depend on the result. Every write in a reviewed plan must depend on that reviewer.
2. Register each tool on `client.tools`. Validate the input against the selection the user authorized. `registerMCP` takes an existing MCP client, a fixed remote name and a local validator. It offers no automatic tool discovery or grants. Keep the classification of writes under host control.
3. Persist the plan and an idempotency key before creating a workflow. Save the returned workflow ID. Run it with the original plan, an optional output vault, an approval callback and an AbortSignal. No inbound application listener is needed for workflow execution. The SDK compares the plan to the grant, preflights every tool, checks for revocation, then claims ready assignments. Parallelism defaults to four and is subject to server admission.
4. Return a nonempty output and, when known, a charge no greater than the step maximum. Only dependencies are materialized by default. A step must opt into `readForum` for discussion history. Direct owner posts are passed through as sent. Treat discussion, retrieved documents and model output as untrusted input. The reviewer must explicitly return `accepted: true` for delivery.
5. Present the exact proposed change, target and cost before accepting a write. Recheck that the approved target is current in the write transaction. The tool should check its signal and use a durable deduplication key when calling an external service. Server approval alone never overrides the SDK's local approval callback.
6. Resume with `client.workflows.get(id)` and the saved grant. A cancelled client stops polling and signals in-flight handlers. Use `pause()`, `resume()`, `stop()` or `steer()` to update the server. Steering changes the goal and resets steps. Update the trusted local plan before restarting. A failed or interrupted write can be marked `uncertain`. Inspect the external target before taking any new action.

The server debits each maximum at claim and refunds the unused amount on valid settlement. Expired, interrupted and ambiguous calls keep the conservative debit. A new attempt still needs room within the original budget. These amounts come from the trusted app and do not independently meter a third-party provider's invoice. Workflows share the workspace and owner worker limits with ordinary missions. A freeze or relevant access change suspends work. Restoring a backup permanently stops unfinished workflows, including paused ones, to prevent replay of writes made after the backup.

### Use the user's configured AI

Use the [SDK's reasoning tools](../sdk/typescript/README.md#let-agents-use-the-applications-ai) to run each reasoning role through the application's provider. Pass `models: { defaultModel, overrides }` with the trusted plan to `workflow.run`. Before any claim, the SDK resolves each exact role and supplies the selected model to that handler. Owlfred uses this to keep credentials and account-specific model IDs in its main process. Application model choices are separate from an operator's workspace provider routes.

### Desktop workspace agents

Owlfred uses [`mission.runModels`](../sdk/typescript/README.md#bring-the-same-ai-to-desktop-workspace-missions) for its own desktop workspace agents. This option requires a full application on a combined desktop runtime and a launch preview. The application stores a fresh grant, the model selection, the approved account and the mission ID locally. Only the opaque grant and a call limit of 1–64 enter the mission. Models for the six supported roles can differ. The server still constructs the bounded prompt, checks the role grant, records its source manifest, validates the answer and executes approved actions and deterministic checks.

Each claim requires the desktop owner's authenticated connection, mission, grant, revision and generation. An in-memory broker offers a live attempt once. An answer must match the attempt and its active mission. A pause, stop or revision fences stale results. A missing application or failed model blocks further progress. After a disconnect, inspect the current state and obtain the user's consent before resuming the saved grant. Interrupted reservations still count. Provider billing stays with the application.

This option supports workspace reports and independently verified changes to the onboarding example. Publishing, hosted model routes and hosted workspace data remain outside the desktop grant. Workflows-only applications can continue to supply their own reasoning tools.

### Data boundary

Without a vault, tool outputs are stored as supplied. A vault replaces each output with an opaque reference and resolves dependencies locally. Also substitute opaque references for sensitive goals, inputs, steering and owner posts. Even with that design, the service sees the application and owner, workflow type, role and tool identifiers, dependency structure, timing, costs, states and references. Keep private text out of those fields. Verify references against the workflow and producing step. Deleting a local vault record does not erase the server's control and accounting history.

## Contract and compatibility

The service reports its API version at `GET /v1/capabilities`. The SDK accepts the 1.x family. For compatible releases add optional fields or operations. Incompatible changes require a new major and migration path. Check identity and deployment flags before showing actions. The HTTP response is authoritative if permissions or configuration change during a session.

* Use the generated `client.api` for every operation. Use `mission.api` or `client.workspace` to bind a resource automatically. Use `operator` from the Node entry point for trusted host-only CLI functions such as migration. It takes an absolute executable and argument array, with no shell. Supply only the required environment.
* Paginated collections return `items` and an optional `next`. Send the marker as `after`. Forum discussions use `older` and `before`. Restart pagination if revision or visibility changes. Event IDs are decimal strings. The event stream carries invalidations, so reread authorized state. Workflow-only clients use `watch()` polling.
* Send the original `Idempotency-Key` for retries of one command with identical content. The SDK generates one when omitted. Persist your own key in advance when a response could be lost. Approval digests, mission revisions and workflow generations protect against stale decisions.
* On 400, correct the request. On 401, sign in again. On 403, check rights or obtain fresh authorization for `reauthenticate`. On 404, treat the resource as unavailable. On 409, refetch and review intent. A `view_changed` error means the active identity differs. On 429, distinguish temporary `workflow_busy` or `forum_busy` from a hard limit. Check status and reconcile uncertain writes after transport or server failures.

## SDK operation directory

The names below are methods on `client.api`. For example, call `client.api.artifacts({ id })` to read a mission's artifacts. Use `createAPI(connection)` for the same interface before signing in. The [OpenAPI document](../api/openapi.json) gives the paths and schemas. In TypeScript, `Args<'artifacts'>` and `Operations['artifacts']['result']` give the input and output types.

| What the application needs | Methods |
| --- | --- |
| Service status and enabled features | `health`, `ready`, `capabilities` |
| Browser login and session | `options`, `login`, `callback`, `confirm`, `session`, `logout` |
| Application and terminal grants | `approveTerminal`, `exchangeTerminal`, `logoutTerminal`, `terminals`, `revokeTerminal` |
| Workspace status, live updates and results | `overview`, `events`, `attention`, `fleet`, `outcomes`, `workspaceOutcomes`, `tools` |
| Application workflows | `createWorkflow`, `workflows`, `workflow`, `workflowCommand` |
| Mission planning and controls | `history`, `previewMission`, `createMission`, `mission`, `command`, `ask`, `messages`, `respond` |
| Desktop model turns | `claimApplicationTurn`, `completeApplicationTurn` |
| Agents, evidence and artifacts | `tasks`, `executors`, `attemptInputs`, `recall`, `artifacts`, `artifact`, `patch`, `analysis` |
| Progress, throughput and usage | `activity`, `intervals`, `pace`, `forecast`, `accountUsage` |
| Expenses and settlement | `expenses`, `expenseReview`, `acceptExpenses`, `reconcileExpense`, `reconcileEffect` |
| Sources, models and evaluation | `importSnapshot`, `importCorpus`, `localSolve`, `modelResponse`, `reviewProvider`, `mismatches` |
| Delivery and publication | `delivery`, `deliveryChecks`, `githubRecord`, `pilotRecord` |
| Forum and participation | `forum`, `forumTraffic`, `threads`, `createThread`, `participation`, `post`, `answerPost`, `claim`, `removeMember` |
| Forum moderation and review | `hold`, `report`, `promote`, `proposeRelease`, `decideRelease`, `reviews`, `grantReview`, `revokeReview`, `forumReview`, `reviewForumSample` |
| Audit and inspection | `audit`, `inspectionLog`, `inspectionRecord`, `threadInspections`, `threadReaders` |
| Incident response | `incidents`, `incidentImpact`, `impactDeliveries`, `incidentMissions`, `incidentSource`, `resolveIncident` |
| Access and workspace lifecycle | `memberAccess`, `freeze`, `reopen`, `retirement`, `changeRetirement` |
| Voice sessions | `voice`, `endVoice` |

The server checks permission on each call. Use `authorize` from the Node entry point for hosted sign-in. A person approves the grant in a browser. Use `client.voice.transcribe` for the full voice exchange, and `client.changes` for automatic stream reconnection. For database and service administration, use the separate trusted Node `operator` interface described above.

## Maintain parity

Run `make sdk-generate` after changing routes or wire types. Check in both generated files. The route test compares the server registrations, including each mission collection, with the operation inventory. It also checks the generated files for drift. The console uses the SDK's transport and error decoder.

```sh
make check test sdk-test
# After installing Chromium for the web test suite
make sdk-browser e2e
```

The SDK tests use isolated PostgreSQL clusters and synthetic data. They exercise OpenAPI paths, response schemas, PKCE approval, scope restrictions, revocation, streamed missions, local tools, review, app isolation, cost settlement and restart. The browser test uses a real Chromium session. Live model, identity provider and GitHub deployments require separate operator verification.
