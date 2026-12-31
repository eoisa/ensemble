import { useEffect, useState } from 'react'
import { ChevronRight, RefreshCw } from 'lucide-react'
import { api, errorText, human, money, time } from './api'
import type { Forecast, Mission } from './api'

function n(v: number) {
  return v.toLocaleString()
}

export function AccountLimits({ routes }: { routes: Forecast['routes'] }) {
  return (
    <>
      {routes?.map((r) => (
        <div className="pool" key={r.role}>
          <strong>
            {human(r.role)} · Pool {r.pool}
          </strong>
          <div>
            {r.provider} · Up to {money(r.price)} per call · {n(r.tokens)} tokens reserved per call
          </div>
          {r.review ? (
            <div>Administrator review required in Workspace.</div>
          ) : (
            r.retryAt && <div>Provider wait until {new Date(r.retryAt).toLocaleString()}.</div>
          )}
          <div>
            {n(r.concurrentLeft)} concurrent slots free · {n(r.requestsLeft)} requests and{' '}
            {n(r.tokensLeft)} tokens left in the rolling minute
          </div>
        </div>
      ))}
      {routes && <div>Roles in the same pool share its limits.</div>}
    </>
  )
}

export function CapacityPreview({ f, proposed = false }: { f: Forecast; proposed?: boolean }) {
  const limits = [
    f.budgetLimited && n(f.budgetLimited) + ' limited by budget',
    f.rateLimited && n(f.rateLimited) + ' limited by account or call caps',
    f.retryLimited && n(f.retryLimited) + ' blocked by the matrix retry allowance',
    f.unpriced && n(f.unpriced) + ' without an available price',
  ].filter(Boolean)
  return (
    <section className="capacity" aria-label={proposed ? 'Proposed capacity' : 'Current capacity'}>
      <div>
        <strong>{n(f.slots)} slots</strong> · {n(f.free)} free ·{' '}
        <strong>{money(f.available)} available</strong>
      </div>
      {f.considered > 0 ? (
        <div>
          {n(f.fits)} of the next {n(f.considered)} assignments fit. They would reserve up to{' '}
          {money(f.reserve)}.
        </div>
      ) : (
        <div>
          {f.ready > 0 && !f.free
            ? 'No free slots in this snapshot.'
            : 'No assignments to admit now.'}
        </div>
      )}
      {limits.length > 0 && <div>{limits.join(' · ')}</div>}
      {f.state !== 'running' && (
        <div>
          {human(f.state)} at {time(f.at)}.{' '}
          {proposed ? 'Approval alone will not start work.' : 'There is no new dispatch.'}
        </div>
      )}
      <details>
        <summary className="row">
          <ChevronRight size={14} /> Limits at {time(f.at)}
        </summary>
        <div>Budget left after charges and holds</div>
        <div>
          Mission {money(f.remaining)} · Workspace {money(f.workspaceRemaining)}
        </div>
        <AccountLimits routes={f.routes} />
        <div>
          Estimates use one snapshot. The scheduler checks limits again before assigning work.
        </div>
      </details>
    </section>
  )
}

export function CapacityCheck({ m }: { m: Mission }) {
  const [check, refresh] = useState(0)
  const [f, display] = useState<Forecast>()
  const [error, warn] = useState('')
  const [loading, busy] = useState(false)
  useEffect(() => {
    if (!check) return
    const request = new AbortController()
    busy(true)
    warn('')
    display(undefined)
    api<Forecast>('/v1/missions/' + encodeURIComponent(m.id) + '/forecast', {
      signal: request.signal,
    })
      .then((result) => {
        if (request.signal.aborted) return
        if (
          result.mission !== m.id ||
          result.revision !== m.revision ||
          result.generation !== m.generation ||
          result.slots !== m.slots ||
          result.budget !== m.budget
        )
          throw new Error('The mission changed. Check again for an updated estimate.')
        display(result)
      })
      .catch((e) => {
        if (!request.signal.aborted) warn(errorText(e))
      })
      .finally(() => {
        if (!request.signal.aborted) busy(false)
      })
    return () => request.abort()
  }, [m.id, m.revision, m.generation, m.state, m.slots, m.budget, check])
  return (
    <div className="capacityCheck">
      <button type="button" disabled={loading} onClick={() => refresh(check + 1)}>
        <RefreshCw size={14} />
        {loading ? 'Checking…' : f ? 'Refresh capacity' : 'Check capacity'}
      </button>
      {error && <p role="alert">{error}</p>}
      {f && <CapacityPreview f={f} />}
    </div>
  )
}
