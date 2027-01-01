import { spawn, spawnSync } from 'node:child_process'
import { existsSync, realpathSync } from 'node:fs'
import { mkdtemp } from 'node:fs/promises'
import { basename, isAbsolute, join } from 'node:path'
import { TaskError, type TaskEdit } from './task-format.js'
import { withTaskWorktree, type TaskRepository } from './task-repository.js'

export const taskTestProfiles = Object.freeze({
  node: 'node --test',
  npm: 'npm --offline --ignore-scripts test',
  python: 'python3 -m unittest discover',
  go: 'go test ./...',
})
export type TaskTestProfile = keyof typeof taskTestProfiles
export type TaskTestResult = {
  profile: TaskTestProfile
  passed: boolean
  exitCode: number | null
  output: string
  truncated: boolean
  timedOut: boolean
}

const macProfile =
  '(version 1)(deny default)(import "system.sb")' +
  '(allow process-exec process-fork)(allow signal (target self))(allow sysctl-read)' +
  '(allow file-read* file-map-executable (subpath "/usr/local/Cellar") (subpath "/usr/local/bin") (subpath "/usr/local/opt") (subpath "/usr/local/go") (subpath "/opt/homebrew/Cellar") (subpath "/opt/homebrew/opt") (subpath "/opt/homebrew/bin") (subpath "/Library/Developer/CommandLineTools"))' +
  '(allow file-read* (subpath "/usr/local/lib/node_modules/npm") (subpath "/opt/homebrew/lib/node_modules/npm") (literal "/private/var/select/sh"))' +
  '(allow file-read* file-write* (subpath (param "TASK")))' +
  '(allow file-read-metadata (literal "/private") (literal "/private/tmp") (literal "/Library") (literal "/Library/Developer") (literal "/usr/local") (literal "/opt") (literal "/opt/homebrew"))' +
  '(allow file-read-metadata (literal "/usr") (literal "/usr/local/lib") (literal "/usr/local/lib/node_modules") (literal "/opt/homebrew/lib") (literal "/opt/homebrew/lib/node_modules"))' +
  '(deny network*)'
const mac = process.platform === 'darwin'
// A host may install its Go distribution outside the system directories.
// Only the trusted launcher's GOROOT is considered. Never consult a project
// configuration, a renderer parameter or a model-selected executable.
function installedGo() {
  const location = process.env.GOROOT
  if (!location || !isAbsolute(location)) return
  try {
    const root = realpathSync(location)
    if (root === '/' || /[:\r\n]/.test(root)) return
    for (const part of ['bin/go', 'VERSION', 'pkg/tool', 'src/runtime']) {
      const file = join(root, part)
      if (realpathSync(file) !== file) return
    }
    return root
  } catch {
    return
  }
}
const roots = mac
  ? [
      '/opt/homebrew/bin',
      '/usr/local/bin',
      '/usr/local/go/bin',
      '/Library/Developer/CommandLineTools/usr/bin',
      '/usr/bin',
      '/bin',
    ]
  : ['/usr/local/bin', '/usr/local/go/bin', '/usr/bin', '/bin']
