import { operations, type Operations } from './generated.js'
import type { API, Args, Operation } from './transport.js'

// Paths determine the operations on each resource. This keeps additions to
// the generated API discoverable without a second, hand-maintained list.
const bases = {
  workspace: ['/v1/workspaces/{space}', 'space'],
  mission: ['/v1/missions/{id}', 'id'],
  incident: ['/v1/incidents/{id}', 'id'],
  thread: ['/v1/threads/{id}', 'id'],
  post: ['/v1/posts/{id}', 'id'],
} as const
type Resource = keyof typeof bases
type Routes<R extends Resource> = {
  [K in Operation]: (typeof operations)[K][1] extends `${(typeof bases)[R][0]}${string}` ? K : never
}[Operation]
type Params<R extends Resource, K extends Operation> = Omit<Args<K>, (typeof bases)[R][1]>
export type ResourceAPI<R extends Resource> = {
  [K in Routes<R>]: (
    ...args: {} extends Params<R, K> ? [options?: Params<R, K>] : [options: Params<R, K>]
  ) => Promise<Operations[K]['result']>
}
export function resource<R extends Resource>(api: API, kind: R, value: string): ResourceAPI<R> {
  const [base, key] = bases[kind]
  const methods: Record<string, (args: object) => Promise<unknown>> = Object.create(null)
  for (const name of Object.keys(operations) as Operation[]) {
    if (!operations[name][1].startsWith(base)) continue
    methods[name] = (args = {}) =>
      (api[name] as (input: object) => Promise<unknown>)({ ...args, [key]: value })
  }
  return Object.freeze(methods) as ResourceAPI<R>
}

export async function* paginate<T>(
  fetchPage: (after?: string) => Promise<{ items: T[] | null; next?: string }>,
  after?: string,
): AsyncGenerator<T> {
  const seen = new Set<string>()
  for (;;) {
    if (after && seen.has(after)) throw new Error('Repeated page cursor')
    if (after) seen.add(after)
    const page = await fetchPage(after)
    yield* page.items ?? []
    after = page.next
    if (!after) return
  }
}
