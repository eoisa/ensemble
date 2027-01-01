import { spawn, execFile, type ChildProcess } from 'node:child_process'
import { createHash, randomUUID } from 'node:crypto'
import { once } from 'node:events'
import { link, lstat, mkdir, readFile, realpath, rename, rm, unlink, writeFile } from 'node:fs/promises'
import { request } from 'node:http'
import { homedir } from 'node:os'
import { isAbsolute, join } from 'node:path'
import { Readable } from 'node:stream'
import { promisify } from 'node:util'
import { createAPI, type Connection } from './transport.js'
import { delay } from './events.js'

const exec = promisify(execFile)
const origin = 'http://127.0.0.1:7311'
const digest = (s: string) => createHash('sha256').update(s).digest('hex')

/** Explicit local operator interface. No shell, renderer IPC or implicit
 * cloud credentials. The caller chooses command, arguments and environment. */
export function operator(
  binary: string,
  command: string,
  args: readonly string[] = [],
  options: {
    env?: NodeJS.ProcessEnv
    cwd?: string
    signal?: AbortSignal
  } = {},
) {
  if (!isAbsolute(binary) || !/^[a-z][a-z0-9-]*$/.test(command))
    throw new Error('Use an absolute Ensemble executable and command name')
  return spawn(binary, [command, ...args], {
    ...options,
    env: options.env ?? { PATH: process.env.PATH },
    shell: false,
    stdio: 'pipe',
  })
}

async function privateDir(dir: string) {
  await mkdir(dir, { recursive: true, mode: 0o700 })
  const info = await lstat(dir)
  if (!info.isDirectory() || info.uid !== process.getuid?.() || (info.mode & 0o077) !== 0)
    throw new Error('Use a private directory owned by the current user')
}

export function desktopConnection(socket: string, token: string): Connection {
  if (!isAbsolute(socket)) throw new TypeError('Expected an absolute local socket path')
  const send: typeof fetch = async (input, init = {}) => {
    const url = new URL(String(input))
    if (url.origin !== origin) throw new Error('Invalid desktop origin')
    const body = init.body instanceof Blob ? new Uint8Array(await init.body.arrayBuffer()) : init.body
    if (body != null && typeof body !== 'string' && !(body instanceof Uint8Array))
      throw new Error('Unsupported request body')
    const path = url.pathname + url.search
    const headers = { ...Object.fromEntries(new Headers(init.headers)), host: url.host }
    return new Promise<Response>((resolve, reject) => {
      const req = request(
        {
          socketPath: socket,
          method: init.method,
          path,
          headers,
          signal: init.signal ?? undefined,
          agent: false,
        },
        (res) => {
          const out = new Headers()
          for (const [name, value] of Object.entries(res.headers)) if (value) out.set(name, String(value))
          const data = res.statusCode === 204 ? null : (Readable.toWeb(res) as ReadableStream<Uint8Array>)
          resolve(new Response(data, { status: res.statusCode, headers: out }))
        },
      )
      req.on('error', reject)
      req.end(body ?? undefined)
    })
  }
  return { endpoint: origin, token, fetch: send }
}

export interface DesktopOptions {
  /** A dedicated 0700 directory. Never point at an existing system cluster. */
  root: string
  binary: string
  /** Directory containing initdb, postgres, pg_ctl, psql. */
  postgresBin: string
  applications: { id: string; token: string; full?: boolean; budget?: number; workers?: number }[]
  /** Optional short socket directory for Unix path length limits. */
  sockets?: string
}

function absent(error: unknown) {
  return (error as NodeJS.ErrnoException)?.code === 'ENOENT'
}
async function existing(file: string) {
  try {
    return await readFile(file, 'utf8')
  } catch (e) {
    if (absent(e)) return
    throw e
  }
}
async function lock(file: string) {
  const pid = String(process.pid)
  const nonce = randomUUID()
  const mine = pid + ' ' + nonce
  const tmp = file + '.' + nonce
  const busy = () => new Error('Ensemble is already managed by another process')
  // Link a complete file. An interrupted writer never leaves a half-written
  // lock. Only one contender may retire a particular stale instance.
  await writeFile(tmp, mine, { flag: 'wx', mode: 0o600 })
  try {
    const old = await existing(file)
    if (old !== undefined) {
      if (!/^\d+ [a-f0-9-]{36}$/.test(old)) throw new Error('Unrecognized runtime lock')
      const [owner, instance] = old.split(' ')
      if (Number(owner) < 1) throw new Error('Invalid runtime owner')
      try {
        process.kill(Number(owner), 0)
        throw busy()
      } catch (e) {
        if ((e as NodeJS.ErrnoException).code !== 'ESRCH') throw e
      }
      const retiring = file + '.retiring.' + instance
      await link(tmp, retiring)
      try {
        if ((await existing(file)) !== old) throw busy()
        await unlink(file)
      } finally {
        await unlink(retiring)
      }
    }
    await link(tmp, file).catch((e) => {
      if (e.code === 'EEXIST') throw busy()
      throw e
    })
  } finally {
    await unlink(tmp)
  }
  return async () => {
    if ((await existing(file)) === mine) await unlink(file)
  }
}
async function save(file: string, value: string) {
  const tmp = file + '.' + randomUUID()
  await writeFile(tmp, value, { flag: 'wx', mode: 0o600 })
  try {
    await rename(tmp, file)
  } finally {
    await rm(tmp, { force: true })
  }
}

