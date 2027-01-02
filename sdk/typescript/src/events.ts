import { EnsembleError, type API } from './transport.js'

export function delay(ms: number, signal?: AbortSignal) {
  return new Promise<void>((resolve, reject) => {
    signal?.throwIfAborted()
    const abort = () => {
      clearTimeout(timer)
      reject(signal?.reason)
    }
    const timer = setTimeout(() => {
      signal?.removeEventListener('abort', abort)
      resolve()
    }, ms)
    signal?.addEventListener('abort', abort, { once: true })
  })
}

export interface WatchOptions {
  signal?: AbortSignal
  /** IDs are decimal strings so large server cursors round-trip exactly. */
  after?: string
  reconnect?: boolean
}

function canReconnect(error: unknown) {
  if (error instanceof EnsembleError) return error.status >= 500 || error.status === 429
  // Fetch rejects network interruptions with TypeError. A desktop connection
  // can instead surface a Node socket error when a running service restarts.
  if (error instanceof TypeError) return true
  return (
    error instanceof Error &&
    'code' in error &&
    ['ECONNRESET', 'ECONNREFUSED', 'EPIPE', 'ENOENT', 'ETIMEDOUT'].includes(String(error.code))
  )
}

async function* parse(stream: ReadableStream<Uint8Array>) {
  const reader = stream.getReader()
  const decoder = new TextDecoder()
  let buffer = ''
  try {
    for (;;) {
      const chunk = await reader.read()
      if (chunk.done) return
      buffer += decoder.decode(chunk.value, { stream: true })
      const blocks = buffer.split(/\r?\n\r?\n/)
      buffer = blocks.pop()!
      if (buffer.length > 65536) throw new Error('Invalid Ensemble event')
      for (const block of blocks) {
        if (!/^event: *change\r?$/m.test(block)) continue
        const id = /^id: *(\d{1,19})\r?$/m.exec(block)?.[1]
        if (id) yield id
      }
    }
  } finally {
    await reader.cancel().catch(() => {})
    reader.releaseLock()
  }
}

export async function* changes(api: API, { after = '0', signal, reconnect = true }: WatchOptions = {}) {
  if (!/^\d{1,19}$/.test(after)) throw new Error('Invalid event cursor')
  let backoff = 250
  for (;;) {
    signal?.throwIfAborted()
    try {
      const stream = await api.events({ lastEventId: after, signal })
      if (!stream.body) throw new Error('Empty event stream')
      for await (const id of parse(stream.body)) {
        if (BigInt(id) <= BigInt(after)) continue
        backoff = 250
        after = id
        yield id
      }
      signal?.throwIfAborted()
      if (!reconnect) return
    } catch (error) {
      // Aborting a Node response body also resets the socket. Preserve the
      // caller's cancellation reason and never retry an intentional stop.
      signal?.throwIfAborted()
      if (!reconnect || !canReconnect(error)) throw error
    }
    await delay(backoff, signal)
    backoff = Math.min(backoff * 2, 10000)
  }
}
