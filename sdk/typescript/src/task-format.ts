import type { ModelRouting, RunOptions } from './workflows.js'
import { modelForRole } from './workflows.js'
import type { Workflow, WorkflowStep } from './generated.js'

export type TaskOutput = 'answer' | 'email' | 'change'
export type TaskAction =
  'file.export' | 'email.send' | 'code.test' | 'code.branch' | 'code.pull' | `custom.${string}`
export type TaskRole =
  | 'Coordinator'
  | 'Researcher'
  | 'Analyst'
  | 'Critical-reader'
  | 'Lead'
  | 'Builder'
  | 'Independent-reviewer'
export interface TaskRequest {
  /** A random UUID scoped to this request. Reuse it only to recover this request. */
  id: string
  instruction: string
  output: TaskOutput | 'auto'
  /** Local read grants. Summaries go to the planner, paths and secrets do not belong here. */
  sources: { id: string; description: string }[]
  /** Optional, ungranted source IDs the coordinator may ask the user to add.
   * An empty list permits a plain follow-up question. Omit to disable questions. */
  canAskFor?: string[]
  models: ModelRouting
  /** Microdollars reserved for each model call. Use zero for direct, unpriced billing. */
  price: number
}
/** Natural-language requests need only an instruction, ID, model routing and call allowance. */
export type TaskInput = Omit<TaskRequest, 'sources' | 'output'> &
  Partial<Pick<TaskRequest, 'sources' | 'output'>>
export interface TaskStrategy {
  /** A question cannot be run. The user must supply details and request a new plan. */
  question?: { text: string; source?: string }
  summary: string
  output: TaskOutput
  reads: { source: string; query: string }[]
  assignments: { role: 'Researcher' | 'Analyst' | 'Critical-reader'; assignment: string }[]
}
export interface TaskProposal {
  request: TaskRequest
  strategy: TaskStrategy
  workflow: string
  reference: string
}
export interface TaskEvidence {
  title: string
  text: string
  /** Display metadata, never fetched by the SDK. */
  link?: string
  /** Only a repository source can supply a file for editing. */
  path?: string
}
export interface TaskEdit {
  path: string
  /** Exact, unique original text. Empty only for newly created files. */
  before: string
  after: string
  create?: boolean
}
export type TaskDraft = { text: string; citations: number[] } & (
  { kind: 'answer' } | { kind: 'email'; subject: string } | { kind: 'change'; edits: TaskEdit[] }
)
export interface TaskReview {
  accepted: boolean
  note: string
}
export interface TaskDelivery {
  proposal: TaskProposal
  workflow: string
  reference: string
  draft: TaskDraft
  review: TaskReview
  sources: Omit<TaskEvidence, 'text'>[]
}
export interface TaskInvocation {
  role: TaskRole
  model: string
  system: string
  input: string
  maxTokens: number
  signal: AbortSignal
}
export interface TaskSession {
  /** Use a separate local vault per task. Store and return opaque random IDs. */
  vault: NonNullable<RunOptions['vault']>
  signal?: AbortSignal
  onChange?: (workflow: Workflow) => void
}
export interface TaskPlanning extends TaskSession {
  invoke: (turn: TaskInvocation) => Promise<string>
}
export type TaskReader = (query: string, signal: AbortSignal) => Promise<TaskEvidence[]>
export interface TaskExecution extends TaskPlanning {
  readers: Readonly<Record<string, TaskReader>>
  approve: (proposal: TaskProposal, signal: AbortSignal) => Promise<boolean>
}
export interface TaskEffect<T> extends TaskSession {
  action: TaskAction
  /** An independent random UUID for the approved operation. */
  id: string
  /** Exact JSON data to display for consent. Credentials belong in the host connector. */
  payload: T
  approve: (payload: T, signal: AbortSignal) => Promise<boolean>
  execute: (payload: T, signal: AbortSignal) => Promise<string>
}
/** Include a local source key when an answer leaves the task UI. Reader
 * metadata is used directly, with no lookup or link supplied by a model. */
export function taskAnswerText(delivery: TaskDelivery) {
  const { draft, sources } = delivery
  if (draft.kind !== 'answer') throw new TaskError('input', 'Choose an answer to copy or export.')
  if (!draft.citations.length) return draft.text
  const refs = [...new Set(draft.citations)]
    .sort((a, b) => a - b)
    .map((id) => {
      const source = sources[id - 1]
      if (!Number.isSafeInteger(id) || id < 1 || !source)
        throw new TaskError('source', 'Check the cited sources.')
      const title = source.title.replace(/\s+/g, ' ').replace(/[<>]/g, '').trim()
      return '[' + id + '] ' + title + (source.link ? ' · ' + source.link : '')
    })
  return draft.text + '\n\n## Sources\n\n' + refs.join('\n\n')
}

