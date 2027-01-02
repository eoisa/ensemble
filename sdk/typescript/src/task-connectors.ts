import { spawn } from 'node:child_process'
import { line, TaskError, uuid, type TaskEdit, type TaskEvidence } from './task-format.js'
import {
  prepareTaskPatch,
  shareableTaskText,
  taskBranch,
  type TaskRepository,
} from './task-repository.js'

export interface TaskNetwork {
  signal?: AbortSignal
  /** Optional host transport for proxies and tests. */
  fetch?: typeof fetch
}
const problem = () =>
  new TaskError(
    'action',
    'The service did not confirm the operation. Check the destination before retrying.',
  )
const invalidSource = () =>
  new TaskError('source', 'Check the selected source and your account access.')
async function request<T>(
  network: TaskNetwork,
  url: string,
  headers: Record<string, string>,
  payload?: unknown,
): Promise<T> {
  const timeout = AbortSignal.timeout(24000)
  const signal = network.signal ? AbortSignal.any([timeout, network.signal]) : timeout
  signal.throwIfAborted()
  const fail = payload === undefined ? invalidSource : problem
  try {
    const response = await (network.fetch ?? fetch)(url, {
      redirect: 'error',
      credentials: 'omit',
      signal,
      headers: {
        Accept: 'application/json',
        'User-Agent': 'EnsembleTasks/0.3 (https://github.com/eoisa/ensemble)',
        ...headers,
        ...(payload !== undefined ? { 'Content-Type': 'application/json' } : {}),
      },
      ...(payload !== undefined ? { method: 'POST', body: JSON.stringify(payload) } : {}),
    })
    if (!response.ok || !response.body) throw fail()
    const reader = response.body.getReader()
    const pieces: Buffer[] = []
    let size = 0
    for (;;) {
      const { done, value } = await reader.read()
      if (done) break
      size += value.length
      if (size > 2 * 1024 * 1024) {
        await reader.cancel()
        throw fail()
      }
      pieces.push(Buffer.from(value))
    }
    const result = JSON.parse(Buffer.concat(pieces).toString())
    if (!result || typeof result !== 'object') throw fail()
    return result as T
  } catch {
    signal.throwIfAborted()
    throw fail()
  }
}

export interface TaskGitHub extends TaskNetwork {
  token?: string
}
function githubAPI(repo: string, options: TaskGitHub) {
  if (
    typeof repo !== 'string' ||
    !/^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}\/[a-zA-Z0-9_.-]{1,100}$/.test(repo) ||
    ['.', '..'].includes(repo.split('/')[1])
  )
    throw invalidSource()
  const headers: Record<string, string> = { Accept: 'application/vnd.github+json' }
  if (options.token) headers.Authorization = 'Bearer ' + options.token
  return <T>(path: string, body?: unknown) =>
    request<T>(options, 'https://api.github.com/repos/' + repo + path, headers, body)
}
export async function readTaskIssue(
  repo: string,
  number: number,
  options: TaskGitHub = {},
): Promise<TaskEvidence[]> {
  if (!Number.isSafeInteger(number) || number <= 0) throw invalidSource()
  const item = await githubAPI(
    repo,
    options,
  )<{ number: number; title: string; body?: string; pull_request?: unknown }>('/issues/' + number)
  if (
    item.number !== number ||
    !line(item.title, 350) ||
    item.pull_request ||
    typeof (item.body ?? '') !== 'string'
  )
    throw invalidSource()
  const text = (item.title + '\n' + (item.body ?? '')).trim().slice(0, 12000)
  if (!shareableTaskText(text)) throw invalidSource()
  return [
    { title: repo + ' #' + number, text, link: 'https://github.com/' + repo + '/issues/' + number },
  ]
}
type Commit = { sha: string }
type Ref = { ref: string; object: Commit }
export interface TaskPullRequest {
  id: string
  title: string
  body: string
  diff: string
  edits: TaskEdit[]
}
function requireSHA(value: string) {
  if (!/^[a-f0-9]{40}$/.test(value)) throw problem()
  return value
}
/** Publish only an exact reviewed diff on a new branch of the pinned origin.
 * A moved base, redirect, partial response or existing ref is terminal. */
