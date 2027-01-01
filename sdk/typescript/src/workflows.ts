import type { Workflow, WorkflowCommand, WorkflowPlan, WorkflowStep } from './generated.js'
import { EnsembleError, type API, type RequestOptions } from './transport.js'
import { delay } from './events.js'
import { paginate } from './resources.js'

export interface ToolContext {
  workflow: string
  generation: number
  step: Readonly<WorkflowStep>
  goal: string
  dependencies: Readonly<Record<string, string>>
  discussion: ReadonlyArray<{ author: string; text: string }>
  signal: AbortSignal
}
export interface ToolResult {
  output: string
  /** Microdollars used, defaults to the full reserved amount. */
  charge?: number
  /** The review step must explicitly accept the result. */
  accepted?: boolean
}
export interface Tool<T> {
  name: string
  permission: string
  write?: boolean
  parse: (input: string) => T
  execute: (input: T, context: ToolContext) => Promise<ToolResult>
}
export interface MCPClient {
  callTool(
    request: { name: string; arguments: Record<string, unknown> },
    schema?: undefined,
    options?: { signal: AbortSignal },
  ): Promise<{ content: unknown; isError?: boolean }>
}
export class Tools {
  readonly #tools = new Map<string, Tool<unknown>>()
  register<T>(definition: Tool<T>) {
    if (this.#tools.has(definition.name)) throw new Error('Duplicate tool registration')
    const registered = Object.freeze({ ...definition }) as Tool<unknown>
    this.#tools.set(registered.name, registered)
    return () => {
      if (this.#tools.get(registered.name) === registered) this.#tools.delete(registered.name)
    }
  }
  /** Only explicitly imported tools are visible. A model cannot choose the
   * server, grant, write classification or argument validator. */
  registerMCP(
    client: MCPClient,
    definition: Omit<Tool<Record<string, unknown>>, 'execute'> & { remoteName: string },
  ) {
    const { remoteName, ...tool } = definition
    return this.register({
      ...tool,
      async execute(input, { signal }) {
        const result = await client.callTool({ name: remoteName, arguments: input }, undefined, { signal })
        if (result.isError) throw new Error('MCP tool failed')
        return { output: JSON.stringify(result.content) }
      },
    })
  }
  resolve(step: WorkflowStep) {
    const tool = this.#tools.get(step.tool)
    if (!tool || step.permission !== tool.permission || !!step.write !== !!tool.write) {
      throw new Error('Tool is outside the local grant: ' + step.tool)
    }
    const input = tool.parse(step.input)
    return (ctx: ToolContext) => {
      if (this.#tools.get(step.tool) !== tool) throw new Error('Tool grant was revoked')
      ctx.signal.throwIfAborted()
      return tool.execute(input, ctx)
    }
  }
}
export interface RunOptions {
  /** A trusted local plan. Never derive this from an unverified server response. */
  plan: WorkflowPlan
  signal?: AbortSignal
  concurrency?: number
  pollMs?: number
  onChange?: (state: Workflow) => void
  /** Required even when the server already holds a write approval. */
  approve?: (context: ToolContext) => Promise<boolean>
  /** Optional local vault. Only references will be submitted as tool outputs. */
  vault?: {
    save: (step: string, text: string) => Promise<string>
    load: (step: string, reference: string) => Promise<string>
  }
}
function canonical(plan: WorkflowPlan) {
  return JSON.stringify([
    plan.kind,
    plan.goal,
    plan.deliverable,
    plan.result,
    plan.reviewer ?? '',
    !!plan.forum,
    plan.budget,
    plan.steps?.map((s) => [
      s.id,
      s.role,
      s.tool,
      s.permission,
      s.input,
      s.depends ?? [],
      !!s.write,
      !!s.readForum,
      s.maximum,
      s.timeout,
    ]),
  ])
}

export class Workflows {
  constructor(
    private api: API,
    private tools: Tools,
  ) {}
  list = (after?: string, options?: RequestOptions) => this.api.workflows({ ...options, query: { after } })
  all = (options?: RequestOptions) => paginate((after) => this.list(after, options))
  get = (id: string) => new WorkflowHandle(this.api, this.tools, id)
  async create(plan: WorkflowPlan, options?: RequestOptions) {
    const r = await this.api.createWorkflow({ ...options, body: plan })
    return this.get(r.id)
  }
}

export class WorkflowHandle {
  constructor(
    private api: API,
    private tools: Tools,
    readonly id: string,
  ) {}
  detail = (options?: RequestOptions) => this.api.workflow({ ...options, id: this.id })
  async command(
    body: Omit<WorkflowCommand, 'generation'> & { generation?: number },
    options?: RequestOptions,
  ) {
    const generation = body.generation ?? (await this.detail({ signal: options?.signal })).generation
    return this.api.workflowCommand({ ...options, id: this.id, body: { ...body, generation } })
  }
  pause = (options?: RequestOptions) => this.command({ action: 'pause' }, options)
  resume = (options?: RequestOptions) => this.command({ action: 'resume' }, options)
  stop = (options?: RequestOptions) => this.command({ action: 'stop' }, options)
  steer = (text: string, options?: RequestOptions) => this.command({ action: 'steer', text }, options)
  post = (text: string, options?: RequestOptions) => this.command({ action: 'post', text }, options)
  decide = (step: string, accept: boolean, options?: RequestOptions) =>
    this.command({ action: accept ? 'approve' : 'deny', step }, options)
  async *watch({ signal, pollMs = 1000 }: { signal?: AbortSignal; pollMs?: number } = {}) {
    let last = ''
    for (;;) {
      const state = await this.detail({ signal })
      if (last !== state.updated) {
        last = state.updated
        yield state
      }
      if (state.state !== 'running') return
      await delay(Math.max(100, pollMs), signal)
    }
  }
  async result(options?: { signal?: AbortSignal; pollMs?: number }) {
    for await (const state of this.watch(options)) {
      if (state.state === 'delivered') return state.tasks?.find((t) => t.id === state.plan.result)?.output
      if (state.state !== 'running') throw new Error('Workflow ' + state.state)
    }
    throw new Error('No workflow result')
  }

  private async context(
    state: Workflow,
    step: WorkflowStep,
    options: RunOptions,
    signal: AbortSignal,
  ): Promise<ToolContext> {
    const load = async (id: string, ref: string) => (options.vault ? options.vault.load(id, ref) : ref)
    const dependencies: Record<string, string> = Object.create(null)
    for (const id of step.depends ?? []) {
      const task = state.tasks?.find((t) => t.id === id)
      if (!task?.output || task.state !== 'done') throw new Error('Missing dependency')
      dependencies[id] = await load(id, task.output)
    }
    const discussion = await Promise.all(
      (step.readForum ? (state.posts ?? []) : []).map(async (p) => ({
        author: p.author,
        text: p.author === 'owner' ? p.text : await load(p.author, p.text),
      })),
    )
    return {
      workflow: this.id,
      generation: state.generation,
      step,
      goal: state.plan.goal,
      dependencies,
      discussion,
      signal,
    }
  }
  private async dispatch(
    state: Workflow,
    step: WorkflowStep,
    invoke: ReturnType<Tools['resolve']>,
    options: RunOptions,
    signal: AbortSignal,
  ) {
    const ctx = await this.context(state, step, options, signal)
    const generation = state.generation
    const send = (cmd: Omit<WorkflowCommand, 'generation' | 'step'>, s: AbortSignal = signal) =>
      this.command({ ...cmd, step: step.id, generation }, { signal: s })
    if (step.write) {
      if (!options.approve) throw new Error('A local approval handler is required for writes')
      const approved = await options.approve({ ...structuredClone({ ...ctx, signal: undefined }), signal })
      signal.throwIfAborted()
      if (state.tasks?.find((t) => t.id === step.id)?.state === 'approval') {
        await send({ action: approved ? 'approve' : 'deny' })
      } else if (!approved) {
        await this.command({ action: 'stop', generation }, { signal })
      }
      if (!approved) return
    }
    const lease = crypto.randomUUID()
    let active: AbortSignal
    for (;;) {
      // A full worker pool can recover while an owner budget denial must
      // return to the application. No tool has run before a successful claim.
      active = AbortSignal.any([signal, AbortSignal.timeout(step.timeout * 1000)])
      try {
        await send({ action: 'claim', lease }, active)
        break
      } catch (e) {
        if (e instanceof EnsembleError && e.status === 409) return
        if (!(e instanceof EnsembleError && e.code === 'workflow_busy')) throw e
        await delay(1000, signal)
      }
    }
    try {
      active.throwIfAborted()
      const result = await invoke({ ...ctx, step: structuredClone(step), signal: active })
      active.throwIfAborted()
      const charge = result.charge ?? step.maximum
      if (!Number.isSafeInteger(charge) || charge < 0 || charge > step.maximum || !result.output)
        throw new Error('Invalid tool result')
      const text = options.vault ? await options.vault.save(step.id, result.output) : result.output
      active.throwIfAborted()
      await send({ action: 'complete', lease, text, charge, accepted: result.accepted === true }, active)
    } catch (error) {
      // A stale generation cannot settle. Never replay a tool when a
      // response was lost, even if it appeared to be read-only.
      if (!signal.aborted) await send({ action: 'fail', lease }, AbortSignal.timeout(5000)).catch(() => {})
      throw error
    }
  }

  /** Pull only ready assignments from this one workflow. No local listener
   * or network callback is exposed to Ensemble or to a model. */
  async run(options: RunOptions): Promise<Workflow> {
    const { concurrency = 4, pollMs = 750 } = options
    if (!Number.isFinite(pollMs) || pollMs <= 0) throw new RangeError('Invalid poll interval')
    if (!Number.isInteger(concurrency) || concurrency < 1 || concurrency > 32)
      throw new RangeError('Invalid concurrency')
    const expected = canonical(options.plan)
    if (!options.plan.steps?.length) throw new Error('A local plan is required')
    // Reject an incomplete grant before a preceding tool can spend money.
    const grants = new Map<string, { step: WorkflowStep; invoke: ReturnType<Tools['resolve']> }>()
    for (const step of structuredClone(options.plan.steps)) {
      if (step.write && !options.approve) throw new Error('A local approval handler is required for writes')
      if (grants.has(step.id)) throw new Error('Duplicate workflow step')
      grants.set(step.id, { step, invoke: this.tools.resolve(step) })
    }
    const controller = new AbortController()
    const signal = options.signal ? AbortSignal.any([controller.signal, options.signal]) : controller.signal
    const jobs = new Map<string, Promise<void>>()
    let last = '',
      failure: unknown
    const changed = () => {
      if (failure) throw failure
    }
    try {
      for (;;) {
        signal.throwIfAborted()
        changed()
        const state = await this.detail({ signal })
        changed()
        if (state.id !== this.id || canonical(state.plan) !== expected)
          throw new Error('The active plan differs from the local grant')
        if (state.state !== 'running') {
          options.onChange?.(structuredClone(state))
          return state
        }
        if (last !== state.updated) {
          last = state.updated
          options.onChange?.(structuredClone(state))
        }
        for (const task of state.tasks ?? []) {
          if (task.state === 'leased' && task.deadline && Date.parse(task.deadline) <= Date.now()) {
            await this.command(
              { action: 'expire', step: task.id, generation: state.generation },
              { signal },
            ).catch((e) => {
              if (!(e instanceof EnsembleError && e.status === 409)) throw e
            })
            continue
          }
          if (
            jobs.size >= concurrency ||
            jobs.has(task.id) ||
            (task.state !== 'ready' && !(task.state === 'approval' && options.approve))
          )
            continue
          const grant = grants.get(task.id)
          if (!grant) throw new Error('Missing workflow step')
          const job = this.dispatch(state, grant.step, grant.invoke, options, signal)
            .catch((e) => {
              failure ??= e || new Error('Tool failed')
            })
            .finally(() => jobs.delete(task.id))
          jobs.set(task.id, job)
        }
        const tick = new AbortController()
        try {
          await Promise.race([
            ...jobs.values(),
            delay(Math.max(100, pollMs), AbortSignal.any([signal, tick.signal])),
          ])
        } finally {
          tick.abort()
        }
      }
    } finally {
      controller.abort()
    }
  }
}
