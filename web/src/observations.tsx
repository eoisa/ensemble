import { useEffect, useState } from 'react'
import { ActivityTimeline, elapsed, groupSeconds, type ShortfallLimits } from './activity-timeline'
import { Activity, RefreshCw } from 'lucide-react'
import { api, errorText, finished } from './api'
import type { Mission, ActivityRequest, ActivityPlan } from './api'

type Count = {
  phase?: string
  revision: number
  settledAttempts: number
  recordedAttempts: number
  testAttempts?: number
  summary: {
    window: {
      mission: string
      durationNs: number
      maxGapNs: number
      target: number
      corpus?: { jobs: number }
      plan?: ActivityPlan
    }
    shortfallLimits?: ShortfallLimits
    coverage?: {
      assigned: number
      finished: { jobs: number; cases: number; passed: number }
      complete: boolean
    }
    minimumActive: number
    meetsOverlap: boolean
    belowTargetNs: number
    firstDipNs?: number
    perSecondMinima?: number[]
    perSecondPeaks?: number[]
    perSecondBelowTargetNs?: number[]
    peakActive: number
    averageActive: number
    meanWorkersOnModels: number
    meanWorkersOnTools: number
    distinctWorkersWithEvidence: number
    eligibleIntervals: number
  }
}

export function Observations({ m }: { m: Mission }) {
  const plan = m.measurement
  const interrupted = !!plan && (plan.revision !== m.revision || plan.generation !== m.generation)
  const [showPlan, choose] = useState(!!plan)
  const planned = showPlan && !!plan && !interrupted
  const [result, display] = useState<Count & { timing?: ReturnType<typeof groupSeconds> }>()
  const [error, warn] = useState('')
  const [refresh, check] = useState(0)
  const [pending, busy] = useState(false)
  const [inspect, inspectSeconds] = useState(false)
  useEffect(() => {
    const request = new AbortController()
    busy(true)
    display(undefined)
    warn('')
    const query = new URLSearchParams()
    if (planned) query.set('window', 'planned')
    if (inspect) query.set('trace', 'seconds')
    api<Count>(
      '/v1/missions/' +
        encodeURIComponent(m.id) +
        '/activity' +
        (query.size ? '?' + query.toString() : ''),
      { signal: request.signal },
    )
      .then((r) => {
        if (request.signal.aborted) return
        if (
          r.revision !== m.revision ||
          r.summary.window.mission !== m.id ||
          r.summary.window.plan?.id !== (planned ? plan?.id : undefined) ||
          (planned &&
            (r.summary.window.target !== plan?.target ||
              r.summary.window.durationNs !== 1e9 * (plan?.durationSeconds ?? 0)))
        )
          throw new Error('The mission changed. Refresh the activity tab.')
        const timing = inspect ? groupSeconds(r.summary) : undefined
        if (inspect && !timing)
          throw new Error(
            'Timing details are missing or disagree with the summary. Refresh the activity tab.',
          )
        display({ ...r, timing })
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
  }, [m.id, m.revision, m.state, refresh, planned, plan?.id, inspect])
  const stats =
    result?.summary.window.plan?.id === (planned ? plan?.id : undefined)
      ? result?.summary
      : undefined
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
      {plan &&
        (interrupted ? (
          <p>
            Original measurement invalidated by a change to this mission. Showing the current
            revision.
          </p>
        ) : (
          <div className="row windowSwitch" role="group" aria-label="Activity window">
            <button type="button" aria-pressed={planned} onClick={() => choose(true)}>
              Planned window
            </button>
            <button type="button" aria-pressed={!planned} onClick={() => choose(false)}>
              Whole mission
            </button>
          </div>
        ))}
      {error && <p role="alert">{error}</p>}
      {planned && result && stats?.window.plan && (
        <WindowResult result={result} plan={stats.window.plan} />
      )}
      {pending && !result && <p>Checking settled turns…</p>}
      {stats?.coverage && m.corpus && (
        <p>
          {stats.coverage.finished.jobs.toLocaleString()} of {m.corpus.jobs.toLocaleString()} jobs
          graded across the mission. Timing covers only intervals longer than the clock uncertainty.
        </p>
      )}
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
            {m.corpus
              ? 'No eligible worker timing recorded.'
              : 'No eligible worker output recorded.'}{' '}
            {m.mode === 'local' && !m.localModel
              ? 'This local exercise runs without a streaming model.'
              : 'Only settled turns with measured output or test progress count.'}
          </p>
        ))}
      {result &&
        stats &&
        (planned
          ? result.phase === 'complete' || result.phase === 'early_finish'
          : stats.eligibleIntervals > 0) &&
        (!inspect ? (
          <button
            className="inspectSeconds"
            type="button"
            onClick={() => {
              display(undefined)
              inspectSeconds(true)
            }}
          >
            Inspect by second
          </button>
        ) : (
          result.timing && (
            <ActivityTimeline
              key={stats.window.plan?.id ?? 'mission'}
              data={stats}
              series={result.timing}
            />
          )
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
            uncertainty and gaps over{' '}
            {stats.window.maxGapNs === 1e9 ? '1 second' : `${stats.window.maxGapNs / 1e6} ms`}. The
            average includes idle time{' '}
            {planned ? 'throughout the full planned window.' : 'from the start of the mission.'}
          </p>
        </details>
      )}
    </section>
  )
}