export async function openTaskPullRequest(
  input: TaskRepository,
  details: TaskPullRequest,
  options: TaskGitHub,
) {
  const repo = structuredClone(input)
  const { id, title, body, diff, edits } = structuredClone(details)
  const branch = taskBranch(id)
  if (
    !options.token ||
    !repo.github ||
    !repo.branch ||
    !line(title, 180) ||
    /[\r\n]/.test(title) ||
    !line(body, 6000) ||
    !shareableTaskText(title + body)
  )
    throw invalidSource()
  const path = repo.branch
    .split('/')
    .map((s) => encodeURIComponent(s))
    .join('/')
  if (
    !/^[a-zA-Z0-9_./-]+$/.test(repo.branch) ||
    repo.branch.includes('..') ||
    branch === repo.branch
  )
    throw invalidSource()
  const api = githubAPI(repo.github, options)
  const patch = await prepareTaskPatch(repo, edits, options.signal)
  if (patch.diff !== diff)
    throw new TaskError('expired', 'Review the current patch before publishing.')
  const confirmBase = async () => {
    const base = await api<Ref>('/git/ref/heads/' + path)
    if (base.ref !== 'refs/heads/' + repo.branch || base.object?.sha !== repo.base)
      throw new TaskError(
        'expired',
        'The remote branch has changed. Check the latest commit before planning again.',
      )
  }
  await confirmBase()
  const original = await api<Commit & { tree: Commit }>('/git/commits/' + repo.base)
  if (original.sha !== repo.base) throw invalidSource()
  const tree = await api<Commit>('/git/trees', {
    base_tree: requireSHA(original.tree?.sha),
    tree: patch.files.map((f) => ({ ...f, type: 'blob' })),
  })
  const commit = await api<Commit>('/git/commits', {
    tree: requireSHA(tree.sha),
    parents: [repo.base],
    message: title,
  })
  const target = 'refs/heads/' + branch
  const ref = await api<Ref>('/git/refs', { ref: target, sha: requireSHA(commit.sha) })
  if (ref.ref !== target || ref.object?.sha !== commit.sha) throw problem()
  await confirmBase()
  const result = await api<{
    number: number
    head: { sha: string; ref: string }
    base: { sha: string; ref: string }
  }>('/pulls', { base: repo.branch, head: branch, title, body, maintainer_can_modify: false })
  if (
    !Number.isSafeInteger(result.number) ||
    result.number <= 0 ||
    result.head?.sha !== commit.sha ||
    result.head.ref !== branch ||
    result.base?.ref !== repo.branch ||
    result.base.sha !== repo.base
  )
    throw problem()
  return 'https://github.com/' + repo.github + '/pull/' + result.number
}

export type TaskSearch = { provider: 'wikipedia' } | { provider: 'brave'; token: string }
function plain(text: unknown, max: number) {
  return typeof text === 'string'
    ? text
        .replace(/<[^>]*>/g, '')
        .replaceAll('&amp;', '&')
        .replaceAll('&quot;', '"')
        .replaceAll('&#39;', "'")
        .replaceAll('&lt;', '<')
        .replaceAll('&gt;', '>')
        .replace(/\s+/g, ' ')
        .trim()
        .slice(0, max)
    : ''
}
/** Only the explicitly approved query is sent. Never follow result URLs. */
export async function searchTaskWeb(
  query: string,
  search: TaskSearch,
  options: TaskNetwork = {},
): Promise<TaskEvidence[]> {
  if (!line(query, 400) || !shareableTaskText(query)) throw invalidSource()
  const items: TaskEvidence[] = []
  if (search.provider === 'wikipedia') {
    const params = new URLSearchParams({
      action: 'query',
      list: 'search',
      srsearch: query,
      srlimit: '6',
      format: 'json',
      utf8: '1',
    })
    const result = await request<{
      query: { search: { title: string; snippet: string; pageid: number }[] }
    }>(options, 'https://en.wikipedia.org/w/api.php?' + params, {})
    if (!Array.isArray(result.query?.search)) throw invalidSource()
    for (const hit of result.query.search.slice(0, 6)) {
      const title = plain(hit.title, 240),
        text = plain(hit.snippet, 1400)
      if (title && text && Number.isSafeInteger(hit.pageid) && hit.pageid > 0)
        items.push({ title, text, link: 'https://en.wikipedia.org/?curid=' + hit.pageid })
    }
  } else if (search.provider === 'brave' && search.token) {
    const params = new URLSearchParams({ q: query, count: '6', text_decorations: '0' })
    const result = await request<{
      web?: { results: { title: string; description: string; url: string }[] }
    }>(options, 'https://api.search.brave.com/res/v1/web/search?' + params, {
      'X-Subscription-Token': search.token,
    })
    for (const hit of result.web?.results?.slice(0, 6) ?? []) {
      const title = plain(hit.title, 240),
        text = plain(hit.description, 1400)
      if (!title || !text || !line(hit.url, 1500) || !URL.canParse(hit.url)) continue
      const url = new URL(hit.url)
      if (url.protocol === 'https:' && !url.username && !url.password)
        items.push({ title, text, link: url.href })
    }
  } else throw invalidSource()
  return items
}

