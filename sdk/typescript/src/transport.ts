import { operations, type Operations } from './generated.js'

export class EnsembleError extends Error {
  constructor(
    readonly status: number,
    message: string,
    readonly code?: string,
    readonly retryAfter?: string,
    readonly idempotencyKey?: string,
  ) {
    super(message)
    this.name = 'EnsembleError'
  }
}

export interface Connection {
  endpoint: string
  /** Omit for browser cookies on the current origin. */
  token?: string | (() => string | Promise<string>)
  fetch?: typeof fetch
  view?: string
}
export interface RequestOptions {
  signal?: AbortSignal
  idempotencyKey?: string
  view?: string
  device?: string
  delivery?: string
  inspectionPurpose?: string
  lastEventId?: string
}
export type Operation = keyof Operations
export type Args<K extends Operation> = Operations[K]['args'] & RequestOptions
export type API = {
  [K in Operation]: (
    ...args: {} extends Args<K> ? [options?: Args<K>] : [options: Args<K>]
  ) => Promise<Operations[K]['result']>
}

export function endpoint(value: string) {
  const url = new URL(value)
  if (
    url.origin !== value.replace(/\/$/, '') ||
    url.username ||
    url.password ||
    (url.protocol !== 'https:' && !(url.protocol === 'http:' && url.hostname === '127.0.0.1'))
  ) {
    throw new TypeError('Use an HTTPS origin or http://127.0.0.1 with the local port')
  }
  return url.origin
}

export async function decode<T>(response: Response, key?: string): Promise<T> {
  if (response.status === 204) return undefined as T
  if (!response.ok) {
    const data = await response.json().catch(() => null)
    throw new EnsembleError(
      response.status,
      data?.error ?? 'Ensemble request failed',
      data?.code,
      response.headers.get('Retry-After') ?? undefined,
      key,
    )
  }
  return (await response.json()) as T
}

// Also used by the console for incremental adoption by existing screens.
export function transport(connection: Connection) {
  const origin = endpoint(connection.endpoint)
  const { token, fetch: send = globalThis.fetch } = connection
  return async (path: string, init: RequestInit = {}) => {
    const url = new URL(path, origin)
    if (url.origin !== origin || !path.startsWith('/') || path.startsWith('//'))
      throw new Error('Invalid API path')
    const headers = new Headers(init.headers)
    if (token !== undefined) {
      const value = typeof token === 'string' ? token : await token()
      if (!value || /\s/.test(value)) throw new Error('Invalid Ensemble credential')
      headers.set('Authorization', 'Bearer ' + value)
    }
    return send(url.href, {
      ...init,
      headers,
      cache: 'no-store',
      credentials: token === undefined ? 'same-origin' : 'omit',
      redirect: 'error',
    })
  }
}

export function createAPI(connection: Connection): API {
  const request = transport(connection)
  const entries = Object.entries(operations).map(([name, [method, template, media]]) => {
    const call = async (args: RequestOptions & Record<string, unknown> = {}) => {
      const path = template.replace(/\{(\w+)\}/g, (_, field: string) => {
        const value = args[field]
        if (
          (typeof value !== 'string' && typeof value !== 'number') ||
          !/^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,95}$/.test(String(value))
        ) {
          throw new TypeError('Invalid ' + field)
        }
        return String(value)
      })
      const query = new URLSearchParams()
      for (const [k, v] of Object.entries(args.query ?? {})) {
        if (v !== undefined) query.set(k, String(v))
      }
      const url = query.size ? path + '?' + query : path
      // The OAuth callback must be visited as a browser navigation.
      if (name === 'callback') return new URL(url, endpoint(connection.endpoint)).href
      const headers = new Headers()
      const view = args.view ?? connection.view
      if (view) headers.set('X-Ensemble-View', view)
      if (args.device) headers.set('X-Ensemble-Device', args.device)
      if (args.delivery) headers.set('X-Ensemble-Delivery', args.delivery)
      if (args.inspectionPurpose)
        headers.set('X-Inspection-Purpose', encodeURIComponent(args.inspectionPurpose))
      if (args.lastEventId) headers.set('Last-Event-ID', args.lastEventId)
      let body: BodyInit | undefined
      let key: string | undefined
      if (method === 'POST') {
        key = args.idempotencyKey ?? crypto.randomUUID()
        headers.set('Content-Type', media)
        headers.set('Idempotency-Key', key)
        body = media === 'application/json' ? JSON.stringify(args.body ?? {}) : (args.body as BodyInit)
      }
      const res = await request(url, { method, headers, body, signal: args.signal })
      if (name === 'events' && res.ok) {
        if (res.headers.get('Content-Type')?.split(';')[0] !== 'text/event-stream') {
          await res.body?.cancel()
          throw new EnsembleError(401, 'Event stream closed. Check your connection and sign in again.')
        }
        return res
      }
      return decode(res, key)
    }
    return [name, call]
  })
  return Object.fromEntries(entries) as API
}
