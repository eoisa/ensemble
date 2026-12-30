import { useEffect, useState } from 'react'
import { Activity, RefreshCw } from 'lucide-react'
import { api, errorText, finished } from './api'
import type { Mission } from './api'

type Count = {
  revision: number
  settledAttempts: number
  recordedAttempts: number
  testAttempts?: number
  summary: {
    window: { mission: string; durationNs: number; maxGapNs: number }
    peakActive: number
    averageActive: number
    meanWorkersOnModels: number
    meanWorkersOnTools: number
    distinctWorkersWithEvidence: number
    eligibleIntervals: number
  }
}

export function Observations({ m }: { m: Mission }) {
  const [result, display] = useState<Count>()
  const [error, warn] = useState('')
  const [refresh, check] = useState(0)
  const [pending, busy] = useState(false)
  useEffect(() => {
    const request = new AbortController()
    busy(true)
    warn('')
    api<Count>('/v1/missions/' + encodeURIComponent(m.id) + '/activity', { signal: request.signal })
      .then((r) => {
        if (request.signal.aborted) return
        if (r.revision !== m.revision || r.summary.window.mission !== m.id)
          throw new Error('The mission changed. Refresh the activity tab.')
        display(r)
      })
      .catch((e) => {
        if (!request.signal.aborted) {
          display(undefined)
          warn(errorText(e))
        }
      })
      .finally(() => {
        if (!request.signal.aborted) busy(false)
      })
    return () => request.abort()
  }, [m.id, m.revision, m.state, refresh])
  const stats = result?.summary
  return (
    <section className="observations" aria-label="Observed worker activity">
      <div className="row spread">
        <h3 className="row">
          <Activity size={16} />
          Worker activity
        </h3>
        {(!finished(m) || error) && (
          <button
            aria-label="Update activity measurement"
            onClick={() => check(refresh + 1)}
            disabled={pending}
          >
            <RefreshCw size={14} />
          </button>
        )}
      </div>
      {error && <p role="alert">{error}</p>}
      {pending && !result && <p>Checking settled turns…</p>}
      {result &&
        stats &&
        (stats.eligibleIntervals > 0 ? (
          <>
            <dl>
              <div>
                <dt>Peak workers</dt>
                <dd>{stats.peakActive.toLocaleString()}</dd>
              </div>
              <div>
                <dt>Average</dt>
                <dd>{stats.averageActive.toFixed(2)}</dd>
              </div>
              <div>
                <dt>Distinct</dt>
                <dd>{stats.distinctWorkersWithEvidence.toLocaleString()}</dd>
              </div>
            </dl>
            <p>
              {stats.eligibleIntervals.toLocaleString()} eligible intervals over{' '}
              {(stats.window.durationNs / 1e9).toLocaleString(undefined, {
                maximumFractionDigits: 2,
              })}{' '}
              s.{' '}
              {result.testAttempts ? (
                <>
                  Mean of {stats.meanWorkersOnModels.toFixed(2)} on models and{' '}
                  {stats.meanWorkersOnTools.toFixed(2)} on protected tests.{' '}
                </>
              ) : null}
              {finished(m) ? '' : 'Update for newly settled turns.'}
            </p>
          </>
        ) : (
          <p>
            No eligible worker output recorded.{' '}
            {m.mode === 'local' && !m.localModel
              ? 'This local exercise runs without a streaming model.'
              : 'Only settled turns with measured output or test progress count.'}
          </p>
        ))}
      {result && stats && (
        <details>
          <summary>How the count works</summary>
          <p>
            {result.recordedAttempts.toLocaleString()} of {result.settledAttempts.toLocaleString()}{' '}
            settled turns have timing records, including leads.{' '}
            {result.testAttempts ? <>{result.testAttempts} from protected tests.</> : null}
          </p>
          <p>
            Each worker counts once between observed text updates or completed cases in a measured
            test suite. The count excludes planners, queued requests, revoked results, clock
            uncertainty and gaps over {stats.window.maxGapNs / 1e9} second. The average includes
            idle time from the start of the mission.
          </p>
        </details>
      )}
    </section>
  )
}
