import { useEffect, useState } from 'react'
import { ChevronRight, Clock3, RefreshCw, ShieldCheck } from 'lucide-react'
import { api, date, human, money, short } from './api'
import { Dialog } from './shared'
import { receiptKey, ReturnDownload } from './return-download'
import './recall.css'

type Attempt = {
  task: string
  attempt: string
  bill: string
  returnedAt?: string
  resolvedAt?: string
  resolution?: 'maximum' | 'worker'
}
export type Receipt = {
  mission: string
  revision: number
  generation: number
  previous?: number
  actor: string
  state: string
  startedAt: string
  lockedAt: string
  fencedAt: string
  assigned: number
  returned: number
  lastReturn?: string
  lastResolution?: string
  maximum: number
  earlierMissing: number
  unknownBills: number
  atRisk: number
  unknownEffects: number
  work: { revision: number; items: Attempt[]; next?: string }
}

function elapsed(r: Receipt, when: string) {
  const ms = Date.parse(when) - Date.parse(r.startedAt)
  if (!Number.isFinite(ms) || ms < 0) return 'Clock unavailable'
  if (ms === 0) return '< 1 ms'
  return ms < 1000
    ? ms + ' ms'
    : ms < 60_000
      ? (ms / 1000).toFixed(2) + ' s'
      : (ms / 60_000).toLocaleString(undefined, { maximumFractionDigits: 1 }) + ' min'
}

function pending(r: Receipt) {
  return !!(r.assigned - r.returned || r.earlierMissing || r.unknownBills || r.unknownEffects)
}
function useReceipt(id: string, gen: number, after: string, enabled: boolean) {
  const [retry, refresh] = useState(0)
  const [error, setError] = useState(false)
  const [data, show] = useState<Receipt>()
  useEffect(() => {
    if (!enabled) return
    const stop = new AbortController()
    let timer: number | undefined
    let polls = 0
    setError(false)
    show(undefined)
    const params = new URLSearchParams({ generation: String(gen) })
    if (after) params.set('after', after)
    async function load() {
      try {
        const r = await api<Receipt>(
          '/v1/missions/' + encodeURIComponent(id) + '/recall?' + params,
          { signal: stop.signal },
        )
        if (stop.signal.aborted) return
        if (r.mission !== id || r.generation !== gen) throw new Error()
        show(r)
        if (pending(r)) timer = window.setTimeout(load, ++polls <= 10 ? 1500 : 15000)
      } catch {
        if (!stop.signal.aborted) {
          show(undefined)
          setError(true)
        }
      }
    }
    void load()
    return () => {
      stop.abort()
      window.clearTimeout(timer)
    }
  }, [id, gen, after, retry, enabled])
  return { data, error, again: () => refresh((n) => n + 1) }
}

function status(r: Receipt) {
  const parts = [
    r.assigned
      ? `${r.returned.toLocaleString()} of ${r.assigned.toLocaleString()} worker returns confirmed`
      : 'No workers assigned at this stop',
  ]
  if (r.earlierMissing) parts.push(r.earlierMissing.toLocaleString() + ' earlier unconfirmed')
  if (r.unknownBills) parts.push(money(r.atRisk) + ' held for review')
  if (r.unknownEffects) parts.push('GitHub status unknown')
  return parts.join(' · ')
}

export function StopReceipt({ id, last }: { id: string; last: number }) {
  const [show, open] = useState(false)
  const { data: r, error, again } = useReceipt(id, last, '', !show)
  const waiting = !r || pending(r)
  return (
    <>
      <aside
        className={'recallStrip' + (waiting ? ' pending' : '')}
        aria-label="Last admission closure"
      >
        {waiting ? <Clock3 size={16} /> : <ShieldCheck size={16} />}
        <span role="status">
          {r ? status(r) : error ? 'Stop receipt unavailable' : 'Checking worker returns…'}
        </span>
        {error ? (
          <button onClick={again}>Retry</button>
        ) : (
          <button onClick={() => open(true)}>
            Stop receipt <ChevronRight size={14} />
          </button>
        )}
      </aside>
      {show && (
        <Dialog title="Stop receipt" close={() => open(false)}>
          <Stops id={id} last={last} />
        </Dialog>
      )}
    </>
  )
}

function Stops({ id, last }: { id: string; last: number }) {
  const [gen, choose] = useState(last)
  const [cursors, setCursors] = useState([''])
  const after = cursors.at(-1) ?? ''
  function go(value: number) {
    choose(value)
    setCursors([''])
  }
  return (
    <ReceiptPage
      key={gen + '/' + after}
      {...{ id, gen, last, after, go }}
      previous={() => setCursors((c) => c.slice(0, -1))}
      next={(token) => setCursors((c) => [...c, token])}
    />
  )
}

