import { createHash, randomBytes } from 'node:crypto'
import { createServer } from 'node:http'
import { once } from 'node:events'
import { createAPI, endpoint } from './transport.js'
import type { Principal, TerminalSession } from './generated.js'

export interface ApplicationLogin extends Principal {
  endpoint: string
  application: string
  access?: 'workflows' | 'full'
  signal?: AbortSignal
  /** Display match in a trusted local view, and open url in the system browser. */
  prompt: (request: { url: string; match: string }) => void | Promise<void>
}

/** Public native clients have no embedded secret. Bind approval to the origin,
 * account, application, requested scope, state and ephemeral loopback port. */
export async function authorize(options: ApplicationLogin): Promise<TerminalSession> {
  const { tenant, space, user, application, access = 'workflows' } = options
  const origin = endpoint(options.endpoint)
  if (
    ![tenant, space, user, application].every(
      (value) => typeof value === 'string' && /^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,95}$/.test(value),
    ) ||
    !['workflows', 'full'].includes(access)
  )
    throw new TypeError('Invalid application profile')
  const signal = AbortSignal.any([AbortSignal.timeout(300000), ...(options.signal ? [options.signal] : [])])
  signal.throwIfAborted()
  const verifier = randomBytes(32).toString('base64url')
  const state = randomBytes(32).toString('base64url')
  const challenge = createHash('sha256').update(verifier).digest('base64url')
  const listener = createServer({ requestTimeout: 5000, headersTimeout: 5000 })
  try {
    listener.listen(0, '127.0.0.1')
    await once(listener, 'listening', { signal })
    const addr = listener.address()
    if (!addr || typeof addr === 'string') throw new Error('Unable to bind local callback')
    const { port } = addr
    // Keep this order identical to terminal.Request's canonical encoding.
    const request = { tenant, space, user, port, state, challenge, control: false, application, access }
    const digest = createHash('sha256')
      .update(JSON.stringify(['ensemble.terminal.v1', origin, request]))
      .digest('hex')
    const match = createHash('sha256')
      .update('display ' + digest)
      .digest('hex')
      .slice(0, 8)
      .toUpperCase()
    const url =
      origin +
      '/#terminal/' +
      [tenant, space, user, 'app:' + access + ':' + application, port, state, challenge].join('/')
    return await new Promise<TerminalSession>((resolve, reject) => {
      signal.addEventListener('abort', () => reject(signal.reason), { once: true })
      let exchanging = false
      listener.on('request', async (req, res) => {
        res.setHeader('Cache-Control', 'no-store')
        res.setHeader('Content-Security-Policy', "default-src 'none'")
        res.setHeader('Referrer-Policy', 'no-referrer')
        const callback = /^\/ensemble\/return\?state=([\w-]{43})&code=([\w-]{43})$/.exec(req.url ?? '')
        if (
          exchanging ||
          req.method !== 'GET' ||
          req.headers.host !== '127.0.0.1:' + port ||
          !callback ||
          callback[1] !== state
        ) {
          res.writeHead(400).end('Invalid callback')
          return
        }
        exchanging = true
        try {
          const session = await createAPI({ endpoint: origin, token: callback[2] }).exchangeTerminal({
            body: { ...request, verifier },
            signal,
          })
          res.end('Connected. You can close this tab and return to the application.', () => resolve(session))
        } catch (error) {
          res.writeHead(403).end('Connection failed. Start again from the application.')
          reject(error)
        }
      })
      listener.once('error', reject)
      Promise.resolve(options.prompt({ url, match })).catch(reject)
    })
  } finally {
    listener.close()
    listener.closeAllConnections()
  }
}
export * from './runtime.js'
export * from './task-repository.js'
export * from './task-tests.js'
export * from './task-connectors.js'
export * from './task-files.js'
