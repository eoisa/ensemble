import { transport, decode, EnsembleError } from '../../sdk/typescript/src/transport'

export type Account = {
  tenant: string
  space: string
  user: string
  name: string
  role: string
  workspace: string
}
export type Member = {
  id: string
  name: string
  role: string
  revision: number
  suspended?: boolean
}
export type Workspace = {
  frozen: boolean
  revision: number
  id: string
  name: string
  budget: number
  spent: number
  held: number
  maxWorkers: number
  allowLarge: boolean
  singlePilot?: boolean
}
export type ActivityRequest = {
  target: number
  afterSeconds: number
  durationSeconds: number
}
export type ActivityPlan = ActivityRequest & {
  id: string
  created: string
  revision: number
  generation: number
}
export type Corpus = {
  helperCount?: number
  engine?: 'cel-v1'
  matrix?: string
  retries?: number
  jobSeconds?: number
  digest: string
  program: string
  path: string
  function: string
  provenance: string
  jobs: number
  cases: number
}
export type Tally = { jobs: number; passing: number; cases: number; passed: number }
export type PublicationStep = {
  holdout?: { attempt: string; checked: string; passed: boolean; at: string }
  id: string
  target: string
  state: string
  detail?: string
  reference?: string
  head?: string
  round?: number
  artifact: string
  verdict: string
  failedChecks?: { name: string; app: number; run: number }[]
}

export type AnalysisTool = {
  id: string
  key: string
  purpose: string
  snapshot: string
  source: string
  sha256: string
  roles: string[]
  files: string[]
  fields: string[]
}
export type ToolGrant = AnalysisTool & {
  attempts?: number
  requesterRole?: string
  revision?: number
  result?: string
}
export type ToolProof = AnalysisTool & {
  input: string
  values: number[]
  requestedBy: string
  requesterRole: string
  parent: string
  attempt: number
}
export type CrossCheck = {
  state: 'proposed' | 'shared' | 'scheduled' | 'agreed' | 'different' | 'unavailable' | 'closed'
  revision: number
  post?: string
  origin?: string
  thread?: string
  key?: string
  tool?: string
  original?: string
  result?: string
}