function ReceiptPage({
  id,
  gen,
  last,
  after,
  go,
  previous,
  next,
}: {
  id: string
  gen: number
  last: number
  after: string
  go: (n: number) => void
  previous: () => void
  next: (token: string) => void
}) {
  const [unavailable, block] = useState(false)
  const { data: r, error, again } = useReceipt(id, gen, after, !unavailable)
  if (unavailable)
    return (
      <p role="alert">
        Could not verify the whole receipt. No file was saved.{' '}
        <button
          onClick={() => {
            block(false)
            again()
          }}
        >
          Reload receipt
        </button>
      </p>
    )
  if (!r)
    return error ? (
      <p role="alert">
        Stop receipt unavailable. <button onClick={again}>Retry</button>{' '}
        {gen !== last && <button onClick={() => go(last)}>Latest stop</button>}
      </p>
    ) : (
      <p role="status">Loading receipt…</p>
    )
  return (
    <section className="recallBody">
      <div className="row spread">
        <div>
          <strong>
            {human(r.state)} · Rev {r.revision}
          </strong>
          <p>
            {date(r.startedAt)} · {r.actor} · Generation {gen}
          </p>
        </div>
        <button className="icon" aria-label="Refresh receipt" onClick={again}>
          <RefreshCw size={15} />
        </button>
      </div>
      <div className="recallNumbers">
        <div>
          Admission closed<strong title={r.fencedAt}>{elapsed(r, r.fencedAt)}</strong>
        </div>
        <div>
          Worker returns
          <strong>
            {r.returned.toLocaleString()} / {r.assigned.toLocaleString()}
          </strong>
        </div>
        <div>
          Last return
          <strong title={r.lastReturn}>{r.lastReturn ? elapsed(r, r.lastReturn) : '—'}</strong>
        </div>
      </div>
      <p>
        Times start when the database transaction began. The service recorded the stop before
        commit. A return confirms that the local worker finished its call. A provider may still be
        processing it.
      </p>
      {r.returned < r.assigned && (
        <strong role="status">
          {(r.assigned - r.returned).toLocaleString()} unconfirmed at this stop
        </strong>
      )}
      {r.earlierMissing > 0 && (
        <strong>{r.earlierMissing.toLocaleString()} unconfirmed at earlier stops</strong>
      )}
      <section className="recallCosts">
        <strong>Current mission liabilities</strong>
        <p>
          {r.unknownBills
            ? r.unknownBills.toLocaleString() + ' unresolved charges · up to ' + money(r.atRisk)
            : 'No unresolved charges'}
        </p>
        <p>
          {r.unknownEffects
            ? r.unknownEffects.toLocaleString() + ' GitHub actions awaiting confirmation'
            : 'No unknown GitHub actions'}
        </p>
        {r.lastResolution && (
          <p>Last charge resolved for this stop after {elapsed(r, r.lastResolution)}.</p>
        )}
        {r.maximum > 0 && (
          <p>A reviewer accepted the maximum charge for {r.maximum.toLocaleString()} attempts.</p>
        )}
      </section>
      <ReturnDownload key={receiptKey(r)} receipt={r} failed={() => block(true)} />
      {(!!r.previous || gen !== last) && (
        <div className="row spread">
          {r.previous && <button onClick={() => go(r.previous!)}>Earlier stop</button>}
          {gen !== last && <button onClick={() => go(last)}>Latest stop</button>}
        </div>
      )}
      {r.assigned > 0 ? (
        <details className="recallAttempts">
          <summary>Individual returns</summary>
          {r.work.items.map((w) => (
            <details key={w.attempt}>
              <summary>
                <span>{short(w.task)}</span>
                <strong>{w.returnedAt ? elapsed(r, w.returnedAt) : 'Unconfirmed'}</strong>
              </summary>
              <p>{w.task}</p>
              <p>{w.attempt}</p>
              <p>{w.returnedAt ? 'Return at ' + w.returnedAt : 'No worker confirmation'}</p>
              <p>
                Charge · {human(w.bill)}
                {w.resolution === 'maximum'
                  ? ' · maximum accepted'
                  : w.resolution === 'worker'
                    ? ' · worker receipt'
                    : ''}
                {w.resolvedAt && ' after ' + elapsed(r, w.resolvedAt)}
              </p>
            </details>
          ))}
          <div className="row spread">
            {after && <button onClick={previous}>Previous returns</button>}
            {r.work.next && <button onClick={() => next(r.work.next!)}>Next returns</button>}
          </div>
        </details>
      ) : (
        <p>No workers held a lease at this stop.</p>
      )}
    </section>
  )
}