export interface TaskEmail {
  to: string[]
  subject: string
  text: string
}
export type TaskMailer = { provider: 'mail' } | { provider: 'resend'; from: string; token: string }
function address(value: unknown) {
  return (
    typeof value === 'string' &&
    value.length <= 254 &&
    /^[a-z0-9_+%-]+(?:\.[a-z0-9_+%-]+)*@[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)+$/i.test(
      value,
    )
  )
}
export function checkTaskEmail(message: TaskEmail): TaskEmail {
  if (
    !message ||
    !Array.isArray(message.to) ||
    !message.to.length ||
    message.to.length > 20 ||
    message.to.some((email) => !address(email)) ||
    new Set(message.to.map((x) => x.toLowerCase())).size !== message.to.length ||
    !line(message.subject, 240) ||
    /[\r\n]/.test(message.subject) ||
    !line(message.text, 32000) ||
    !shareableTaskText(message.text + message.subject)
  )
    throw new TaskError(
      'input',
      'Check the recipients, subject and message. Use plain email addresses.',
    )
  return { to: [...message.to], subject: message.subject, text: message.text }
}
// Content is data on stdin. The script and argument list are constant.
const mailScript = [
  'use framework "Foundation"',
  'use scripting additions',
  "set inputBytes to current application's NSFileHandle's fileHandleWithStandardInput()'s readDataToEndOfFile()",
  "set payload to current application's NSJSONSerialization's JSONObjectWithData:inputBytes options:0 |error|:(missing value)",
  'set destList to (payload\'s objectForKey:"to") as list',
  'set mailSubject to (payload\'s objectForKey:"subject") as text',
  'set mailBody to (payload\'s objectForKey:"text") as text',
  'tell application "Mail"',
  'set outgoing to make new outgoing message with properties {subject:mailSubject, content:mailBody, visible:false}',
  'tell outgoing',
  'repeat with destination in destList',
  'make new to recipient at end of to recipients with properties {address:(destination as text)}',
  'end repeat',
  'end tell',
  'if not (send outgoing) then error "Mail did not confirm the send"',
  'end tell',
  'return "accepted"',
].join('\n')
async function sendMail(message: TaskEmail, signal?: AbortSignal) {
  if (process.platform !== 'darwin')
    throw new TaskError('unsupported', 'Apple Mail requires macOS.')
  const deadline = AbortSignal.timeout(60000)
  const stop = signal ? AbortSignal.any([signal, deadline]) : deadline
  stop.throwIfAborted()
  return new Promise<string>((resolve, reject) => {
    const child = spawn('/usr/bin/osascript', ['-e', mailScript], {
      signal: stop,
      stdio: ['pipe', 'pipe', 'ignore'],
      env: { PATH: '/usr/bin:/bin' },
    })
    let result = ''
    child.stdout.on('data', (data) => {
      result += data.toString()
    })
    child.on('error', () => reject(problem()))
    child.on('close', (code) =>
      code === 0 && result.trim() === 'accepted'
        ? resolve('Apple Mail accepted the message.')
        : reject(problem()),
    )
    child.stdin.on('error', () => {})
    child.stdin.end(JSON.stringify(message))
  })
}

/** Explicit connector for an approved send. Only the caller supplies the
 * recipient list, sender configuration and stable request ID. */
export async function sendTaskEmail(
  input: TaskEmail,
  id: string,
  mailer: TaskMailer,
  options: TaskNetwork = {},
) {
  const message = checkTaskEmail(input)
  if (!uuid(id)) throw new TaskError('input', 'Check the send request ID.')
  if (mailer.provider === 'mail') return sendMail(message, options.signal)
  if (mailer.provider !== 'resend' || !address(mailer.from) || !mailer.token) throw invalidSource()
  const reply = await request<{ id: string }>(
    options,
    'https://api.resend.com/emails',
    { Authorization: 'Bearer ' + mailer.token, 'Idempotency-Key': id },
    { from: mailer.from, ...message },
  )
  if (!uuid(reply.id)) throw problem()
  return 'Resend accepted the message. Receipt ' + reply.id
}