type Blocker = {
  role: 'lead' | 'verifier' | 'owner' | 'runtime'
  category:
    | 'missing_input'
    | 'irreversible'
    | 'outside_scope'
    | 'safety'
    | 'unspecified'
    | 'denied'
    | 'edit_format'
    | 'duplicate_patch'
    | 'rejected_action'
    | 'repeated_update'
    | 'retry_limit'
  label: string
  guidance: string
}
export type Mission = {
  requireHoldout?: boolean
  requireEachFile?: boolean
  previewId?: string
  assumptionId?: string
  baseBudget?: number
  lastRecall?: number
  requireCheck?: boolean
  repeatPost?: string
  crossCheck?: CrossCheck
  tools?: ToolGrant[]
  scaleReview?: { through: number; pending?: string }
  repairLimit?: number
  repairing?: boolean
  repairs?: { at: string; branch: PublicationStep; pull: PublicationStep; check: PublicationStep }[]
  teamOnly?: boolean
  follow?: string[]
  fullTopics?: string[]
  evaluationChoice?: {
    readers?: { role: string; provider: string; price: number; tokens: number }[]
    allocated?: number
    plans?: ActivityPlan[]
    first?: { attempt: string; option: number; reason: string; at: string }
    disagreement?: number
    options: {
      source: string
      name: string
      description?: string
      profile: Corpus & { checker: string }
    }[]
    digest: string
    model: string
    binding: string
    reason?: string
    selected?: number
    attempt?: string
    decided?: string
  }
  verifies?: {
    mission: string
    revision: number
    candidate: string
    verdict: string
    patchSHA256: string
    pin: string
    template: string
  }
  corpus?: Corpus & { checker: string }
  matrixRetries?: number
  partial?: { jobs: number; cases: number; at: string }
  tally?: Tally
  checks?: {
    pairStatements?: boolean
    path: string
    function: string
    count: number
    digest: string
  }
  helpers?: { path: string; function: string }[]
  measurement?: ActivityPlan
  localModel?: string
  deliverable?: string
  deviceTurns?: number
  candidate?: string
  topic?: string
  withheldThrough?: number
  id: string
  owner: string
  goal: string
  mode: string
  snapshot: string
  state: string
  revision: number
  generation: number
  slots: number
  budget: number
  spent: number
  held: number
  forum: boolean
  publish: boolean
  context?: string[]
  investigationOf?: { id: string; revision: number; generation: number }
  waitForOwner?: boolean
  blocker?: Blocker
  result?: string
  created: string
  updated: string
  expires: string
}
export type Entry = {
  record?: string
  seq: number
  actor: string
  kind: string
  detail: string
  at: string
  subject?: string
  mission?: string
}
type Prerequisite = { id: string; name: string; evidence?: string; check?: string }
export type Task = {
  tool?: string
  partial?: number
  tally?: Tally
  pack?: { number: number; count: number; digest: string }
  needs?: Prerequisite[]
  enables?: string[]
  id: string
  mission: string
  parent?: string
  role: string
  name: string
  goal: string
  state: string
  depth: number
  provider?: string
  attempt?: string
  turn: number
  epoch: number
  revision: number
  output?: string
  artifact?: string
  grant: {
    target?: string
    read: boolean
    edit: boolean
    plan: boolean
    verify: boolean
    forum: boolean
    delegate?: string[]
  }
}
export type Exposure = {
  forumAuthority?: {
    owner: string
    thread: string
    chain: { id: string; role: string; depth: number }[]
    grant: Task['grant']
  }
  target?: string
  executor?: string
  poolTag?: string
  mission: string
  at: string
  firstObservation?: boolean
  forumOmitted?: number
  forumPaused?: number
  forumInputs?: {
    agentSnapshot?: string
    agentVersion?: string
    route?: string
    id: string
    thread: string
    reason: 'team' | 'recent' | 'followed'
  }[]
  request?: {
    digest: string
    bytes: number
    tools?: { artifact: string; sha256: string; bytes: number }[]
    repairs?: { path: string; line: number; bytes: number; digest: string }[]
    observations?: { artifact: string; bytes: number; digest: string }[]
    measurements?:
      { artifact: string; turn?: number; ranked?: boolean; digest: string; bytes: number }[] | null
    files?: { turn: number; bytes: number; digest: string }[] | null
    forum: { id: string; bytes: number; total: number }[]
  }
  prerequisites?: Prerequisite[]
  attempt: string
  task: string
  revision: number
  provider: string
  snapshot: string
  inputDigest: string
  direct?: string[]
  sources?: string[] | null
  artifacts?: string[]
  messages?: string[]
  children?: string[]
  history?: string[]
  reads?: {
    turn: number
    kind: string
    offset: number
    bytes: number
    size: number
    digest: string
    path?: string
    artifact?: string
    listed?: string[]
  }[]
}
export type Baseline = {
  name: string
  group: string
  successes: string
  trials: string
  filter?: { column: string; equals: string }
  rows: number
  selected: number
  digest: string
  rates: {
    rank: number
    group: string
    samples: number
    successes: number
    trials: number
    percent: string
  }[]
}
export type Artifact = {
  tool?: ToolProof
  mission: string
  base: string
  paths?: string[]
  parts?: { patch: string; verdict: string }[]
  scores?: { baseline: number; candidate: number; total: number }
  proposedCheck?: {
    title: string
    basis: string
    key: string
    population: string
    success: string
    comparison: string
    uncertainty: string
  }
  baseline?: Baseline
  id: string
  title: string
  kind: string
  body: string
  author: string
  hash: string
  verifies?: string
  passed?: boolean
  revision: number
}
export type Forecast = {
  mission: string
  revision: number
  generation: number
  at: string
  state: string
  slots: number
  free: number
  leased: number
  ready: number
  considered: number
  fits: number
  budget: number
  remaining: number
  workspaceRemaining: number
  available: number
  reserve: number
  maxTurn: number
  budgetLimited: number
  rateLimited: number
  retryLimited?: number
  unpriced: number
  routes?: {
    provider: string
    role: string
    pool: number
    price: number
    tokens: number
    requestsLeft: number
    tokensLeft: number
    concurrentLeft: number
    retryAt?: string
    review?: boolean
  }[]
}
export type Decision = {
  reviewThrough?: number
  forecast?: Forecast
  id: string
  mission: string
  digest: string
  requester: string
  kind: string
  state: string
  proposed: number
  rationale: string
  expires: string
}
export type ResultPage<T> = { items: T[]; next?: string; revision: number }
export type CheckedPatch = {
  patch: string
  verdict: string
  passed: boolean
  candidate: number
}
export type CheckComparison = {
  base: string
  baseline: number
  total: number
  rows: CheckedPatch[]
}
export type DeliveryCheck = {
  created: string
  id: string
  state: string
  template: string
  manifest: string
  program: string
  jobs: number
  cases: number
  tally?: Tally
}
export type Detail = {
  deliveryChecks?: DeliveryCheck[]
  checkComparison?: CheckComparison
  planOutcome?: {
    testedFunction?: string
    mission: string
    revision: number
    assumption: string
    patch: string
    verdict: string
    paths: string[]
    scores?: Artifact['scores']
  }
  workingAssumption?: Detail['messages'][number]
  topicNames?: Record<string, string>
  counts: { total: number; leased: number; ready: number; accepted: number }
  next: Record<string, string>
  mission: Mission
  tasks: Task[]
  artifacts: Artifact[]
  events: Entry[]
  messages: {
    observationNote?: string
    assumption?: { premise: string; alternative: string; check: string }
    attempt?: string
    task?: string
    blocker?: Blocker
    investigation?: string
    askedBy?: string
    since?: string
    id: string
    revision: number
    author: string
    kind: string
    text: string
    at: string
    evidence?: string[]
  }[]
  effects: PublicationStep[]
  decisions: Decision[]
  expenses: {
    id: string
    attempt: string
    task: string
    provider: string
    state: string
    charged: number
    reserved: number
  }[]
}
export type Incident = {
  unpostedChallenge?: boolean
  accessUntil?: string
  resolvedAt?: string
  affected: number
  category?: string
  id: string
  source: string
  reason: string
  actor: string
  missions: string[]
  state: string
  created: string
  resolution?: string
}
export type Review = {
  id: string
  thread: string
  case: string
  reviewer: string
  approver: string
  expires: string
}
export type ProviderNotice = {
  notice: string
  roles: string[]
  until: string
  review?: 'billing' | 'delay'
  detail: string
}
export type Overview = {
  tools?: AnalysisTool[] | null
  attention: boolean
  now: string
  activeReviews: number
  reviewNext?: string
  openIncidents: number
  closedIncidents: number
  incidentNext?: string
  providerNotices?: ProviderNotice[] | null
  device?: boolean
  deviceBinding?: string
  accountReadings?: boolean
  evaluator?: boolean
  evaluationEngine?: '' | 'cel-v1'
  boardHead: number
  reviews: Review[]
  actor: Member
  workspace: Workspace
  tenant: string
  members: Member[]
  demo: boolean
  missions: Mission[]
  sources: {
    agentVersion?: string
    id: string
    name: string
    base: string
    measurements?: number
    corpus?: Corpus
    protectedCases?: number
    pairStatements?: boolean
  }[]
  cursor: number
  incidents: Incident[]
  routes: Record<string, string>
  publishing: boolean
  verifiable?: string[] | null
  pairedSource?: string
  destination?: {
    snapshot: string
    repository: string
    base: string
    issue: number
    repairLimit?: number
  } | null
  voice?: boolean
}
export type Thread = {
  agentsPaused?: boolean
  id: string
  owner: string
  title: string
  private: boolean
  members: string[]
  revision: number
  created: string
}
export type Post = {
  checkRequest?: { key: string; tool: string; artifact: string; revision: number }
  agentSnapshot?: string
  agentVersion?: string
  screenVersion?: number
  screenParts?: 2 | 3
  screening?: 'suppression' | 'identity'
  challenges?: 'open' | 'limited' | 'answered'
  reviewed?: boolean
  label?: string
  mission?: string
  attempt?: string
  id: string
  thread: string
  author: string
  intent: string
  text: string
  held: boolean
  created: string
  allowAgents: boolean
  route?: string
  references?: string[]
}
export type Discussion = { thread: Thread; posts: Post[]; accessUntil?: string }
export type Release = {
  agentSnapshot?: string
  agentVersion?: string
  id: string
  source: string
  thread: string
  target: string
  destination: string
  requester: string
  state: string
  expires: string
  audience: string
  digest: string
  rendered: string
}
export type ForumPage = {
  releases?: Release[]
  topics: { thread: Thread; count: number }[]
  next?: string
  discussion?: Discussion
  older?: string
}
export type Receipt = { id: string; state?: string }
export type Options = { demo: boolean; accounts: Account[] | null; oidc: boolean }
export class ApiError extends Error {
  status: number
  constructor(status: number, msg: string) {
    super(msg)
    this.status = status
  }
}
export class NeedsRenewal extends ApiError {}
export function requestConfirmation() {
  window.dispatchEvent(new Event('ensemble:confirm'))
}
// Scope of the currently rendered console in this tab. The server still
// authenticates the cookie and rechecks every request in its transaction.
let displayed = ''
export const viewFor = (o: Overview) =>
  [o.tenant, o.workspace.id, o.actor.id, o.actor.role].join('/')
