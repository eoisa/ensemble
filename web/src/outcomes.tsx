import { useEffect, useState } from 'react'
import { ArrowUpRight, ChartNoAxesCombined, ChevronDown, RefreshCw } from 'lucide-react'
import { api, date, errorText, human, money, type Overview } from './api'
import './outcomes.css'

const routes = {
  publish: [
    'GitHub',
    'Connected teams need a confirmed pull request, passing checks and an issue update.',
  ],
  connected: [
    'Connected',
    'Connected teams deliver a verified change in this workspace. GitHub publishing is off.',
  ],
  device: [
    'On-device',
    'Local models deliver a verified change. Any GitHub activity is simulated.',
  ],
  practice: ['Practice', 'A scripted team uses the sample product and simulated publication.'],
}
const stages = {
  initial: 'Initial run',
  reentered: 'After restart or revision',
  active: 'In progress',
  waiting: 'Waiting',
  closed: 'Closed without a change',
  withheld: 'Withheld',
}
type Stage = keyof typeof stages
type Route = keyof typeof routes
type Activity = {
  approved: number
  rejected: number
  steered: number
  answered: number
  resumed: number
  blocked: number
  limited: boolean
}

function touchSummary(a: Activity) {
  const n = (v: number, label: string) => (v > 0 ? v + ' ' + label + (v === 1 ? '' : 's') : '')
  return [
    n(a.approved, 'limit approval'),
    n(a.rejected, 'declined request'),
    n(a.answered, 'clarification'),
    n(a.steered, 'goal edit'),
    n(a.resumed, 'resume'),
    n(a.blocked, 'block'),
  ]
    .filter(Boolean)
    .join(' · ')
}

function elapsed(r: Entry) {
  if (!r.delivered) return ''
  const s = Math.floor((Date.parse(r.delivered) - Date.parse(r.opened)) / 1000)
  return 'Delivered in ' + timeSpan(s)
}
function timeSpan(s: number) {
  return s < 1
    ? '<1s'
    : s < 60
      ? s + 's'
      : s < 3600
        ? Math.floor(s / 60) + 'm ' + (s % 60) + 's'
        : Math.floor(s / 3600) + 'h ' + (Math.floor(s / 60) % 60) + 'm'
}

type Entry = {
  withoutFollowUp?: boolean
  delivered?: string
  activity: Activity
  mission: string
  goal: string
  revision: number
  generation: number
  state: string
  opened: string
  forum: boolean
  held: number
  spent: number
  result: Stage
}
type Group = Record<Stage, number> & {
  withoutFollowUp?: number
  perDeliveryWithoutFollowUp?: number
  route: Route
  activity: Activity
  held: number
  spent: number
  perDelivery?: number
  items: Entry[]
}
type Summary = { scanned: number; more: boolean; excluded: number; now: string; groups: Group[] }
const keys = Object.keys(stages) as Stage[]

