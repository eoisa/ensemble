import { useEffect, useState } from 'react'
import { ChevronDown, RefreshCw, Server } from 'lucide-react'
import { api, date, errorText, money, short, type Mission, type ResultPage } from './api'
import { Dialog, Notice } from './shared'

type Usage = {
  executor: string
  poolTag: string
  first: string
  last: string
  issued: number
  settled: number
  outstanding: number
  unknown: number
  expired: number
  graded: number
  recorded: number
  charged: number
  reserved: number
}

export function Executors({ m }: { m: Mission }) {
  const [active, open] = useState(false)
  return (
    <>
      <button className="plain link processLink" onClick={() => open(true)}>
        <Server size={14} />
        Inspect worker processes
      </button>
      {active && (
        <Dialog title="Worker processes" close={() => open(false)}>
          <ProcessList m={m} />
        </Dialog>
      )}
    </>
  )
}

function ProcessList({ m }: { m: Mission }) {
  const [trail, move] = useState<string[]>([])
  const [refresh, check] = useState(0)
  const after = trail.at(-1) || ''
  const [result, display] = useState<ResultPage<Usage>>()
  const [error, warn] = useState('')
  useEffect(() => {
    const request = new AbortController()
    display(undefined)
    warn('')
    api<ResultPage<Usage>>(
      '/v1/missions/' + encodeURIComponent(m.id) + '/executors?after=' + encodeURIComponent(after),
      { signal: request.signal },
    )
      .then((data) => {
        if (request.signal.aborted) return
        if (data.revision !== m.revision || !Array.isArray(data.items))
          throw new Error('Review the current revision of the mission.')
        display(data)
      })
      .catch((e) => {
        if (!request.signal.aborted) warn(errorText(e))
      })
    return () => request.abort()
  }, [m.id, m.revision, m.state, refresh, after])
  return (
    <div className="workerProcesses">
      <div className="row spread">
        <strong>Revision {m.revision} · All attempts</strong>
        <button
          className="icon"
          aria-label="Refresh worker processes"
          onClick={() => {
            move([])
            check(refresh + 1)
          }}
        >
          <RefreshCw size={14} />
        </button>
      </div>
      <p>
        One process can run many workers. Attempts include retries and planning. Use Worker activity
        to measure simultaneous work.
      </p>
      {error && <Notice>{error}</Notice>}
      {!result && !error && <p>Loading process records…</p>}
      {result?.items.length === 0 && <p>No attempts have been issued.</p>}
      {result?.items.map((r) => (
        <details key={r.executor} className="artifact">
          <summary>
            <ChevronDown size={14} />
            <div>
              <strong>{r.executor === 'legacy' ? 'Earlier records' : short(r.executor)}</strong>
              <small>
                {r.poolTag === 'legacy'
                  ? 'Process unknown'
                  : r.poolTag === 'shared'
                    ? 'Shared login'
                    : 'Dedicated login · ' + short(r.poolTag)}
              </small>
            </div>
            <span>
              {r.issued.toLocaleString()} {r.issued === 1 ? 'attempt' : 'attempts'}
              {!!(r.expired + r.unknown) && (
                <small>
                  {r.expired.toLocaleString()} expired · {r.unknown.toLocaleString()} uncertain
                </small>
              )}
            </span>
          </summary>
          <div className="kv">
            {r.executor !== 'legacy' && (
              <>
                <span>Process ID</span>
                <code>{r.executor}</code>
                {r.poolTag !== 'shared' && (
                  <>
                    <span>Pool ID</span>
                    <code>{r.poolTag}</code>
                  </>
                )}
              </>
            )}
            <span>First issued</span>
            <time title={r.first}>{date(r.first)}</time>
            <span>Last issued</span>
            <time title={r.last}>{date(r.last)}</time>
            <span>Settled</span>
            <span>
              {r.settled.toLocaleString()} of {r.issued.toLocaleString()}
            </span>
            <span>Outstanding</span>
            <span>
              {r.outstanding.toLocaleString()} held · {r.unknown.toLocaleString()} uncertain
            </span>
            {r.executor !== 'legacy' && (
              <>
                <span>Expired leases</span>
                <span>{r.expired.toLocaleString()}</span>
              </>
            )}
            {m.corpus && (
              <>
                <span>Graded jobs</span>
                <span>{r.graded.toLocaleString()}</span>
              </>
            )}
            <span>Timing records</span>
            <span>{r.recorded.toLocaleString()}</span>
            <span>Cost</span>
            <span>
              {money(r.charged)} charged · {money(r.reserved)} reserved
            </span>
          </div>
        </details>
      ))}
      {(after || result?.next) && (
        <div className="row spread">
          <button disabled={!after} onClick={() => move(trail.slice(0, -1))}>
            Previous
          </button>
          <small>Page {trail.length + 1}</small>
          <button
            disabled={!result?.next}
            onClick={() => result?.next && move([...trail, result.next])}
          >
            Next
          </button>
        </div>
      )}
    </div>
  )
}
