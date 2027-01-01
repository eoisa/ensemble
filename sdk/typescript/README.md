# @eoisa/ensemble

Use Ensemble from a browser, Node, or an Electron main process. The package has no runtime dependencies. The main entry point runs in the browser. The Node entry point adds browser pairing, a private desktop runtime, and a process interface for trusted operators.

This is a preview release built from the Ensemble repository. Build with Node 22.12 or newer and npm. From the repository root, run the following commands.

```sh
make sdk
npm pack ./sdk/typescript
# In the consuming project
npm install /path/to/eoisa-ensemble-0.3.0.tgz
```

The tarball includes TypeScript declarations, [a working desktop example](examples/meeting-brief.mjs) and the OpenAPI 3.1 contract at `@eoisa/ensemble/openapi.json`. The [application guide](https://github.com/eoisa/ensemble/blob/main/docs/applications.md) covers deployment and authorization.

## General-purpose tasks

Start with a natural-language instruction. The SDK infers the output when `output` is omitted and offers no source access unless the application supplies it. A host can opt into a clarification by listing permitted suggestions in `canAskFor`. For example, `canAskFor: ['repository', 'notes']` lets the planner ask the user to select a project or meeting. A suggestion grants no access. Show `proposal.strategy.question` to the user and create a fresh plan from their response. An unanswered question cannot run.

For a simple interface, the user can choose to request a draft and review up front. `simpleTask(proposal)` checks that the result is an answer or email, the application offered no sources, there are no specialists, and the workspace price is zero. This uses at most three model calls including planning. Only accept that scope in the approval callback if the user requested it. Otherwise show the plan before starting.

The [runnable task example](examples/task.mjs) uses a synthetic provider, checks the reviewer's override and declines a send. Run it against a runtime built from this version of Ensemble.

```ts
import { memoryTaskVault, taskEstimate } from '@eoisa/ensemble'

// One vault per task. Use encrypted persistence to support reopening later.
const session = { vault: memoryTaskVault(), signal: controller.signal }
if (!client.tasks.supported) throw new Error('Connect a registered application to a task-capable runtime')
const proposal = await client.tasks.plan({
  id: crypto.randomUUID(),
  instruction: 'Draft a note about the revised deadline.',
  output: 'auto',
  sources: [{ id: 'notes', description: 'Project notes' }],
  models: { defaultModel, overrides: { 'Independent-reviewer': reviewerModel } },
  price: 0,
}, { ...session, invoke })
const result = await client.tasks.run(proposal, {
  ...session, invoke,
  readers: { notes: (query, signal) => searchApprovedNotes(query, signal) },
  approve: plan => showPlan(plan.strategy, taskEstimate(plan)),
  onChange: showProgress,
})
```

The host supplies `invoke({role, model, system, input, maxTokens, signal})` and returns the model's text. Planning costs one coordinator call and receives the instruction, desired output and descriptions of up to eight read grants. The user can choose `auto`, `answer`, `email` or `change`. The strategy can select only offered readers. Treat its queries as untrusted and constrain each reader to the selected resources. Require separate consent before sending a query outside the host.

The run asks for approval before opening sources. Each reader returns `TaskEvidence[]` with a title, plain text and optional HTTPS link. Only the repository reader can mark an item with a file path. Up to four specialists work independently. The lead or builder drafts the result. A separate reviewer sees the instruction, evidence and draft. A rejection raises `TaskReviewError` and prevents actions. `price` is the allowance in microdollars per invocation. Zero records no workspace charge and the configured provider can still bill the application.

The service links the planning, execution and action workflows to the same owner, application, task ID and parent result. It stores opaque references, step names, timing, approvals and costs. The application retains the request, proposal, reviewed result and vault. Return a fresh random UUID from each vault save. Use `tasks.all()` for the phase list, `tasks.history(request.id)` to select one task, `tasks.get(workflowId)` for workflow controls and `tasks.result(proposal, workflowId, session)` for recovery. Task goals are immutable. Revisions require a new UUID and plan. Existing workflows and workspace missions keep their original interfaces.

### Effects and connectors

```ts
import { checkTaskEmail, sendTaskEmail } from '@eoisa/ensemble/node'

if (result.draft.kind === 'email') {
  const id = crypto.randomUUID()
  const payload = checkTaskEmail({ to: userSelectedRecipients, subject: result.draft.subject, text: result.draft.text })
  await client.tasks.perform(result, {
    ...session, id, action: 'email.send', payload,
    approve: message => confirmExactMessage(message, mailer.provider),
    execute: (message, signal) => sendTaskEmail(message, id, mailer, { signal }),
  })
}
```

Use the Node entry point only in a trusted process. Its low-level adapters perform the requested operation directly. Bind them to `tasks.perform` and show the actual destination and content. Register host-specific writes with a `custom.` action name. The host chooses the action, credentials, recipient and exact JSON payload. The SDK clones the payload before approval. The service records one dispatch per reviewed result for a send, local branch, pull request or named custom write. Exports and tests may be repeated with fresh approval. An identical operation ID and payload can recover a saved receipt. A competing operation can receive `task_dispatched`. Reconcile lost receipts at the destination before starting any replacement task.

| Purpose | Host API |
| --- | --- |
| Answers | `taskAnswerText` includes the cited source titles and URLs when copying an answer outside the task UI. |
| Attachments | `taskFileTypes`, `inspectTaskFiles` and `readTaskFiles` pin up to four selected text files by metadata, then read at most 32 KiB after approval. Keep the selection and paths private. |
| Export | `exportTaskFile` atomically creates a new file at an approved destination. It refuses to overwrite an existing entry and requires a filesystem with hard links. |
| Repository | `inspectTaskRepository`, `checkTaskRepository`, `readTaskRepository` read a user-selected local Git checkout at a pinned commit. |
| Patch | `applyTaskEdits` validates exact replacements and new files. `prepareTaskPatch` computes the Git diff in a private index. |
| Verification | `withTaskWorktree` materializes eligible committed text in a temporary directory. `testTaskPatch` runs an approved `taskTestProfiles` preset in the OS sandbox. |
| Delivery | `createTaskBranch` creates a new local ref without switching checkouts. `readTaskIssue` and `openTaskPullRequest` use the GitHub REST API. Publication requires a matching GitHub origin and branch head. |
| Research | `searchTaskWeb` sends the exact approved query to Wikipedia or Brave Search. Results are snippets. The connector never follows the links. |
| Email | `checkTaskEmail` validates plain addresses and content. `sendTaskEmail` accepts Apple Mail or a Resend sender and token. |

Repository input is limited to regular UTF-8 files up to 1 MiB. The reader searches at most 6,500 candidate files and 20 MiB and selects up to 12 passages. Secret patterns, links, submodules, binaries, uncommitted changes and installed Node dependencies are excluded. Pattern checks cannot identify every secret. Choose trusted repositories suitable for the model provider.

A sandboxed test uses an offline, disposable tree and a 60-second deadline. macOS requires sandbox-exec. Linux requires usable Bubblewrap with user namespaces. Missing dependencies or sandbox permissions can prevent a test from running. There is no unsandboxed fallback. Use `taskTestAvailable(profile)` before offering Node, npm, Python or Go. For a Go distribution outside standard locations, the trusted host may set `GOROOT` to a dedicated SDK installation. Go tests have read access to that directory. Never accept a tool location from a model or repository.

## Use an existing workspace

```ts
import { Ensemble } from '@eoisa/ensemble'

const client = await Ensemble.connect({
  endpoint: 'https://ensemble.example.com',
  token: () => loadCredentialFromSecureStorage(),
})
const mission = await client.missions.create(
  { goal: 'Make onboarding better.', mode: 'local', forum: true },
  { idempotencyKey: crypto.randomUUID() },
)
for await (const update of mission.watch({ signal: AbortSignal.timeout(60000) })) {
  console.log(update.mission.state, update.counts.accepted)
}
const result = await mission.result()
console.log(result.mission.result)
```

Use a token authorized for ordinary missions. The local example uses the scripted team. For same-origin browser use, omit `token` to send the browser session. Keep application credentials out of web views. Supply expected `application`, `access`, `tenant`, `space` or `user` fields to reject a mismatched grant on connection. The client reads capabilities and pins the tenant, workspace, user and role. `client.identity` describes this connection. The server evaluates authorization again for every operation.

The scripted team understands a source inventory, a comparison of measured rates, and onboarding in the example project. Use application workflows for your own tools and goals. In an interactive client, display the states from `watch()` so a person can answer a blocked mission or make a decision. A blocked or paused mission can continue, so `result()` waits for a terminal state. Pass an abort signal to stop waiting without stopping the mission.

## Find a capability

| Entry point | Operations |
| --- | --- |
| `client.missions` | Preview, create, search, iterate history, get a handle |
| `mission` | Detail, watch, result, pause, resume, stop, ask, steer, clarify, request budget or workers |
| `mission.runModels` | Respond to approved desktop role prompts using the application's model client |
| `mission.agents`, `mission.artifacts`, `mission.decisions` | List tasks, read results and respond to a decision with its original digest |
| `mission.forum`, `client.forum` | Follow mission discussions, read prior posts, open threads and post |
| `mission.costs()`, `mission.audit()` | Expenses and authorized audit records |
| `client.changes()` | Reconnecting workspace event stream with decimal cursor IDs |
| `client.workflows`, `client.tools` | Define application missions and register local or MCP tools |
| `client.voice.transcribe()` | Turn supplied 16 kHz mono PCM frames into a draft using WebRTC |
| `client.workspace`, `mission.api`, `client.incidents.get(id)` | All generated operations for that resource, with its ID bound |
| `client.api` | Every HTTP operation including evaluation, delivery, publication, policy, safety, inspection and recovery controls available over HTTP |
| `createAPI(connection)` | Low-level client for sign-in and other requests before the handshake |
| `@eoisa/ensemble/node` | `authorize`, `startDesktop`, `desktopConnection`, `operator` |

```ts
const info = await client.api.overview()
const forecast = await mission.api.forecast()
const activity = await mission.api.activity({ query: { trace: 'seconds' } })
for await (const artifact of mission.artifacts.all()) {
  const full = await mission.artifacts.get(artifact.id)
  console.log(full.title)
}
```

All generated methods accept one options object with path fields, `query`, `body` and request options as appropriate. Import `operations` for the runtime operation map, `Args<'createMission'>` for parameters and `Operations['createMission']['result']` for the result. `createAPI().callback` constructs a browser navigation URL. The `events` method returns a streaming Response. The corpus and delivery import methods take NDJSON.

## Run app-defined work

Build an ordered `WorkflowPlan` locally. Provide a trusted parser for each tool, a timeout and maximum cost per step, and explicit dependencies for the result and reviewer. A write also requires a local approval callback. See the [complete example](examples/meeting-brief.mjs) for an opaque reference vault. From the repository root, exercise it with synthetic data.

```sh
make bootstrap desktop sdk
node sdk/typescript/examples/meeting-brief.mjs .local/desktop
```

`workflow.run({plan, vault, approve, signal, onChange})` executes ready steps on this client. `watch()` only observes. The vault covers tool outputs. Use opaque IDs for the goal, step inputs, discussion and steering when those values must remain private. A vaulted result is a reference. Resolve it through the same local vault after checking for delivery.

```ts
const removeGrant = client.tools.registerMCP(mcpClient, {
  name: 'calendar.lookup',
  remoteName: 'get_event',
  permission: 'calendar.read',
  parse(id) {
    if (!selectedEventIds.has(id)) throw new Error('Unapproved event')
    return { id }
  },
})
// After the assignment
removeGrant()
```

The app chooses the MCP client and remote name. Only registered tools are dispatched. Enforce the local data selection and check the supplied signal before any effect. Send an explicit pause or stop command to change durable state. An AbortSignal alone cancels this client.

## Let agents use the application's AI

Register each model-backed tool with `registerReasoner`. Pass the current user's model to `run` and supply only the roles that should differ. Override keys match `WorkflowStep.role` exactly, including case. The host still owns its provider connection, account, redaction and credentials.

```ts
client.tools.registerReasoner({
  name: 'reports.analyze',
  permission: 'reports.analyze',
  parse: validateLocalSelection,
  async execute(selection, { model, step, signal }) {
    const output = await host.analyze({ selection, role: step.role, model, signal })
    return { output }
  },
})
await workflow.run({
  plan, vault, signal,
  models: {
    defaultModel: settings.model,
    overrides: settings.reviewModel ? { reviewer: settings.reviewModel } : {},
  },
})
```

Omit unset overrides. The SDK resolves every reasoning step before claiming work. A missing default or invalid selection fails preflight. The approved local plan fixes the role, and the resolved model stays fixed for that run. Preserve these settings alongside a saved plan when resuming. `modelForRole(models, role)` gives the same selection for a prelaunch preview. Model IDs stay local unless the host explicitly includes them in data it sends. Keep writes in separate approval-gated tools. Account for each invocation in its step maximum and return `charge: 0` for skipped work.

## Bring the same AI to desktop workspace missions

This is an opt-in feature for full desktop applications that advertise `client.identity.applicationModels`. Hosted workspaces keep their operator routes. A desktop app can supply models for `lead`, `coordinator`, `analyst`, `researcher`, `reviewer` and, on a verified change, `builder`. The checker runs independently. The following example assumes a connected desktop client and your usual model client.

```ts
const applicationModel = { grant: crypto.randomUUID(), maxCalls: 12 }
const draft = {
  mode: 'connected', deliverable: 'report', applicationModel,
  goal: 'Inspect the invitation flow and cite the source.',
  snapshot: 'studio-demo',
}
const preview = await client.missions.preview(draft)
const models = { defaultModel: settings.model, overrides: { reviewer: 'my-review-model' } }
if (await host.confirm({ preview, models, maxCalls: applicationModel.maxCalls })) {
  const mission = await client.missions.create({ ...draft, previewId: preview.id })
  await host.saveGrant(mission.id, { applicationModel, models })
  const state = await mission.runModels({
    authorization: applicationModel, models, signal,
    invoke: ({ model, system, input, maxTokens, signal }) =>
      host.completeText({ model, system, input, maxTokens, signal }),
  })
  console.log(state)
}
```

Keep the grant, approved model IDs, provider identity and mission ID together in protected local storage. Generate a fresh grant for each mission. Accept 1–64 calls. The service counts reserved attempts across pauses, retries and revisions. The host pays the provider directly and the service records these turns as unpriced. Tell the user what data leaves the workspace. Return one text response to the supplied system and user prompts with no provider-side tools. Ensemble validates each proposed action.

The runner stops when the state leaves `running`, the revision or generation changes, or the signal is aborted. Use `mission.pause()` for a durable pause. To resume, check the original account and authorization locally, resume through the normal controls, and pass the new `revision` and `generation` from `mission.detail()` to `runModels`. A dropped claim is never offered again. A new attempt consumes another call.

## Failure handling

Money is in integer microdollars. Pass an explicit `idempotencyKey` and retain it before submitting a command that might need a retry. Retry only the same request under the same identity. After a conflict, refresh and recheck the user's intent. `EnsembleError` exposes `status`, optional `code`, `retryAfter` and `idempotencyKey`. Transport failures and aborts propagate separately. Commands never automatically retry a write with unknown outcome.