function Distribution({ group }: { group: Group }) {
  const total = group.items.length
  const delivered = group.initial + group.reentered
  const [picked, filter] = useState<Stage | 'withoutFollowUp' | ''>('')
  const stage = picked && group[picked] ? picked : ''
  const clean = stage === 'withoutFollowUp'
  const entries = group.items.filter((r) =>
    clean ? r.withoutFollowUp : !stage || r.result === stage,
  )
  const local = group.route === 'device' || group.route === 'practice'
  return (
    <>
      <section className="outcomePlot" aria-label="Delivery summary">
        <div className="outcomeFraction">
          <h2>
            <strong>{delivered}</strong> of {total} delivered
          </h2>
          <span>{Math.round((1000 * delivered) / total) / 10}%</span>
        </div>
        <p>{routes[group.route][1]}</p>
        <div className="outcomeSegments" aria-hidden="true">
          {keys.map((k) => group[k] > 0 && <i key={k} className={k} style={{ flex: group[k] }} />)}
        </div>
        <div className="outcomeFilters" role="group" aria-label="Filter by outcome">
          <button aria-pressed={!stage} onClick={() => filter('')}>
            All <strong>{total}</strong>
          </button>
          {keys.map(
            (k) =>
              group[k] > 0 && (
                <button key={k} aria-pressed={stage === k} onClick={() => filter(k)}>
                  <i className={k} />
                  {stages[k]} <strong>{group[k]}</strong>
                </button>
              ),
          )}
        </div>
        {group.withoutFollowUp != null && (
          <div className="outcomeFollow">
            <div>
              <strong>
                {group.withoutFollowUp} of {total}
              </strong>{' '}
              delivered without recorded follow-up
              <p>
                Initial run with no recorded limit decision, goal edit, clarification, resume or
                block.
              </p>
              {!local && group.withoutFollowUp > 0 && (
                <p>
                  {group.perDeliveryWithoutFollowUp != null
                    ? money(group.perDeliveryWithoutFollowUp) +
                      ' per such delivery across all attempts'
                    : 'Cost pending while charges are reserved.'}
                </p>
              )}
            </div>
            {group.withoutFollowUp > 0 && (
              <button
                type="button"
                aria-pressed={clean}
                onClick={() => filter(clean ? '' : 'withoutFollowUp')}
              >
                {clean ? 'Show all requests' : 'Show these deliveries'}
              </button>
            )}
          </div>
        )}
        <dl>
          <div>
            <dt>
              Spent across {total} {total === 1 ? 'request' : 'requests'}
            </dt>
            <dd>{money(group.spent)}</dd>
          </div>
          <div>
            <dt>Still reserved</dt>
            <dd>{money(group.held)}</dd>
          </div>
          <div>
            <dt>Spend per delivery</dt>
            <dd>
              {group.perDelivery != null ? money(group.perDelivery) : group.held ? 'Pending' : '—'}
            </dd>
          </div>
        </dl>
        <div className="outcomeActivity">
          <strong>Across this group</strong>
          <span>
            {touchSummary(group.activity) ||
              'No recorded decisions, goal edits, clarifications, resumes or blocks.'}
          </span>
          {group.activity.limited && (
            <small>Counts include only the latest 64 relevant events on a long mission.</small>
          )}
        </div>
        <details>
          <summary>
            How to read these numbers <ChevronDown size={15} aria-hidden />
          </summary>
          <p>
            Initial run means the original revision and execution period. It can include several
            edits, retries or approvals. A pause and resume counts as a restart.
          </p>
          <p>
            The follow-up count also requires a complete control history and no open charge on that
            delivery. Forum advice, read-only questions and help outside the harness are outside the
            count. Automatic edits and retries within the run are allowed.
          </p>
          <p>
            Limit decisions are separate from clarifications and goal edits. A team may block for a
            hard limit. Delivery time includes waits from the original start.
          </p>
          <p>
            Spend per delivery divides settled charges for this whole group, including unfinished
            and failed work, by the number delivered. It can change as work finishes. Open
            reservations delay the calculation.{' '}
            {local
              ? group.route === 'practice'
                ? 'Practice charges are simulated.'
                : 'Local computing costs are outside the ledger.'
              : 'The ledger uses workspace rates and excludes hosting.'}
          </p>
          <p>
            Held-back owner tests, merges and customer impact are outside these results. If a source
            is withdrawn, the affected change loses delivery credit and its charges stay in the
            total.
          </p>
        </details>
      </section>
      <section aria-label="Change requests" className="outcomeList">
        <div className="outcomeCaption">
          <h2>{clean ? 'Without recorded follow-up' : stage ? stages[stage] : 'All requests'}</h2>
          <span role="status">{entries.length} shown · Newest first</span>
        </div>
        {entries.map((r) => (
          <a key={r.mission} href={'#mission/' + r.mission}>
            <div className="outcomeGoal">
              <strong>{r.result === 'withheld' ? 'Withheld mission' : r.goal}</strong>
              <small>
                {date(r.opened)} · Rev {r.revision} · {r.forum ? 'Forum on' : 'Forum off'} ·{' '}
                {r.mission.slice(-7)}
              </small>
              {(r.delivered || touchSummary(r.activity)) && (
                <small>
                  {[
                    elapsed(r),
                    r.withoutFollowUp ? 'No recorded follow-up' : '',
                    touchSummary(r.activity),
                    r.activity.limited ? 'Partial history' : '',
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </small>
              )}
            </div>
            <div className="outcomeStage">
              <i className={r.result} />
              {r.result === 'initial' || r.result === 'reentered' || r.result === 'withheld'
                ? stages[r.result]
                : r.state === 'delivered'
                  ? 'No selected change'
                  : human(r.state)}
            </div>
            <div className="outcomeSpend">
              <span>{money(r.spent)}</span>
              {r.held > 0 && <small>{money(r.held)} reserved</small>}
            </div>
            <ArrowUpRight size={16} aria-hidden />
          </a>
        ))}
      </section>
    </>
  )
}

function PersonalOutcomes({ o }: { o: Overview }) {
  const [choice, choose] = useState<Route>()
  const [retry, refresh] = useState(0)
  const [loaded, show] = useState<{ page?: Summary; error?: string }>()
  useEffect(() => {
    const req = new AbortController()
    api<Summary>('/v1/outcomes', { signal: req.signal })
      .then((page) => {
        if (!req.signal.aborted) {
          show({ page })
          choose((prev) =>
            page.groups.some((g) => g.route === prev) ? prev : page.groups[0]?.route,
          )
        }
      })
      .catch((e) => {
        if (!req.signal.aborted) show({ error: errorText(e) })
      })
    return () => req.abort()
  }, [o.cursor, retry])
  const page = loaded?.page
  const group = page?.groups.find((g) => g.route === choice)
  return (
    <>
      {loaded?.error ? (
        <div role="alert">
          {loaded.error} <button onClick={() => refresh((n) => n + 1)}>Retry</button>
        </div>
      ) : !page ? (
        <p role="status">Checking your requests…</p>
      ) : (
        <>
          <div className="outcomeWindow">
            <span>
              {page.more ? 'Latest ' : ''}
              {page.scanned} {page.scanned === 1 ? 'mission' : 'missions'} reviewed ·{' '}
              {page.excluded} outside change work
            </span>
            <button
              className="plain"
              onClick={() => refresh((n) => n + 1)}
              title="Refresh outcomes"
              aria-label="Refresh outcomes"
            >
              <RefreshCw size={13} aria-hidden />
              {date(page.now)}
            </button>
          </div>
          {!group ? (
            <div className="outcomeEmpty">
              <ChartNoAxesCombined size={28} />
              <h2>No changes in this window</h2>
              <p>Ask a team for a verified change to see its progress and cost here.</p>
              <a href="#home">
                Start a mission <ArrowUpRight size={16} />
              </a>
            </div>
          ) : (
            <>
              <div role="group" className="outcomeRoutes" aria-label="Delivery route">
                {page.groups.map((g) => (
                  <button
                    key={g.route}
                    aria-pressed={choice === g.route}
                    onClick={() => choose(g.route)}
                  >
                    {routes[g.route][0]} <span>{g.items.length}</span>
                  </button>
                ))}
              </div>
              <Distribution key={group.route} group={group} />
            </>
          )}
        </>
      )}
    </>
  )
}

type WorkspaceTotals = Omit<Group, 'items' | 'withoutFollowUp'> & {
  started: number
  withoutFollowUp: number
  medianDeliveryMs?: number
}
type WorkspaceReport = {
  from: string
  until: string
  asOf: string
  window: string
  complete: boolean
  scanned: number
  excluded: number
  limit: number
  groups: WorkspaceTotals[]
}
const windows = [
  ['5m', '5 minutes'],
  ['1h', '1 hour'],
  ['24h', '24 hours'],
  ['7d', '7 days'],
  ['30d', '30 days'],
]
function WorkspaceResults({ o }: { o: Overview }) {
  const [period, choose] = useState('7d')
  const [anchor, pin] = useState('')
  const [revision, refresh] = useState(0)
  const [loaded, show] = useState<{ page?: WorkspaceReport; error?: string }>()
  useEffect(() => {
    const req = new AbortController()
    const q = new URLSearchParams({ window: period })
    if (anchor) q.set('until', anchor)
    api<WorkspaceReport>('/v1/workspace-outcomes?' + q.toString(), { signal: req.signal })
      .then((page) => {
        if (!req.signal.aborted) show({ page })
      })
      .catch((e) => {
        if (!req.signal.aborted) show({ error: errorText(e) })
      })
    return () => req.abort()
  }, [period, revision, anchor])
  const page = loaded?.page?.window === period ? loaded.page : undefined
  const retry = () => {
    show(undefined)
    refresh((n) => n + 1)
  }
  return (
    <>
      <div className="outcomeWindow workspaceWindow">
        <label>
          {anchor ? 'Window length' : 'Started in the last'}
          <select
            value={period}
            onChange={(e) => {
              show(undefined)
              pin('')
              choose(e.target.value)
            }}
          >
            {windows.map(([value, label]) => (
              <option key={value} value={value}>
                {label}
              </option>
            ))}
          </select>
        </label>
        <div className="workspaceActions">
          <button
            className="plain"
            aria-pressed={!!anchor}
            title="Keep the start and end dates when refreshing these outcomes"
            disabled={!page && !anchor}
            onClick={() => {
              if (anchor) {
                show(undefined)
                pin('')
              } else if (page) pin(page.until)
            }}
          >
            {anchor ? 'Dates fixed' : 'Fix dates'}
          </button>
          <button className="plain" onClick={retry} aria-label="Refresh workspace outcomes">
            <RefreshCw size={13} aria-hidden /> Refresh
          </button>
        </div>
      </div>
      {loaded?.error ? (
        <div role="alert">
          {loaded.error} <button onClick={retry}>Retry</button>
        </div>
      ) : !page ? (
        <p role="status">Checking starts in {o.workspace.name}…</p>
      ) : !page.complete ? (
        <div className="outcomeEmpty" role="status">
          <h2>More than {page.limit} starts</h2>
          <p>
            Totals are hidden because this window is incomplete.{' '}
            {period === '5m'
              ? 'Use the CLI to check an earlier window.'
              : 'Select a shorter interval.'}
          </p>
        </div>
      ) : (
        <>
          <p className="workspaceRange">
            {date(page.from)} – {date(page.until)} · {page.scanned} reviewed · {page.excluded}{' '}
            outside change work
          </p>
          {!page.groups.length ? (
            <div className="outcomeEmpty">
              <ChartNoAxesCombined size={28} />
              <h2>No changes started in this window</h2>
              <p>Choose another interval to check earlier starts.</p>
            </div>
          ) : (
            <section aria-label="Delivery totals by route" className="workspaceTotals">
              {page.groups.map((group) => (
                <WorkspaceRoute key={group.route} g={group} />
              ))}
              <p className="workspaceFoot">
                Each rate includes the full recorded cost so far for every start on that route,
                including stopped and unfinished work. A reservation keeps the rate pending.
                Reconcile provider statements before treating these amounts as final.
              </p>
              <p className="workspaceFoot">
                A delivery without follow-up used the original plan with no recorded approval,
                rejection, clarification, edit, resume or block. Help outside these controls is
                possible. Delivery time includes waiting and restarts.
              </p>
            </section>
          )}
        </>
      )}
    </>
  )
}

function WorkspaceRoute({ g }: { g: WorkspaceTotals }) {
  const delivered = g.initial + g.reentered
  const local = g.route === 'practice' || g.route === 'device'
  const cost = (amount?: number) => (g.held ? 'Pending' : amount == null ? '—' : money(amount))
  return (
    <article aria-label={routes[g.route][0]} className="workspaceRoute">
      <div className="outcomeFraction">
        <h2>{routes[g.route][0]}</h2>
        <span>
          {delivered} of {g.started} delivered
        </span>
      </div>
      <div className="outcomeSegments" aria-hidden>
        {(Object.keys(stages) as Stage[]).map(
          (k) => g[k] > 0 && <i key={k} className={k} style={{ flex: g[k] }} />,
        )}
      </div>
      <ul className="workspaceLegend">
        {(Object.keys(stages) as Stage[]).map(
          (k) =>
            g[k] > 0 && (
              <li key={k}>
                <i className={k} />
                {g[k]} {stages[k].toLowerCase()}
              </li>
            ),
        )}
      </ul>
      <dl>
        <div>
          <dt>Without follow-up</dt>
          <dd>
            {g.withoutFollowUp} of {g.started}
          </dd>
        </div>
        <div>
          <dt>Median delivery time</dt>
          <dd>
            {g.medianDeliveryMs == null ? '—' : timeSpan(Math.floor(g.medianDeliveryMs / 1000))}
          </dd>
        </div>
        {!local && (
          <>
            <div>
              <dt>Cost per delivery</dt>
              <dd>{cost(g.perDelivery)}</dd>
            </div>
            <div>
              <dt>Per delivery without follow‑up</dt>
              <dd>{cost(g.perDeliveryWithoutFollowUp)}</dd>
            </div>
          </>
        )}
      </dl>
      <p>
        {local ? routes[g.route][1] : money(g.spent) + ' recorded · ' + money(g.held) + ' reserved'}
      </p>
      {(touchSummary(g.activity) || g.activity.limited) && (
        <p>
          {g.activity.limited ? 'Partial activity counts · ' : ''}
          {touchSummary(g.activity)}
        </p>
      )}
    </article>
  )
}

export function Outcomes({ o }: { o: Overview }) {
  const [all, setAll] = useState(false)
  const admin = o.actor.role === 'admin'
  const workspace = all && admin
  return (
    <main className="page outcomes">
      <div className="pageTitle">
        <h1>Change outcomes</h1>
        <p>
          {workspace ? 'All owners' : 'Your requests'} in {o.workspace.name}. Each mission counts
          once, across all revisions.
        </p>
      </div>
      {admin && (
        <div role="group" aria-label="Whose changes" className="outcomeRoutes workspaceSwitch">
          <button aria-pressed={!workspace} onClick={() => setAll(false)}>
            My requests
          </button>
          <button aria-pressed={workspace} onClick={() => setAll(true)}>
            Entire workspace
          </button>
        </div>
      )}
      {workspace ? (
        <WorkspaceResults key={o.tenant + '/' + o.workspace.id + '/' + o.actor.id} o={o} />
      ) : (
        <PersonalOutcomes o={o} />
      )}
    </main>
  )
}
