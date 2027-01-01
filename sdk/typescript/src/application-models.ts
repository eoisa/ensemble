import type { ApplicationModel } from './generated.js'
import type { MissionHandle } from './index.js'
import { delay } from './events.js'
import { modelForRole, type ModelRouting } from './workflows.js'
import { EnsembleError } from './transport.js'

export const applicationRoles = Object.freeze([
  'lead',
  'coordinator',
  'researcher',
  'analyst',
  'builder',
  'reviewer',
] as const)
export type ApplicationRole = (typeof applicationRoles)[number]
export interface ApplicationContext {
  readonly role: ApplicationRole
  readonly model: string
  readonly system: string
  readonly input: string
  readonly maxTokens: number
  readonly signal: AbortSignal
}
export interface ApplicationModelOptions {
  /** Retain the approved authorization locally. Never accept one from an unsolicited job. */
  authorization: Readonly<ApplicationModel>
  models: ModelRouting
  /** New missions start at revision 1, generation 1. Pin both again after a resume or revision. */
  revision?: number
  generation?: number
  signal?: AbortSignal
  invoke: (context: ApplicationContext) => Promise<string>
}

/** Drive the built-in desktop agents using an application-owned model.
 * The application supplies only text. The existing worker validates proposed
 * actions and retains responsibility for all tools, approvals and checks. */
export async function runApplicationModels(mission: MissionHandle, options: ApplicationModelOptions) {
  const identity = mission.client.identity
  if (!identity.applicationModels || !identity.desktop || identity.access !== 'full') {
    throw new Error('Application models require a full desktop connection')
  }
  const {
    authorization: { grant, maxCalls },
    revision = 1,
    generation = 1,
    invoke,
  } = options
  if (
    !grant ||
    !Number.isSafeInteger(maxCalls) ||
    maxCalls < 1 ||
    maxCalls > 64 ||
    typeof invoke !== 'function'
  )
    throw new TypeError('Invalid application model authorization')
  const routes = new Map<string, string>(
    applicationRoles.map((role) => [role, modelForRole(options.models, role)]),
  )
  const stop = new AbortController()
  const signal = options.signal ? AbortSignal.any([options.signal, stop.signal]) : stop.signal
  const request = () => AbortSignal.any([signal, AbortSignal.timeout(10000)])
  const seen = new Set<string>()
  const serve = async (turn: string, context: ApplicationContext) => {
    let text = ''
    try {
      const output = await invoke(context)
      if (
        !context.signal.aborted &&
        typeof output === 'string' &&
        output.trim() &&
        new TextEncoder().encode(output).length <= 128 * 1024
      )
        text = output
    } catch {
      // Provider exceptions can contain credentials. Only the failure flag
      // may leave the application, never the message or stack.
    }
    if (signal.aborted) return
    try {
      await mission.api.completeApplicationTurn({
        body: text ? { grant, turn, text } : { grant, turn, failed: true },
        signal: request(),
      })
    } catch (e) {
      // A pause or stop can win a race with the reply. The next poll
      // returns its state without reissuing this attempt.
      if (!(e instanceof EnsembleError && e.status === 409)) throw e
    }
  }
  try {
    for (;;) {
      signal.throwIfAborted()
      const poll = await mission.api.claimApplicationTurn({
        body: { grant, revision, generation },
        signal: request(),
      })
      signal.throwIfAborted()
      if (poll.state !== 'running') return poll.state
      if (poll.revision !== revision || poll.generation !== generation) return 'changed'
      const turn = poll.turn
      if (!turn) {
        await delay(350, signal)
        continue
      }
      const model = routes.get(turn.role)
      if (
        !model ||
        !turn.id ||
        seen.has(turn.id) ||
        seen.size >= maxCalls ||
        turn.maxTokens !== 4096 ||
        !turn.system ||
        !turn.input ||
        turn.system.length + turn.input.length > 65536
      ) {
        throw new Error('Unexpected application model turn')
      }
      seen.add(turn.id)
      const { id, system, input, maxTokens } = turn
      void serve(id, {
        role: turn.role as ApplicationRole,
        model,
        system,
        input,
        maxTokens,
        signal: AbortSignal.any([signal, AbortSignal.timeout(150000)]),
      }).catch((err) => stop.abort(err))
    }
  } finally {
    stop.abort()
    // A provider that ignores cancellation cannot submit a late reply.
  }
}