export function bindView(scope: string) {
  displayed = scope
  return () => {
    if (displayed === scope) displayed = ''
  }
}

export async function api<T>(url: string, options: RequestInit = {}): Promise<T> {
  const headers = new Headers(options.headers)
  if (
    (url.startsWith('/v1/') && url !== '/v1/overview') ||
    ['/auth/terminal/approve', '/auth/confirm', '/auth/logout'].includes(url)
  ) {
    if (!headers.has('X-Ensemble-View')) headers.set('X-Ensemble-View', displayed || 'unbound')
  }
  const request = transport({ endpoint: window.location.origin })
  const res = await request(url, { ...options, headers })
  try {
    return await decode<T>(res)
  } catch (e) {
    if (!(e instanceof EnsembleError)) throw e
    if (e.status === 409 && e.code === 'view_changed') {
      window.dispatchEvent(new Event('ensemble:view-changed'))
    }
    if (e.status === 403 && e.code === 'reauthenticate') {
      requestConfirmation()
      throw new NeedsRenewal(e.status, e.message)
    }
    throw new ApiError(e.status, e.message)
  }
}
export function post<T = Receipt>(url: string, body: unknown = {}, key = crypto.randomUUID()) {
  return api<T>(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'Idempotency-Key': key },
    body: JSON.stringify(body),
  })
}
export const money = (v: number) =>
  new Intl.NumberFormat('en-US', {
    style: 'currency',
    currency: 'USD',
    minimumFractionDigits: 2,
    maximumFractionDigits: 6,
  }).format(v / 1e6)
export const time = (v: string) =>
  new Date(v).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
export const date = (v: string) =>
  new Date(v).toLocaleDateString([], { day: 'numeric', month: 'short' }) + ' · ' + time(v)
export const human = (s: string) =>
  s.replaceAll(/[._-]/g, ' ').replace(/^./, (x) => x.toUpperCase())
export const short = (s: string) => (s.length > 16 ? s.slice(0, 12) + '…' + s.slice(-4) : s)
export function errorText(error: unknown) {
  return error instanceof Error ? error.message : 'Please try again.'
}
export const running = (m: Pick<Mission, 'state'>) => ['running', 'publishing'].includes(m.state)
export const finished = (m: Mission) =>
  ['delivered', 'failed', 'cancelled', 'archived'].includes(m.state)
