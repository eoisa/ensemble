import { useState, useRef, useEffect } from 'react'
import { Activity } from 'lucide-react'
import { api, type Mission } from './api'
import './matrix-pace.css'

type Supply = {
  plan: string
  phase: 'scheduled' | 'counting'
  open: number
  target: number
  shortBy: number
}

type Pace = {
  supply?: Supply
  pools?: Pools
  mission: string
  revision: number
  generation: number
  at: string
  jobSeconds: number
  jobs: number
  graded: number
  unassigned: number
  expired: number
  unexpired: number
  noPage: number
  assessed: number
  behind: number
  pastBudget: number
  oldestMillis: number
  progress?: { p10: number; p50: number; p90: number }
}
const percent = (n: number) => (n / 100).toFixed(2) + '%'
const count = (n: number) => n.toLocaleString()

type PoolRow = {
  tag?: string
  unexpired: number
  expired: number
  expiring: number
  firstDueMillis?: number
  noPage: number
  assessed: number
  behind: number
  p50?: number
}
type Pools = {
  count: number
  expiring: number
  seconds: number
  rows: PoolRow[]
  other?: PoolRow
}

function consistentPools(p: Pace, grouped: boolean) {
  const d = p.pools
  if (!grouped) return d === undefined
  if (
    !d ||
    !Number.isSafeInteger(d.count) ||
    d.count < 0 ||
    d.seconds !== 10 ||
    d.expiring < 0 ||
    d.rows.length !== Math.min(d.count, 32) ||
    Boolean(d.other) !== d.count > 32 ||
    d.other?.tag !== undefined
  )
    return false
  const keys = ['unexpired', 'expired', 'noPage', 'assessed', 'behind'] as const
  const tags = new Set<string>()
  for (const row of d.rows) {
    if (
      !row.tag ||
      !/^(?:shared|legacy|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$/.test(
        row.tag,
      ) ||
      tags.has(row.tag)
    )
      return false
    tags.add(row.tag)
  }
  const rows = d.other ? [...d.rows, d.other] : d.rows
  return (
    rows.every(
      (row) =>
        keys.every((k) => Number.isSafeInteger(row[k]) && row[k] >= 0) &&
        row.unexpired + row.expired > 0 &&
        Number.isSafeInteger(row.expiring) &&
        row.expiring >= 0 &&
        row.expiring <= row.unexpired &&
        (row.firstDueMillis === undefined ||
          (row.expiring > 0 &&
            Number.isSafeInteger(row.firstDueMillis) &&
            row.firstDueMillis >= 0 &&
            row.firstDueMillis <= d.seconds * 1000)) &&
        row.assessed <= row.unexpired &&
        row.noPage <= row.unexpired &&
        row.behind <= row.assessed &&
        (row.unexpired === 0
          ? row.p50 === undefined
          : row.p50 !== undefined &&
            Number.isSafeInteger(row.p50) &&
            row.p50 >= 0 &&
            row.p50 <= 10000),
    ) &&
    keys.every((k) => rows.reduce((n, r) => n + r[k], 0) === p[k]) &&
    rows.reduce((n, r) => n + r.expiring, 0) === d.expiring
  )
}

function millis(n: number) {
  return n === 0 ? 'under 1 ms' : count(n) + ' ms'
}

function PoolRows({ data }: { data: Pools }) {
  if (!data.count) return <p>No assignments currently have a lease.</p>
  const visible = data.other ? [...data.rows, data.other] : data.rows
  return (
    <section className="poolReadings" aria-label="Pace by pool">
      <strong>
        {count(data.count)} {data.count === 1 ? 'pool' : 'pools'} · {count(data.expiring)} leases
        due within {data.seconds}s
      </strong>
      <p>
        A renewal can still arrive. The median includes jobs with no progress and excludes expired
        leases.
      </p>
      <ul>
        {visible.map((r) => (
          <li key={r.tag ?? 'other'}>
            <div className="row spread">
              <code>
                {r.tag === 'shared'
                  ? 'Shared pool'
                  : r.tag === 'legacy'
                    ? 'No recorded pool'
                    : (r.tag ?? 'Other pools (' + count(data.count - data.rows.length) + ')')}
              </code>
              <strong>
                {r.p50 === undefined ? 'No current median' : percent(r.p50) + ' median'}
              </strong>
            </div>
            <div className="poolMarks">
              <span>{count(r.unexpired)} unexpired</span>
              <span>{count(r.noPage)} without a page</span>
              <span data-risk={r.behind > 0}>
                {r.assessed
                  ? count(r.behind) + ' of ' + count(r.assessed) + ' behind'
                  : 'Too early to assess'}
              </span>
              <span data-risk={r.expiring > 0}>{count(r.expiring)} due soon</span>
              {r.firstDueMillis !== undefined && (
                <span>First due in {millis(r.firstDueMillis)} at sampling</span>
              )}
              <span data-risk={r.expired > 0}>{count(r.expired)} expired</span>
            </div>
          </li>
        ))}
      </ul>
      <p>
        Expired leases come first, followed by those due soon and jobs behind pace. A pool may run
        several processes. Lease counts alone do not measure active workers.
      </p>
    </section>
  )
}

function consistentSupply(m: Mission, r: Pace) {
  const s = r.supply
  if (s === undefined) return true
  const p = m.measurement
  if (
    !s ||
    !p ||
    !p.id ||
    s.plan !== p.id ||
    p.revision !== m.revision ||
    p.generation !== m.generation ||
    s.target !== p.target ||
    !Number.isSafeInteger(s.target) ||
    s.target < 1 ||
    s.open !== r.jobs - r.graded ||
    s.shortBy !== Math.max(0, s.target - s.open)
  )
    return false
  // The service retains nanoseconds. Allow either side of a boundary only
  // within the same millisecond, and never rely on the operator's clock.
  const at = Date.parse(r.at)
  const start = Date.parse(p.created) + p.afterSeconds * 1000
  const end = start + p.durationSeconds * 1000
  return (
    Date.parse(p.created) === Date.parse(m.created) &&
    ((s.phase === 'scheduled' && at <= start) ||
      (s.phase === 'counting' && at >= start && at <= end))
  )
}

function JobSupply({ sample: s }: { sample: Supply }) {
  const margin = s.open - s.target
  return (
    <div className="jobSupply" role="status" data-low={margin <= 0}>
      <strong>
        {s.shortBy > 0
          ? 'Too few jobs left for the target'
          : margin === 0
            ? 'Every remaining job is needed'
            : 'Jobs available for the target'}
      </strong>
      <p>
        At most {count(s.open)} {s.open === 1 ? 'job remains' : 'jobs remain'} for a target of{' '}
        {count(s.target)} active {s.target === 1 ? 'worker' : 'workers'}.{' '}
        {s.shortBy > 0
          ? `The run is short by at least ${count(s.shortBy)} ${s.shortBy === 1 ? 'job' : 'jobs'}.`
          : margin === 0
            ? 'The next grade takes the run below that limit.'
            : `Up to ${count(margin)} more ${margin === 1 ? 'job can' : 'jobs can'} finish before every remaining job is needed.`}
      </p>
      <p>
        {s.phase === 'scheduled' ? 'Before measurement.' : 'During measurement.'} This upper bound
        includes queued and expired work. Active workers require verified progress.
      </p>
    </div>
  )
}

async function readPace(m: Mission, grouped: boolean, signal: AbortSignal) {
  const began = performance.now()
  const wall = Date.now()
  const r = await api<Pace>('/v1/missions/' + m.id + '/pace' + (grouped ? '?pools=1' : ''), {
    signal,
  })
  if (
    r.mission !== m.id ||
    r.revision !== m.revision ||
    r.generation !== m.generation ||
    !Number.isFinite(Date.parse(r.at)) ||
    r.jobs !== m.corpus?.jobs ||
    r.jobSeconds !== m.corpus?.jobSeconds ||
    ![r.graded, r.unassigned, r.expired, r.unexpired, r.noPage, r.behind, r.assessed].every(
      (n) => Number.isSafeInteger(n) && n >= 0,
    ) ||
    r.graded + r.unassigned + r.expired + r.unexpired !== r.jobs ||
    r.behind > r.assessed ||
    r.assessed > r.unexpired ||
    r.noPage > r.unexpired ||
    !consistentSupply(m, r) ||
    !consistentPools(r, grouped)
  )
    throw Error()
  // A local clock can pause during device sleep. Use the longer elapsed
  // measurement. Never compare the server timestamp to a client wall clock.
  const readMillis = Math.ceil(Math.max(0, performance.now() - began, Date.now() - wall))
  return { ...r, readMillis }
}

type Warning = Pick<Pace, 'at' | 'expired'> & {
  expiring: number
  affected: string[]
  readMillis: number
  firstDueMillis?: number
}

function deadlineSignal(p: Pace & { readMillis: number }): Warning | undefined {
  const pools = p.pools
  if (!pools || (!p.expired && !pools.expiring)) return
  const rows = pools.other ? [...pools.rows, pools.other] : pools.rows
  // Older services may omit the timing. A partial set of deadlines
  // cannot establish which lease came first.
  const due = rows.filter((row) => row.expiring > 0).map((row) => row.firstDueMillis)
  const firstDueMillis =
    due.length && due.every((v): v is number => v !== undefined) ? Math.min(...due) : undefined
  return {
    at: p.at,
    readMillis: p.readMillis,
    firstDueMillis,
    expired: p.expired,
    expiring: pools.expiring,
    affected: rows.filter((r) => r.expiring || r.expired).map((r) => r.tag ?? 'other pools'),
  }
}

function DeadlineNotice({ signal, current }: { signal: Warning; current: boolean }) {
  return (
    <div className="deadlineNotice" data-current={current}>
      <strong>
        {current ? 'Lease warning' : 'Last lease warning'} ·{' '}
        {new Date(signal.at).toLocaleTimeString()}
      </strong>
      <p role="status">
        {count(signal.expiring)} due within 10 seconds · {count(signal.expired)} expired at this
        reading.
        {signal.expiring > 0 &&
          (signal.firstDueMillis === undefined ? (
            ' First expiry time unavailable.'
          ) : (
            <>
              {' '}
              The first lease was due in {millis(signal.firstDueMillis)} when sampled. This reading
              took {millis(signal.readMillis)}.
              {signal.readMillis >= signal.firstDueMillis && (
                <strong> The first deadline may have passed before this arrived.</strong>
              )}
            </>
          ))}
      </p>
      <details>
        <summary>Which pools were affected?</summary>
        <ul>
          {signal.affected.map((name) => (
            <li key={name}>
              <code>{name}</code>
            </li>
          ))}
        </ul>
      </details>
    </div>
  )
}

export function MatrixPace({ m, canAudit }: { m: Mission; canAudit: boolean }) {
  const [result, display] = useState<Pace>()
  const [error, warn] = useState('')
  const [loading, busy] = useState(false)
  const [watching, watch] = useState(false)
  const [notice, explain] = useState('')
  const [lastSignal, remember] = useState<Warning>()
  const latest = useRef(0)
  const request = useRef<AbortController | undefined>(undefined)
  useEffect(() => () => request.current?.abort(), [])
  async function check(grouped: boolean) {
    request.current?.abort()
    const controller = new AbortController()
    request.current = controller
    busy(true)
    warn('')
    explain('')
    display(undefined)
    remember(undefined)
    try {
      const r = await readPace(m, grouped, controller.signal)
      if (!controller.signal.aborted) {
        latest.current = Date.parse(r.at)
        display(r)
        remember(deadlineSignal(r))
      }
    } catch {
      if (!controller.signal.aborted)
        warn('This sample is unavailable. Check the latest mission state.')
    } finally {
      if (!controller.signal.aborted) busy(false)
    }
  }

  // The parent keys this panel to the mission, revision, generation and user.
  // Streaming overview updates on the same mission must not restart this clock.
  const source = useRef(m)
  useEffect(() => {
    if (!watching || !canAudit) return
    let stopped = false
    let next: number | undefined
    let timeout: number | undefined
    let deadline: number | undefined
    const begin = performance.now()
    const max = 30 * 60 * 1000
    function cleanup() {
      stopped = true
      window.clearTimeout(next)
      window.clearTimeout(timeout)
      window.clearTimeout(deadline)
      request.current?.abort()
      document.removeEventListener('visibilitychange', hidden)
      window.removeEventListener('pagehide', hidden)
    }
    function finish(reason: string, clear = false) {
      if (stopped) return
      cleanup()
      watch(false)
      explain(reason)
      if (clear) {
        display(undefined)
        remember(undefined)
      }
    }
    function hidden() {
      finish('Pool watch stopped when you left this view.', true)
    }
    function done() {
      finish('The 30-minute pool watch ended.')
    }
    async function read() {
      if (stopped) return
      if (document.hidden) return hidden()
      if (performance.now() - begin >= max) return done()
      const controller = new AbortController()
      request.current = controller
      timeout = window.setTimeout(
        () => finish('Pool watch stopped because a reading took 10 seconds.', true),
        10000,
      )
      try {
        const sample = await readPace(source.current, true, controller.signal)
        if (stopped || controller.signal.aborted) return
        window.clearTimeout(timeout)
        if (document.hidden) return hidden()
        if (performance.now() - begin >= max) return done()
        // The first reading after starting or resuming must also advance
        // beyond the last staff observation already on screen.
        if (Date.parse(sample.at) <= latest.current) throw Error()
        latest.current = Date.parse(sample.at)
        display(sample)
        const signal = deadlineSignal(sample)
        if (signal) remember(signal)
        if (sample.graded === sample.jobs) return finish('Pool watch ended. All jobs have a grade.')
        next = window.setTimeout(read, 5000)
      } catch {
        if (controller.signal.aborted) return
        finish('Pool watch stopped. A current sample is unavailable.', true)
      }
    }
    if (document.hidden) {
      hidden()
      return
    }
    document.addEventListener('visibilitychange', hidden)
    window.addEventListener('pagehide', hidden)
    deadline = window.setTimeout(done, max)
    void read()
    return cleanup
  }, [watching, canAudit])

  return (
    <section className="matrixPace" aria-label="Job pace">
      <div className="paceActions">
        <button
          type="button"
          className="plain"
          disabled={loading || watching}
          onClick={() => void check(canAudit && !!result?.pools)}
        >
          <Activity size={15} />
          {loading ? 'Checking…' : result ? 'Refresh job pace' : 'Check job pace'}
        </button>
        {canAudit && result?.pools && (
          <button
            type="button"
            className="plain"
            disabled={loading}
            onClick={() => {
              if (watching) {
                request.current?.abort()
                watch(false)
                explain('Pool watch stopped. The last sample is shown below.')
              } else {
                explain('')
                watch(true)
              }
            }}
          >
            {watching ? 'Stop watching' : 'Watch pools'}
          </button>
        )}
      </div>
      {canAudit && result?.pools && !notice && (
        <p className="paceHint">
          {watching
            ? 'Watching while this tab is visible. The next check starts five seconds after each response.'
            : 'Watch every five seconds for up to 30 minutes while this tab is visible.'}
        </p>
      )}
      {notice && (
        <p role="status" className="paceHint">
          {notice}
        </p>
      )}
      {canAudit && lastSignal && result && (
        <DeadlineNotice signal={lastSignal} current={lastSignal.at === result.at} />
      )}
      {error && <p role="status">{error}</p>}
      {result && (
        <div className="paceSample">
          <div className="row spread">
            <strong role="status">
              {result.assessed
                ? count(result.behind) +
                  ' of ' +
                  count(result.assessed) +
                  ' assessed jobs behind pace'
                : 'Too early to assess pace'}
            </strong>
            <small>As of {new Date(result.at).toLocaleTimeString()}</small>
          </div>
          {result.supply && <JobSupply sample={result.supply} />}
          <div className="paceFigures">
            <div>
              <span>Median progress</span>
              <strong>{result.progress ? percent(result.progress.p50) : '—'}</strong>
            </div>
            <div>
              <span>Without a page</span>
              <strong>{count(result.noPage)}</strong>
            </div>
            <div>
              <span>Expired leases</span>
              <strong>{count(result.expired)}</strong>
            </div>
          </div>
          <p>
            {count(result.unexpired)} unexpired{' '}
            {result.unexpired === 1 ? 'assignment' : 'assignments'} · {count(result.graded)} graded
            · {count(result.unassigned)} unassigned
          </p>
          <p>
            Each attempt has {count(result.jobSeconds)} seconds.
            {result.unexpired > 0 && (
              <>
                {' '}
                The oldest unexpired assignment was issued{' '}
                {count(Math.floor(result.oldestMillis / 1000))} seconds ago.
              </>
            )}
          </p>
          {result.pastBudget > 0 && (
            <p>
              {count(result.pastBudget)} assignments have reached the time allowance since issue.
              The worker starts its own clock later.
            </p>
          )}
          {canAudit &&
            (result.pools ? (
              <PoolRows data={result.pools} />
            ) : (
              <button
                className="plain showPacePools"
                type="button"
                onClick={() => void check(true)}
              >
                Compare worker pools
              </button>
            ))}
          <details>
            <summary>How to read this estimate</summary>
            {result.progress && (
              <p>
                Reported progress at the 10th and 90th percentiles was{' '}
                {percent(result.progress.p10)} and {percent(result.progress.p90)}.
              </p>
            )}
            <p>
              We compare reported cases with time since issue after one quarter of the allowance and
              at least 30 seconds. We allow a 10-second reporting delay and one more page. Jobs with
              a single page are excluded from this comparison.
            </p>
            <p>
              Jobs can speed up or slow down. Only completed grades and verified intervals count
              toward results and activity. Refresh to see a new sample.
            </p>
          </details>
        </div>
      )}
    </section>
  )
}
