import { useState, useRef, useEffect } from 'react'
import { Activity } from 'lucide-react'
import { api, type Mission } from './api'
import './matrix-pace.css'

type Pace = {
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

export function MatrixPace({ m }: { m: Mission }) {
  const [result, display] = useState<Pace>()
  const [error, warn] = useState('')
  const [loading, busy] = useState(false)
  const request = useRef<AbortController | undefined>(undefined)
  useEffect(() => () => request.current?.abort(), [])
  async function check() {
    request.current?.abort()
    const controller = new AbortController()
    request.current = controller
    busy(true)
    warn('')
    display(undefined)
    try {
      const r = await api<Pace>('/v1/missions/' + m.id + '/pace', { signal: controller.signal })
      if (controller.signal.aborted) return
      if (
        r.mission !== m.id ||
        r.revision !== m.revision ||
        r.generation !== m.generation ||
        r.jobs !== m.corpus?.jobs ||
        r.jobSeconds !== m.corpus?.jobSeconds ||
        r.graded + r.unassigned + r.expired + r.unexpired !== r.jobs ||
        r.behind > r.assessed ||
        r.assessed > r.unexpired
      )
        throw Error()
      display(r)
    } catch {
      if (!controller.signal.aborted)
        warn('This sample is unavailable. Check the latest mission state.')
    } finally {
      if (!controller.signal.aborted) busy(false)
    }
  }
  return (
    <section className="matrixPace" aria-label="Job pace">
      <button type="button" className="plain" disabled={loading} onClick={check}>
        <Activity size={15} />
        {loading ? 'Checking…' : result ? 'Refresh job pace' : 'Check job pace'}
      </button>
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