/** Starts a private, persistent PostgreSQL cluster and Ensemble service.
 * Owners keep the raw tokens in the OS vault. Only digests go to disk here. */
export async function startDesktop(options: DesktopOptions) {
  const { binary, postgresBin, applications } = options
  if (![binary, postgresBin, options.root].every(isAbsolute) || process.getuid?.() === 0)
    throw new Error('Use absolute runtime paths as a regular user')
  if (
    !applications.length ||
    applications.some(
      (a) => !/^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,95}$/.test(a.id) || !/^[A-Za-z0-9_-]{43,96}$/.test(a.token),
    )
  )
    throw new Error('Invalid desktop application or token')
  if (
    new Set(applications.map((a) => a.id)).size !== applications.length ||
    new Set(applications.map((a) => a.token)).size !== applications.length
  )
    throw new Error('Duplicate desktop application or token')
  for (const { budget = 100_000_000, workers = 8 } of applications) {
    if (
      !Number.isSafeInteger(budget) ||
      budget < 1 ||
      !Number.isInteger(workers) ||
      workers < 1 ||
      workers > 35000
    )
      throw new RangeError('Invalid desktop limits')
  }
  await privateDir(options.root)
  const root = await realpath(options.root)
  const sockets =
    options.sockets ??
    (Buffer.byteLength(root) < 75
      ? join(root, 'run')
      : join(homedir(), '.ensemble-' + digest(root).slice(0, 20)))
  if (!isAbsolute(sockets) || Buffer.byteLength(sockets) > 82 || /[\n\r'\\,]/.test(sockets))
    throw new Error('Use a shorter, simple socket directory')
  await privateDir(sockets)
  const socket = join(sockets, 'api.sock')
  const lockFile = join(root, 'runtime.lock')
  const data = join(root, 'postgres')
  const pg = (name: string) => join(postgresBin, name)
  const env: NodeJS.ProcessEnv = { PATH: postgresBin + ':/usr/bin:/bin', HOME: root, LANG: 'C', LC_ALL: 'C' }
  if (process.platform === 'linux') env.LD_LIBRARY_PATH = join(postgresBin, '..', 'lib')
  const run = async (name: string, args: string[]) => exec(pg(name), args, { env, timeout: 60000 })
  const pgctl = (...args: string[]) => run('pg_ctl', ['-D', data, '-w', '-t', '45', ...args])
  const release = await lock(lockFile)
  let child: ChildProcess | undefined
  let started = false,
    closing: Promise<void> | undefined
  const stop = () =>
    (closing ??= (async () => {
      try {
        if (child && child.pid && child.exitCode === null && child.signalCode === null) {
          const exited = once(child, 'exit')
          child.stdin?.end()
          const force = setTimeout(() => child?.kill('SIGKILL'), 15000)
          try {
            await exited
          } finally {
            clearTimeout(force)
          }
        }
        if (started) await pgctl('-m', 'fast', 'stop')
      } finally {
        await release()
      }
    })())
  try {
    const major = /PostgreSQL\) (\d+)/.exec((await run('postgres', ['--version'])).stdout)?.[1]
    if (!major || Number(major) < 17) throw new Error('Ensemble requires PostgreSQL 17 or newer')
    const config = join(root, 'desktop.json')
    const workspaces = applications.map(({ id, token, full = false, budget = 100_000_000, workers = 8 }) => ({
      tenant: 'desktop',
      space: id,
      applications: [{ id, full }],
      policy: { id, name: id, budget, maxWorkers: workers },
      accounts: [{ id: 'owner', role: 'admin', name: 'Local owner', keyDigest: digest(token) }],
    }))
    const settings = JSON.stringify({ desktop: true, origin, workspaces })
    const previous = await existing(config)
    if (previous !== undefined && previous !== settings)
      throw new Error(
        'Desktop settings changed. Restore the original app credentials or use an explicit deployment sync.',
      )

    // Refuse to adopt or stop another cluster, even if a caller points us
    // at a valid PostgreSQL installation under a directory they own.
    const marker = 'ensemble.desktop.v1 ' + digest(settings)
    const version = await existing(join(data, 'PG_VERSION'))
    if (version !== undefined) {
      await privateDir(data)
      if (!previous || (await existing(join(data, '.ensemble-managed'))) !== marker)
        throw new Error('Unmanaged PostgreSQL cluster')
      if (version.trim() !== major)
        throw new Error('PostgreSQL major version changed. Migrate the private cluster before restarting.')
    } else {
      const info = await lstat(data).catch((e) => {
        if (!absent(e)) throw e
      })
      if (info) throw new Error('Unmanaged PostgreSQL directory')
    }
    const owner = join(sockets, '.ensemble-root')
    const binding = digest(root)
    const bound = await existing(owner)
    if (bound === undefined) {
      for (const path of [socket, join(sockets, '.s.PGSQL.55437')]) {
        if (
          await lstat(path).catch((e) => {
            if (!absent(e)) throw e
          })
        )
          throw new Error('An existing socket is using this directory')
      }
      await writeFile(owner, binding, { flag: 'wx', mode: 0o600 })
    } else if (bound !== binding) throw new Error('The socket directory belongs to another runtime')
    if (!previous) await save(config, settings)
    if (version === undefined) {
      const temp = join(root, 'init-' + randomUUID())
      try {
        await run('initdb', [
          '-D',
          temp,
          '-U',
          'ensemble_setup',
          '--auth-local=trust',
          '--auth-host=reject',
          '--encoding=UTF8',
          '--locale=C',
        ])
        await save(join(temp, '.ensemble-managed'), marker)
        await rename(temp, data)
      } finally {
        await rm(temp, { recursive: true, force: true })
      }
    } else if (await existing(join(data, 'postmaster.pid'))) {
      const status = await pgctl('status').catch((e) => {
        if (e.code !== 3) throw e
      })
      if (status) await pgctl('-m', 'fast', 'stop')
    }
    await save(
      join(data, 'postgresql.auto.conf'),
      [
        "listen_addresses = ''",
        "unix_socket_directories = '" + sockets + "'",
        'unix_socket_permissions = 0700',
        'port = 55437',
        'max_connections = 50',
        "shared_buffers = '16MB'",
        "log_min_error_statement = 'panic'",
        'log_parameter_max_length_on_error = 0',
        '',
      ].join('\n'),
    )
    await pgctl('-l', join(root, 'database.log'), 'start')
    started = true
    const psql = [
      '-X',
      '-v',
      'ON_ERROR_STOP=1',
      '-h',
      sockets,
      '-p',
      '55437',
      '-U',
      'ensemble_setup',
      '-d',
      'postgres',
    ]
    await run('psql', [
      ...psql,
      '-c',
      "DO $$ BEGIN IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='ensemble_runtime') THEN CREATE ROLE ensemble_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS; END IF; END $$",
    ])
    const dsn = "host='" + sockets + "' port=55437 dbname=postgres sslmode=disable user="
    const base = { ...env, ENSEMBLE_CONFIG: config, ENSEMBLE_DATABASE_URL: dsn + 'ensemble_runtime' }
    await exec(binary, ['init'], {
      env: { ...base, ENSEMBLE_ADMIN_URL: dsn + 'ensemble_setup' },
      timeout: 120000,
    })
    try {
      const info = await lstat(socket)
      if (!info.isSocket() || info.uid !== process.getuid?.()) throw new Error('Unexpected desktop socket')
      await unlink(socket)
    } catch (e) {
      if (!absent(e)) throw e
    }
    child = operator(binary, 'serve', [], {
      env: { ...base, ENSEMBLE_DESKTOP_SOCKET: socket, ENSEMBLE_PARENT_PIPE: '1' },
    })
    let failure: Error | undefined
    child.on('error', (e) => (failure = e))
    child.stdout?.resume()
    child.stderr?.resume()
    const connection = desktopConnection(socket, applications[0].token)
    const api = createAPI(connection)
    for (let n = 0; n < 200; n++) {
      if (failure || child.exitCode !== null || child.signalCode !== null)
        throw failure ?? new Error('Ensemble stopped during startup')
      const ok = await api.ready({ signal: AbortSignal.timeout(1000) }).catch(() => undefined)
      if (ok?.ok) {
        const c = await api.capabilities({ signal: AbortSignal.timeout(5000) })
        if (!c.desktop || c.application !== applications[0].id)
          throw new Error('Unexpected desktop workspace')
        return { socket, connection, stop }
      }
      await delay(50)
    }
    throw new Error('Ensemble failed its readiness check')
  } catch (error) {
    await stop()
    throw error
  }
}