export class TaskError extends Error {
  constructor(
    readonly code:
      | 'input'
      | 'plan'
      | 'denied'
      | 'source'
      | 'model'
      | 'draft'
      | 'review'
      | 'expired'
      | 'unsupported'
      | 'action',
    message: string,
  ) {
    super(message)
    this.name = 'TaskError'
  }
}

export function uuid(value: unknown): value is string {
  return typeof value === 'string' && /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i.test(value)
}
export function line(value: unknown, limit: number): value is string {
  return (
    typeof value === 'string' &&
    value.trim().length > 0 &&
    value.length <= limit &&
    !/[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]/.test(value)
  )
}
export function checkTaskRequest(r: TaskRequest) {
  if (
    !r ||
    !uuid(r.id) ||
    !line(r.instruction, 8000) ||
    !['auto', 'answer', 'email', 'change'].includes(r.output) ||
    !Array.isArray(r.sources) ||
    r.sources.length > 8 ||
    r.sources.some(
      (s) =>
        !s ||
        typeof s.id !== 'string' ||
        !/^[a-z][a-z0-9-]{0,31}$/.test(s.id) ||
        !line(s.description, 240),
    ) ||
    new Set(r.sources.map((s) => s.id)).size !== r.sources.length ||
    (r.canAskFor !== undefined &&
      (!Array.isArray(r.canAskFor) ||
        r.canAskFor.length > 8 ||
        r.canAskFor.some(
          (id) =>
            typeof id !== 'string' ||
            !/^[a-z][a-z0-9-]{0,31}$/.test(id) ||
            r.sources.some((s) => s.id === id),
        ) ||
        new Set(r.canAskFor).size !== r.canAskFor.length)) ||
    !Number.isSafeInteger(r.price) ||
    r.price < 0 ||
    !Number.isSafeInteger(r.price * 7)
  )
    throw new TaskError('input', 'Check the task, selected sources and call allowance.')
  if (r.output === 'change' && !r.sources.some((s) => s.id === 'repository'))
    throw new TaskError('input', 'Choose a repository for code changes.')
  for (const role of [
    'Coordinator',
    'Researcher',
    'Analyst',
    'Critical-reader',
    'Lead',
    'Builder',
    'Independent-reviewer',
  ])
    modelForRole(r.models, role)
}
export function parseTaskStrategy(r: TaskRequest, input: unknown): TaskStrategy {
  const x = input as TaskStrategy
  const invalid = () =>
    new TaskError(
      'plan',
      'The planner returned an invalid assignment or requested access outside the selected sources.',
    )
  if (
    !x ||
    !line(x.summary, 1200) ||
    !['answer', 'email', 'change'].includes(x.output) ||
    (r.output !== 'auto' && r.output !== x.output) ||
    !Array.isArray(x.reads) ||
    x.reads.length > r.sources.length ||
    !Array.isArray(x.assignments) ||
    x.assignments.length > 4
  )
    throw invalid()
  if (x.question !== undefined && x.question !== null) {
    const q = x.question
    if (
      !r.canAskFor ||
      x.reads.length ||
      x.assignments.length ||
      !q ||
      !line(q.text, 500) ||
      (q.source !== undefined && !r.canAskFor.includes(q.source))
    )
      throw invalid()
    return {
      summary: x.summary.trim(),
      output: x.output,
      reads: [],
      assignments: [],
      question: { text: q.text.trim(), ...(q.source ? { source: q.source } : {}) },
    }
  }
  const reads = x.reads.map((s) => {
    if (!s || !r.sources.some((g) => g.id === s.source) || !line(s.query, 500)) throw invalid()
    return { source: s.source, query: s.query.trim() }
  })
  if (
    new Set(reads.map((s) => s.source)).size !== reads.length ||
    (x.output === 'change' && !reads.some((s) => s.source === 'repository'))
  )
    throw invalid()
  const assignments = x.assignments.map((a) => {
    if (
      !a ||
      !['Researcher', 'Analyst', 'Critical-reader'].includes(a.role) ||
      !line(a.assignment, 900)
    )
      throw invalid()
    return { role: a.role, assignment: a.assignment.trim() }
  })
  return { summary: x.summary.trim(), output: x.output, reads, assignments }
}
export function taskEstimate(p: TaskProposal) {
  checkTaskRequest(p.request)
  const plan = parseTaskStrategy(p.request, p.strategy)
  if (plan.question) return { calls: 0, budget: 0, agents: [] }
  const roles: TaskRole[] = [
    ...plan.assignments.map((a) => a.role),
    plan.output === 'change' ? 'Builder' : 'Lead',
    'Independent-reviewer',
  ]
  return {
    calls: roles.length,
    budget: p.request.price * roles.length,
    agents: roles.map((role) => ({ role, model: modelForRole(p.request.models, role) })),
  }
}