const windowLimits = [
  ['target', 'Active workers', 1, 25000],
  ['afterSeconds', 'Start after (s)', 0, 3600],
  ['durationSeconds', 'Duration (s)', 1, 1800],
] as const

export function validWindow(r: ActivityRequest) {
  return windowLimits.every(
    ([key, , min, max]) => Number.isInteger(r[key]) && r[key] >= min && r[key] <= max,
  )
}

export function MeasurementFields({
  value,
  update,
}: {
  value?: ActivityRequest
  update: (x: ActivityRequest | undefined) => void
}) {
  return (
    <>
      <label className="check">
        <input
          type="checkbox"
          checked={!!value}
          onChange={(e) =>
            update(
              e.target.checked ? { target: 1, afterSeconds: 2, durationSeconds: 5 } : undefined,
            )
          }
        />
        Measure activity over a fixed window
      </label>
      {value && (
        <div className="windowFields">
          {windowLimits.map(([key, label, min, max]) => (
            <label key={key}>
              {label}
              <input
                required
                type="number"
                step={1}
                min={min}
                max={max}
                value={Number.isFinite(value[key]) ? value[key] : ''}
                onChange={(e) => update({ ...value, [key]: e.target.valueAsNumber })}
              />
              <span>
                {min.toLocaleString()}–{max.toLocaleString()}
              </span>
            </label>
          ))}
          <p>
            Counts simultaneous model output and protected tests from the chosen time after launch.
            This cannot increase worker slots or spend. Pausing or changing the goal invalidates the
            measurement.
          </p>
        </div>
      )}
    </>
  )
}

function WindowResult({ result, plan }: { result: Count; plan: ActivityPlan }) {
  const s = result.summary
  const origin = new Date(Date.parse(plan.created) + 1000 * plan.afterSeconds)
  const phase = result.phase
  const done = phase === 'complete'
  const heading = done
    ? s.meetsOverlap
      ? 'Overlap target met'
      : 'Overlap target missed'
    : phase === 'early_finish'
      ? 'Mission ended before the window closed'
      : phase === 'scheduled'
        ? 'Waiting for the planned start'
        : phase === 'counting'
          ? 'Measurement in progress'
          : phase === 'settling'
            ? 'Waiting for final records'
            : 'Measurement incomplete'
  return (
    <div className="windowResult">
      <p>
        <strong>{heading}</strong>
      </p>
      <p>
        {plan.target.toLocaleString()} active for {plan.durationSeconds.toLocaleString()} s,
        starting {plan.afterSeconds.toLocaleString()} s after launch.
      </p>
      {done || phase === 'early_finish' ? (
        <p>
          Minimum {s.minimumActive.toLocaleString()} · {elapsed(s.belowTargetNs)} below target.
          {s.firstDipNs !== undefined && <> First gap at {elapsed(s.firstDipNs)}.</>}
        </p>
      ) : (
        <p>Provisional. Unobserved time in the full window counts as zero.</p>
      )}
      <details>
        <summary>Measurement details</summary>
        <p>
          Starts {origin.toLocaleString()} · revision {plan.revision} · generation {plan.generation}
          .
        </p>
        <p>Plan ID</p>
        <code>{plan.id}</code>
        <p>Timing alone cannot verify the usefulness or uniqueness of the work.</p>
      </details>
    </div>
  )
}
