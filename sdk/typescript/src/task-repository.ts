import { spawn } from 'node:child_process'
import { existsSync } from 'node:fs'
import { lstat, mkdtemp, mkdir, realpath, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { basename, dirname, isAbsolute, join, resolve } from 'node:path'
import {
  applyTaskEdits,
  TaskError,
  validTaskPath,
  type TaskEdit,
  type TaskEvidence,
} from './task-format.js'

/** Private host state. Never put this absolute path in a prompt or workflow. */
export interface TaskRepository {
  root: string
  name: string
  base: string
  branch: string
  github?: string
}
export interface TaskPatch {
  base: string
  diff: string
  files: { path: string; mode: '100644' | '100755'; content: string }[]
}
type Entry = { path: string; oid: string; mode: '100644' | '100755'; size: number }
const sha = /^[a-f0-9]{40}$/
// The /usr/bin/git shim loads xcrun in the caller's architecture. A
// translated Node process can instead run the native Apple tool directly.
const commandLineGit = '/Library/Developer/CommandLineTools/usr/bin/git'
const gitProgram =
  process.platform === 'darwin' && process.arch === 'x64' && existsSync(commandLineGit)
    ? commandLineGit
    : '/usr/bin/git'
const MiB = 1024 * 1024
const badRepo = () =>
  new TaskError('source', 'Choose the root of a local Git repository with a committed snapshot.')
const changed = () =>
  new TaskError(
    'expired',
    'The selected repository changed. Create a fresh plan from the current branch.',
  )
const blocked = () =>
  new TaskError('draft', 'This patch touches an unavailable file or includes a sensitive value.')
const gitEnv = {
  PATH: '/usr/bin:/bin',
  HOME: '/var/empty',
  LANG: 'C',
  LC_ALL: 'C',
  GIT_CONFIG_GLOBAL: '/dev/null',
  GIT_CONFIG_NOSYSTEM: '1',
  GIT_ATTR_NOSYSTEM: '1',
  GIT_TERMINAL_PROMPT: '0',
  GIT_NO_REPLACE_OBJECTS: '1',
  GIT_ALLOW_PROTOCOL: '',
  GIT_NO_LAZY_FETCH: '1',
  GIT_OPTIONAL_LOCKS: '0',
  GIT_PAGER: 'cat',
  GIT_EDITOR: 'false',
}
type GitOptions = {
  input?: string
  env?: NodeJS.ProcessEnv
  signal?: AbortSignal
  max?: number
  optional?: boolean
}
async function git(root: string, args: string[], options: GitOptions = {}): Promise<Buffer> {
  const { input, env, signal, max = 8 * MiB, optional } = options
  signal?.throwIfAborted()
  const gate = AbortSignal.timeout(30000)
  const stop = signal ? AbortSignal.any([signal, gate]) : gate
  return new Promise((resolve, reject) => {
    const child = spawn(
      gitProgram,
      [
        '-c',
        'core.hooksPath=/dev/null',
        '-c',
        'core.fsmonitor=false',
        '-c',
        'core.untrackedCache=false',
        '-c',
        'gc.auto=0',
        '-c',
        'maintenance.auto=false',
        '-c',
        'commit.gpgSign=false',
        ...args,
      ],
      { cwd: root, env: { ...gitEnv, ...env }, signal: stop, stdio: ['pipe', 'pipe', 'ignore'] },
    )
    const parts: Buffer[] = []
    let bytes = 0
    child.stdout.on('data', (b: Buffer) => {
      bytes += b.length
      if (bytes > max) child.kill('SIGKILL')
      else parts.push(b)
    })
    child.on('error', () => reject(stop.aborted ? stop.reason : badRepo()))
    child.on('close', (code) => {
      if (stop.aborted) return reject(stop.reason)
      if (bytes > max)
        return reject(new TaskError('source', 'Choose a smaller repository or a narrower task.'))
      if (code !== 0 && !(optional && code === 1)) return reject(badRepo())
      resolve(Buffer.concat(parts))
    })
    child.stdin.on('error', () => {})
    child.stdin.end(input)
  })
}
async function gitText(root: string, args: string[], opts: GitOptions = {}) {
  return (await git(root, args, opts)).toString().trimEnd()
}
function origin(remote: string) {
  const match =
    /^(?:git@github\.com:|https:\/\/github\.com\/|ssh:\/\/git@github\.com\/)([a-zA-Z0-9-]+\/[a-zA-Z0-9_.-]+?)(?:\.git)?\/?$/.exec(
      remote,
    )
  return match?.[1]
}

export async function inspectTaskRepository(
  path: string,
  signal?: AbortSignal,
): Promise<TaskRepository> {
  if (typeof path !== 'string' || !isAbsolute(path) || /[\n\r\0:]/.test(path)) throw badRepo()
  const root = await realpath(path).catch(() => {
    throw badRepo()
  })
  const marker = await lstat(join(root, '.git')).catch(() => undefined)
  if (
    !marker ||
    marker.isSymbolicLink() ||
    (!marker.isDirectory() && !marker.isFile()) ||
    /[\n\r\0:]/.test(root)
  )
    throw badRepo()
  const opts = { signal }
  if ((await gitText(root, ['rev-parse', '--show-toplevel'], opts)) !== root) throw badRepo()
  const base = await gitText(root, ['rev-parse', '--verify', 'HEAD^{commit}'], opts)
  const branch = await gitText(root, ['branch', '--show-current'], opts)
  if (
    !sha.test(base) ||
    branch.length > 250 ||
    /[\x00-\x1f\x7f\u202a-\u202e\u2066-\u2069]/.test(branch)
  )
    throw badRepo()
  const github = origin(
    await gitText(root, ['config', '--local', '--get', 'remote.origin.url'], {
      signal,
      optional: true,
    }),
  )
  return { root, name: basename(root), base, branch, github }
}

export async function checkTaskRepository(repo: TaskRepository, signal?: AbortSignal) {
  const now = await inspectTaskRepository(repo.root, signal)
  if (
    now.root !== repo.root ||
    now.base !== repo.base ||
    now.branch !== repo.branch ||
    now.github !== repo.github
  )
    throw changed()
}

async function tree(repo: TaskRepository, signal?: AbortSignal) {
  await checkTaskRepository(repo, signal)
  const list = await git(repo.root, ['ls-tree', '-r', '-z', '-l', repo.base], {
    signal,
    max: 24 * MiB,
  })
  const records = list.toString().split('\0')
  const entries = new Map<string, Entry>(),
    existing = new Set<string>()
  for (const record of records) {
    if (!record) continue
    const i = record.indexOf('\t')
    const path = record.slice(i + 1)
    const [mode, kind, oid, size] = record.slice(0, i).split(/ +/)
    const key = path.normalize('NFC').toLowerCase()
    if (existing.has(key) || path.includes('\ufffd'))
      throw new TaskError('source', 'The repository has ambiguous filenames.')
    existing.add(key)
    if (
      kind !== 'blob' ||
      (mode !== '100644' && mode !== '100755') ||
      !sha.test(oid) ||
      !validTaskPath(path) ||
      Number(size) > MiB
    )
      continue
    entries.set(path, { path, oid, size: Number(size), mode })
  }
  return { entries, existing }
}
export function shareableTaskText(value: string) {
  return !/[\0\u202a-\u202e\u2066-\u2069]|-----BEGIN [A-Z ]*PRIVATE KEY-----|github_pat_[A-Za-z0-9_]{20,}|gh[pours]_[A-Za-z0-9]{20,}|sk-[A-Za-z0-9_-]{20,}|AKIA[A-Z0-9]{16}|Bearer [a-zA-Z0-9._-]{24,}/i.test(
    value,
  )
}
async function blobs(repo: TaskRepository, files: Entry[], signal?: AbortSignal) {
  const map = new Map<string, string>()
  const size = files.reduce((total, x) => total + x.size + 100, 0)
  if (size > 128 * MiB || files.length > 25000)
    throw new TaskError('source', 'The selected repository is too large for a local test checkout.')
  if (!files.length) return map
  const data = await git(repo.root, ['cat-file', '--batch'], {
    input: files.map((x) => x.oid + '\n').join(''),
    max: size,
    signal,
  })
  let offset = 0
  for (const file of files) {
    const end = data.indexOf(10, offset)
    if (end < 0 || data.toString('utf8', offset, end) !== file.oid + ' blob ' + file.size)
      throw badRepo()
    const bytes = data.subarray(end + 1, end + 1 + file.size)
    offset = end + 2 + file.size
    if (bytes.length !== file.size || data[offset - 1] !== 10) throw badRepo()
    const text = bytes.toString()
    if (Buffer.from(text).equals(bytes) && shareableTaskText(text)) map.set(file.path, text)
  }
  return map
}

/** Read committed text only. Search filenames first and then score their
 * contents. Never dereference a checkout symlink or execute a Git filter. */
export async function readTaskRepository(
  repo: TaskRepository,
  query: string,
  signal?: AbortSignal,
): Promise<TaskEvidence[]> {
  const { entries } = await tree(repo, signal)
  const words = [
    ...new Set(
      query
        .toLowerCase()
        .split(/[^a-z0-9_./-]+/)
        .filter((w) => w.length >= 2),
    ),
  ].slice(0, 32)
  const score = (v: string) => words.reduce((n, w) => n + Number(v.includes(w)), 0)
  const candidates = Array.from(entries.values(), (e) => ({
    e,
    rank:
      score(e.path.toLowerCase()) * 10 +
      Number(/^(?:readme(\.md)?|package\.json|go\.mod)$/i.test(e.path)),
  }))
  candidates.sort((a, b) => b.rank - a.rank || a.e.size - b.e.size)
  let bytes = 0
  const selected = candidates
    .filter(({ e }) => {
      if (bytes + e.size > 20 * MiB) return false
      bytes += e.size
      return true
    })
    .slice(0, 6500)
  const texts = await blobs(
    repo,
    selected.map((x) => x.e),
    signal,
  )
  const matched = selected
    .flatMap(({ e, rank }) => {
      const text = texts.get(e.path)
      if (!text?.trim() || /[\x01-\x08\x0b\x0c\x0e-\x1f\x7f]/.test(text)) return []
      const lower = text.toLowerCase()
      const relevance = score(lower)
      const index = words.map((w) => lower.indexOf(w)).find((i) => i >= 0) ?? 0
      return [{ path: e.path, text, index, rank: rank + relevance * 2 }]
    })
    .sort((a, b) => b.rank - a.rank)
  const items: TaskEvidence[] = []
  let remaining = 72000
  for (const row of matched.slice(0, 12)) {
    if (remaining < 500) break
    const limit = Math.min(remaining, 18000)
    const start = Math.max(0, Math.min(row.index - 5000, row.text.length - limit))
    const text = row.text.slice(start, start + limit)
    if (!text.trim()) continue
    items.push({ title: row.path + (text !== row.text ? ' (excerpt)' : ''), path: row.path, text })
    remaining -= text.length
  }
  return items
}

async function scratch<T>(fn: (dir: string) => Promise<T>) {
  const dir = await mkdtemp(
    join(
      process.platform === 'darwin' ? '/private/tmp' : await realpath(tmpdir()),
      'ensemble-task-',
    ),
  )
  try {
    return await fn(dir)
  } finally {
    await rm(dir, { recursive: true, force: true })
  }
}

async function stage(
  repo: TaskRepository,
  patchFiles: TaskPatch['files'],
  dir: string,
  write: boolean,
  signal?: AbortSignal,
) {
  const source = repo.root
  const objects = await realpath(
    resolve(source, await gitText(source, ['rev-parse', '--git-path', 'objects'], { signal })),
  )
  if (/[:\r\n]/.test(objects)) throw badRepo()
  const root = write ? source : dir
  const env: NodeJS.ProcessEnv = { GIT_INDEX_FILE: join(dir, 'index') }
  if (!write) {
    await git(dir, ['init', '--template=', '-q'], { signal })
    env.GIT_ALTERNATE_OBJECT_DIRECTORIES = objects
  }
  const opts = { env, signal }
  await git(root, ['read-tree', repo.base], opts)
  for (const file of patchFiles) {
    const oid = await gitText(root, ['hash-object', '-w', '--stdin', '--no-filters'], {
      ...opts,
      input: file.content,
    })
    if (!sha.test(oid)) throw badRepo()
    await git(root, ['update-index', '--add', '--cacheinfo', file.mode, oid, file.path], opts)
  }
  if (!write) {
    const diff = await git(
      dir,
      [
        'diff',
        '--cached',
        '--no-color',
        '--no-ext-diff',
        '--no-textconv',
        '--no-renames',
        '--text',
        '--full-index',
        repo.base,
        '--',
      ],
      { ...opts, max: 512 * 1024 },
    )
    if (!diff.length || !shareableTaskText(diff.toString())) throw blocked()
    return diff.toString()
  }
  const tree = await gitText(source, ['write-tree'], opts)
  if (!sha.test(tree)) throw badRepo()
  return tree
}

/** Compute the reviewable Git patch using a disposable index and object
 * store. The selected checkout, its index and refs remain untouched. */
export async function prepareTaskPatch(
  repo: TaskRepository,
  edits: TaskEdit[],
  signal?: AbortSignal,
): Promise<TaskPatch> {
  const copy = structuredClone(edits)
  const { entries, existing } = await tree(repo, signal)
  if (!Array.isArray(copy) || copy.length > 16) throw blocked()
  const rows: Entry[] = []
  for (const e of copy) {
    if (!e || !validTaskPath(e.path)) throw blocked()
    const row = entries.get(e.path)
    if (e.create) {
      const key = e.path.toLowerCase()
      for (const known of existing)
        if (known === key || known.startsWith(key + '/') || key.startsWith(known + '/'))
          throw blocked()
    } else if (!row) throw blocked()
    else if (!rows.includes(row)) rows.push(row)
  }
  const original = await blobs(repo, rows, signal)
  const next = applyTaskEdits(original, copy)
  const files: Array<TaskPatch['files'][number]> = []
  const seen = new Set<string>()
  for (const [path, content] of next) {
    const key = path.toLowerCase()
    if (
      !shareableTaskText(content) ||
      Buffer.from(content).toString() !== content ||
      Buffer.byteLength(content) > MiB
    )
      throw blocked()
    for (const name of seen)
      if (name === key || key.startsWith(name + '/') || name.startsWith(key + '/')) throw blocked()
    seen.add(key)
    files.push({ path, content, mode: entries.get(path)?.mode ?? '100644' })
  }
  const diff = await scratch((dir) => stage(repo, files, dir, false, signal))
  return { base: repo.base, diff, files }
}

export function taskBranch(id: string) {
  if (!/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i.test(id)) throw blocked()
  return 'ensemble/task-' + id
}

/** The caller must obtain approval for the exact patch and new branch.
 * An atomic create-only update never switches branches or touches the index. */
export async function createTaskBranch(
  repo: TaskRepository,
  edits: TaskEdit[],
  approvedDiff: string,
  id: string,
  signal?: AbortSignal,
) {
  const branch = taskBranch(id)
  const patch = await prepareTaskPatch(repo, edits, signal)
  if (patch.diff !== approvedDiff) throw changed()
  const root = repo.root
  const treeId = await scratch((dir) => stage(repo, patch.files, dir, true, signal))
  const env = {
    GIT_AUTHOR_NAME: 'Ensemble',
    GIT_AUTHOR_EMAIL: 'ensemble@localhost',
    GIT_COMMITTER_NAME: 'Ensemble',
    GIT_COMMITTER_EMAIL: 'ensemble@localhost',
  }
  const commit = await gitText(
    root,
    ['commit-tree', treeId, '-p', repo.base, '-m', 'Apply reviewed task changes'],
    { env, signal },
  )
  if (!sha.test(commit)) throw blocked()
  await checkTaskRepository(repo, signal)
  await git(root, ['update-ref', '--no-deref', 'refs/heads/' + branch, commit, '0'.repeat(40)], {
    signal,
  })
  return { branch, commit }
}

/** Materialize only eligible tracked text and the approved changes. No
 * .git directory, credentials, untracked dependencies or symbolic links. */
export async function withTaskWorktree<T>(
  repo: TaskRepository,
  edits: TaskEdit[],
  approvedDiff: string,
  use: (directory: string) => Promise<T>,
  signal?: AbortSignal,
): Promise<T> {
  const patch = await prepareTaskPatch(repo, edits, signal)
  if (patch.diff !== approvedDiff) throw changed()
  const { entries } = await tree(repo, signal)
  const files = await blobs(repo, Array.from(entries.values()), signal)
  for (const f of patch.files) files.set(f.path, f.content)
  return scratch(async (dir) => {
    for (const [path, text] of files) {
      signal?.throwIfAborted()
      const file = join(dir, path)
      await mkdir(dirname(file), { recursive: true, mode: 0o700 })
      await writeFile(file, text, {
        flag: 'wx',
        mode: entries.get(path)?.mode === '100755' ? 0o700 : 0o600,
      })
    }
    return use(dir)
  })
}