/** Match only the plain, source-free, two-call draft and review a host may
 * offer to complete directly when the user explicitly requests that scope. */
export function simpleTask(p: TaskProposal) {
  return (
    taskEstimate(p).calls === 2 &&
    !p.request.price &&
    !p.request.sources.length &&
    !p.strategy.reads.length &&
    p.strategy.output !== 'change'
  )
}

export function validTaskPath(path: string) {
  return (
    typeof path === 'string' &&
    path.length > 0 &&
    path.length <= 320 &&
    path.normalize('NFC') === path &&
    !/[\x00-\x1f\x7f:\\\u202a-\u202e\u2066-\u2069]/.test(path) &&
    path
      .split('/')
      .every(
        (part) =>
          part.length > 0 &&
          part.trim() === part &&
          !part.startsWith('-') &&
          !part.endsWith('.') &&
          !/^(?:\.git.*|\.env.*|\.ssh|\.aws|\.npmrc|\.pypirc|\.netrc|node_modules|id_(rsa|ed25519|ecdsa|dsa).*|credentials.*|secrets?(?:\..*)?|.*\.(?:pem|p12|pfx|key|keystore|jks))$/i.test(
            part,
          ),
      )
  )
}

/** Apply exact replacements to a local copy. No paths are opened here. */
export function applyTaskEdits(original: ReadonlyMap<string, string>, edits: readonly TaskEdit[]) {
  const changed = new Map<string, string>()
  const invalid = () =>
    new TaskError(
      'draft',
      'The proposed edit is ambiguous or outside the selected files. Refine the task and try again.',
    )
  if (!Array.isArray(edits) || !edits.length || edits.length > 16) throw invalid()
  let size = 0
  for (const e of edits) {
    if (
      !e ||
      !validTaskPath(e.path) ||
      typeof e.before !== 'string' ||
      typeof e.after !== 'string' ||
      (e.create !== undefined && typeof e.create !== 'boolean') ||
      e.before === e.after ||
      /[\0]/.test(e.before + e.after) ||
      (size += e.before.length + e.after.length) > 64000
    )
      throw invalid()
    const file = changed.get(e.path) ?? original.get(e.path)
    if (e.create) {
      if (file !== undefined || e.before !== '' || !e.after) throw invalid()
      changed.set(e.path, e.after)
    } else {
      if (
        file === undefined ||
        !e.before ||
        file.indexOf(e.before) < 0 ||
        file.indexOf(e.before) !== file.lastIndexOf(e.before)
      )
        throw invalid()
      changed.set(
        e.path,
        file.replace(e.before, () => e.after),
      )
    }
  }
  for (const [path, value] of changed) if (value === original.get(path)) throw invalid()
  return changed
}
export function parseTaskDraft(
  kind: TaskOutput,
  value: unknown,
  evidence: TaskEvidence[],
): TaskDraft {
  const x = value as TaskDraft
  if (
    !x ||
    !line(x.text, 32000) ||
    !Array.isArray(x.citations) ||
    x.citations.length > evidence.length ||
    x.citations.some((id) => !Number.isInteger(id) || id < 1 || id > evidence.length)
  )
    throw new TaskError('draft', 'The response or its source references were invalid.')
  const base = { text: x.text.trim(), citations: [...new Set(x.citations)] }
  if (kind === 'email') {
    if (!('subject' in x) || !line(x.subject, 240) || /[\r\n]/.test(x.subject))
      throw new TaskError('draft', 'The draft needs a single subject line.')
    return { ...base, kind, subject: x.subject.trim() }
  }
  if (kind === 'change') {
    if (!('edits' in x)) throw new TaskError('draft', 'No changes were proposed.')
    applyTaskEdits(new Map(evidence.filter((e) => e.path).map((e) => [e.path!, e.text])), x.edits)
    return {
      ...base,
      kind,
      edits: x.edits.map((e) => ({
        path: e.path,
        before: e.before,
        after: e.after,
        ...(e.create ? { create: true } : {}),
      })),
    }
  }
  return { ...base, kind }
}
export function taskStep(
  id: string,
  role: string,
  tool: string,
  input: string,
  maximum: number,
  depends: string[] = [],
): WorkflowStep {
  return {
    id,
    role,
    tool,
    permission: role === 'Reader' || role === 'Operator' ? tool : 'task.reason',
    input,
    maximum,
    depends,
    timeout: 240,
  }
}
