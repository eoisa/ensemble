# @eoisa/ensemble

Use Ensemble from a browser, Node, or an Electron main process. The package has no runtime dependencies. The main entry point runs in the browser. The Node entry point adds browser pairing, a private desktop runtime, and a process interface for trusted operators.

This is a preview release built from the Ensemble repository. Build with Node 22.12 or newer and npm. From the repository root, run the following commands.

```sh
make sdk
npm pack ./sdk/typescript
# In the consuming project
npm install /path/to/eoisa-ensemble-0.1.0.tgz
```

The tarball includes TypeScript declarations, [a working desktop example](examples/meeting-brief.mjs) and the OpenAPI 3.1 contract at `@eoisa/ensemble/openapi.json`. The [application guide](https://github.com/eoisa/ensemble/blob/main/docs/applications.md) covers deployment and authorization.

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

## Failure handling

Money is in integer microdollars. Pass an explicit `idempotencyKey` and retain it before submitting a command that might need a retry. Retry only the same request under the same identity. After a conflict, refresh and recheck the user's intent. `EnsembleError` exposes `status`, optional `code`, `retryAfter` and `idempotencyKey`. Transport failures and aborts propagate separately. Commands never automatically retry a write with unknown outcome.