function executable(
  profile: TaskTestProfile,
  goRoot = profile === 'go' ? installedGo() : undefined,
) {
  if (!Object.hasOwn(taskTestProfiles, profile)) return
  if (goRoot) return join(goRoot, 'bin/go')
  const command = taskTestProfiles[profile].split(' ')[0]
  return roots.map((root) => join(root, command)).find(existsSync)
}
const sandbox = mac ? '/usr/bin/sandbox-exec' : '/usr/bin/bwrap'
let linuxAvailable: boolean | undefined
function linuxSetup() {
  return [
    '--unshare-all',
    '--die-with-parent',
    '--new-session',
    '--ro-bind',
    '/usr',
    '/usr',
    ...['/lib', '/lib64', '/bin'].filter(existsSync).flatMap((dir) => ['--ro-bind', dir, dir]),
    '--proc',
    '/proc',
    '--dev',
    '/dev',
    '--tmpfs',
    '/tmp',
  ]
}
export function taskTestAvailable(profile: TaskTestProfile) {
  if (!existsSync(sandbox) || !executable(profile)) return false
  if (mac) return true
  if (process.platform !== 'linux') return false
  // A host can have bubblewrap installed but forbid user namespaces. Do not
  // advertise an unusable preset or fall back to an unconfined test.
  return (linuxAvailable ??=
    spawnSync(sandbox, [...linuxSetup(), '--', '/bin/true'], {
      env: { PATH: '/usr/bin:/bin' },
      timeout: 2000,
      stdio: 'ignore',
    }).status === 0)
}
async function run(
  directory: string,
  profile: TaskTestProfile,
  signal?: AbortSignal,
): Promise<TaskTestResult> {
  const goRoot = profile === 'go' ? installedGo() : undefined
  const binary = executable(profile, goRoot)
  if (!binary || !taskTestAvailable(profile))
    throw new TaskError('action', 'The selected test runner or OS sandbox is unavailable.')
  const cwd = mac ? directory : '/work'
  const go = goRoot && (mac ? goRoot : '/go-sdk')
  // Keep runtime caches out of the selected project root. Go deliberately
  // ignores a go.mod placed at the OS temporary root.
  const home = join(cwd, basename(await mkdtemp(join(directory, '.ensemble-home-'))))
  const env = {
    PATH: (go ? [join(go, 'bin'), ...roots] : roots).join(':'),
    ...(go && { GOROOT: go }),
    HOME: home,
    TMPDIR: home,
    CI: 'true',
    LANG: 'C',
    OPENSSL_CONF: '/dev/null',
    GOPROXY: 'off',
    GOTOOLCHAIN: 'local',
    GOSUMDB: 'off',
    NPM_CONFIG_OFFLINE: 'true',
  }
  const setup = mac
    ? [
        '-D',
        'TASK=' + directory,
        ...(goRoot ? ['-D', 'GOROOT=' + goRoot] : []),
        '-p',
        macProfile +
          (goRoot ? '(allow file-read* file-map-executable (subpath (param "GOROOT")))' : ''),
      ]
    : [
        ...linuxSetup(),
        ...(goRoot && go ? ['--ro-bind', goRoot, go] : []),
        '--bind',
        directory,
        cwd,
        '--chdir',
        cwd,
        '--',
      ]
  // A fixed resource limit wrapper. Only an allowlisted program and fixed
  // arguments reach exec. No task text or model-generated shell commands.
  const args = [
    ...setup,
    '/bin/sh',
    '-c',
    'ulimit -t 45 && ulimit -f 32768 && exec "$@"',
    'task',
    binary,
    ...taskTestProfiles[profile].split(' ').slice(1),
  ]
  signal?.throwIfAborted()
  return new Promise((resolve, reject) => {
    const child = spawn(sandbox, args, {
      cwd: directory,
      env,
      detached: true,
      stdio: ['ignore', 'pipe', 'pipe'],
    })
    let output = '',
      truncated = false,
      timedOut = false
    const stop = () => {
      if (child.pid)
        try {
          process.kill(-child.pid, 'SIGKILL')
        } catch {
          child.kill('SIGKILL')
        }
    }
    const timer = setTimeout(() => {
      timedOut = true
      stop()
    }, 60000)
    const clean = () => {
      clearTimeout(timer)
      signal?.removeEventListener('abort', stop)
    }
    signal?.addEventListener('abort', stop, { once: true })
    const collect = (chunk: Buffer) => {
      const text = chunk.toString()
      if (output.length + text.length > 15000) truncated = true
      output = (output + text).slice(-15000)
    }
    child.stdout.on('data', collect)
    child.stderr.on('data', collect)
    child.on('error', () => {
      clean()
      reject(new TaskError('action', 'Could not start the sandboxed test runner.'))
    })
    child.on('exit', stop)
    child.on('close', (code) => {
      clean()
      if (signal?.aborted) return reject(signal.reason)
      output = output
        .replaceAll(directory, '[checkout]')
        .replace(/\x1b\[[0-9;]*m/g, '')
        .replace(/[\x00-\x08\x0b-\x1f\x7f\u202a-\u202e\u2066-\u2069]/g, '')
      if (goRoot) output = output.replaceAll(goRoot, '[go]')
      resolve({
        profile,
        exitCode: code,
        passed: !timedOut && code === 0,
        output,
        truncated,
        timedOut,
      })
    })
  })
}

/** Run only a user-selected preset after approval. No network, home
 * directory, inherited credentials, in-place builds or unsandboxed fallback. */
export function testTaskPatch(
  repo: TaskRepository,
  edits: TaskEdit[],
  approvedDiff: string,
  profile: TaskTestProfile,
  signal?: AbortSignal,
) {
  return withTaskWorktree(repo, edits, approvedDiff, (dir) => run(dir, profile, signal), signal)
}
