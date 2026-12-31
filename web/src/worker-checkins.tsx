import { useEffect, useState } from 'react'
import { RefreshCw, Server } from 'lucide-react'
import { api, errorText, short } from './api'
import { Dialog } from './shared'

type Checkin = {
  processRole?: 'tasks' | 'publisher'
  executor: string
  poolTag: string
  seen: string
  shared: boolean
  slots: number
  assigned: number
  recent: boolean
}
type Fleet = {
  demand?: {
    running: number
    publishing: number
    cap: number
    taskGap: boolean
    publisherGap: boolean
  }
  separatePublisher?: boolean
  publisherSlots?: number
  at: string
  windowSeconds: number
  recent: number
  quiet: number
  exclusiveSlots: number
  sharedSlots: number
  assigned: number
  items: Checkin[]
  next?: string
}

function stamp(when: string) {
  return new Date(when).toLocaleTimeString()
}

function CheckinNotice({ samples }: { samples: Fleet }) {
  const d = samples.demand
  if (d?.taskGap || d?.publisherGap) {
    const affected = (n: number, stage: string) => {
      const count = n === d.cap ? `At least ${n}` : n.toLocaleString()
      return `${count} ${n === 1 ? 'mission needs' : 'missions need'} ${stage}.`
    }
    return (
      <div role="status" className="checkinGap">
        {d.taskGap && <strong>{affected(d.running, 'a task worker')}</strong>}
        {d.publisherGap && <strong>{affected(d.publishing, 'a publisher')}</strong>}
        {!samples.recent
          ? `No worker checked in within ${samples.windowSeconds} seconds.`
          : d.taskGap
            ? 'No recent task worker report.'
            : 'No recent publisher report.'}{' '}
        Check process startup and database access.{' '}
        {d.publisherGap && 'Check the publisher’s private test files before restarting it.'}
      </div>
    )
  }
  if (!samples.recent)
    return (
      <p role="status">
        No worker checked in within {samples.windowSeconds} seconds.{' '}
        {d
          ? 'No missions are running or publishing.'
          : 'Queued work may be waiting for a worker or a database connection.'}
      </p>
    )
  if (samples.separatePublisher && !samples.publisherSlots)
    return (
      <p role="status">No recent publisher report. New publication requests may have to wait.</p>
    )
  if (samples.separatePublisher && !samples.exclusiveSlots)
    return (
      <p role="status">No recent task worker report. A publisher cannot start or finish tasks.</p>
    )
  return null
}

export function WorkerCheckins() {
  const [active, open] = useState(false)
  const [trail, move] = useState<string[]>([])
  const [version, refresh] = useState(0)
  const [samples, show] = useState<Fleet>()
  const [error, warn] = useState('')
  const after = trail.at(-1) || ''
  useEffect(() => {
    let stopped = false
    let pending: AbortController | undefined
    let timer: number | undefined
    async function load() {
      const request = new AbortController()
      pending = request
      const timeout = window.setTimeout(() => request.abort(), 6000)
      try {
        const value = await api<Fleet>('/v1/fleet?after=' + encodeURIComponent(after), {
          signal: request.signal,
        })
        if (stopped || request !== pending) return
        if (!Array.isArray(value.items)) throw new Error('Invalid check-in response.')
        show(value)
        warn('')
      } catch (e) {
        if (stopped || request !== pending) return
        show(undefined)
        warn(request.signal.aborted ? 'Check-ins timed out.' : errorText(e))
      } finally {
        window.clearTimeout(timeout)
        if (!stopped && request === pending) timer = window.setTimeout(load, 10000)
      }
    }
    function stop() {
      window.clearTimeout(timer)
      pending?.abort()
      pending = undefined
    }
    function visible() {
      stop()
      show(undefined)
      if (!document.hidden) void load()
    }
    visible()
    document.addEventListener('visibilitychange', visible)
    return () => {
      stopped = true
      stop()
      document.removeEventListener('visibilitychange', visible)
    }
  }, [after, version])
  const controls = (
    <button
      className="plain"
      aria-label="Refresh worker check-ins"
      onClick={() => refresh((v) => v + 1)}
    >
      <RefreshCw size={15} />
      Refresh
    </button>
  )
  const state = error ? (
    <p role="alert">{error}</p>
  ) : !samples ? (
    <p>Checking worker processes…</p>
  ) : null
  return (
    <section className="card fleet" aria-label="Worker check-ins">
      <div className="row spread">
        <h3>
          <Server size={17} />
          Worker check-ins
        </h3>
        {controls}
      </div>
      {state}
      {samples && (
        <>
          <div className="checkinMetrics">
            <div>
              <strong>{samples.recent.toLocaleString()}</strong>
              <small>Recent processes</small>
            </div>
            <div>
              <strong>{samples.exclusiveSlots.toLocaleString()}</strong>
              <small>{samples.separatePublisher ? 'Task slots' : 'Workspace slots'}</small>
            </div>
            <div>
              <strong>
                {(samples.separatePublisher
                  ? samples.publisherSlots || 0
                  : samples.sharedSlots
                ).toLocaleString()}
              </strong>
              <small>{samples.separatePublisher ? 'Publisher slots' : 'Shared slots'}</small>
            </div>
            <div>
              <strong>{samples.assigned.toLocaleString()}</strong>
              <small>Assigned here</small>
            </div>
          </div>
          <CheckinNotice samples={samples} />
          <p>
            Reports from the {samples.windowSeconds} seconds before {stamp(samples.at)}.{' '}
            {samples.separatePublisher
              ? 'Task workers and publishers report independently.'
              : 'Other workspaces can use shared slots.'}{' '}
            Assigned work includes planning and publication. See mission activity for measured
            overlap.
          </p>
          <div className="row spread">
            <small>{samples.quiet} quiet in the last ten minutes</small>
            <button onClick={() => open(true)}>Inspect check-ins</button>
          </div>
        </>
      )}
      {active && (
        <Dialog
          title="Process check-ins"
          close={() => {
            open(false)
            move([])
          }}
        >
          <div className="workerProcesses">
            <div className="row spread">
              <strong>{samples ? 'As of ' + stamp(samples.at) : 'Worker processes'}</strong>
              {controls}
            </div>
            <p>
              Match a process ID to its attempts in a mission’s activity. A recent report can
              outlive a stopped process or a revoked login. Quiet processes no longer count toward
              the totals.
            </p>
            {state}
            {samples?.items.map((w) => (
              <details key={w.executor} className="artifact">
                <summary>
                  <strong>{short(w.executor)}</strong>
                  <small>
                    {w.recent ? 'Recent' : 'Quiet'} · {stamp(w.seen)}
                  </small>
                </summary>
                <div className="kv">
                  <span>Process</span>
                  <code>{w.executor}</code>
                  <span>Database</span>
                  <code>{w.poolTag === 'shared' ? 'Shared login' : w.poolTag}</code>
                  {w.processRole && (
                    <>
                      <span>Process</span>
                      <strong>{w.processRole === 'publisher' ? 'Publisher' : 'Task worker'}</strong>
                    </>
                  )}
                  <span>Slots</span>
                  <strong>
                    {w.slots} · {w.shared ? 'Shared' : 'Workspace only'}
                  </strong>
                  <span>Assigned here</span>
                  <strong>{w.assigned}</strong>
                  <span>Last report</span>
                  <time dateTime={w.seen}>{new Date(w.seen).toLocaleString()}</time>
                </div>
              </details>
            ))}
            {samples && samples.items.length === 0 && <p>No reports on this page.</p>}
            {(trail.length > 0 || samples?.next) && (
              <div className="row spread pageControls">
                <button disabled={!trail.length} onClick={() => move(trail.slice(0, -1))}>
                  Previous
                </button>
                <button
                  disabled={!samples?.next}
                  onClick={() => samples?.next && move([...trail, samples.next])}
                >
                  Next
                </button>
              </div>
            )}
          </div>
        </Dialog>
      )}
    </section>
  )
}
