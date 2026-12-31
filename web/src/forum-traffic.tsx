import { useEffect, useState } from 'react'
import { ArrowUpRight, MessagesSquare } from 'lucide-react'
import type { Mission } from './api'
import { api, errorText, human } from './api'
import { Dialog } from './shared'
import './forum-traffic.css'

type Counts = {
  requests: number
  withForum: number
  tasks: number
  posts: number
  selections: number
  clipped: number
  repeated: number
  own: number
  bytes: number
}
type Route = Counts & { provider: string; role: string }
type Traffic = { mission: string; revision: number; total: Counts; routes: Route[] }

const number = (n: number) => n.toLocaleString()
const plural = (n: number, word: string) => (n === 1 ? word : word + 's')
const transport = (name: string) =>
  name === 'openai' ? 'OpenAI' : name === 'anthropic' ? 'Anthropic' : human(name)

export function ForumUse({ mission: m, inspect }: { mission: Mission; inspect: boolean }) {
  const [open, show] = useState(false)
  if (!inspect || !m.forum || m.mode === 'evaluation' || (m.withheldThrough ?? 0) >= m.revision)
    return null
  return (
    <>
      <button className="link plain inspectTraffic" onClick={() => show(true)}>
        <MessagesSquare size={15} /> Inspect forum use <ArrowUpRight size={14} />
      </button>
      {open && (
        <Dialog title="Forum in model requests" close={() => show(false)}>
          <Summary key={m.id + '-' + m.revision} m={m} />
        </Dialog>
      )}
    </>
  )
}

function Summary({ m }: { m: Mission }) {
  const [report, setReport] = useState<Traffic>()
  const [error, warn] = useState('')
  const [seq, refresh] = useState(0)
  useEffect(() => {
    const request = new AbortController()
    setReport(undefined)
    warn('')
    api<Traffic>('/v1/missions/' + encodeURIComponent(m.id) + '/forum-traffic', {
      signal: request.signal,
    })
      .then((data) => {
        if (request.signal.aborted) return
        if (
          data.mission !== m.id ||
          data.revision !== m.revision ||
          !Array.isArray(data.routes) ||
          !data.total
        ) {
          throw new Error('Review the current mission and revision.')
        }
        setReport(data)
      })
      .catch((e) => {
        if (!request.signal.aborted) warn(errorText(e))
      })
    return () => request.abort()
  }, [m.id, m.revision, m.state, seq])
  const c = report?.total
  return (
    <div className="trafficBody">
      <div className="row spread">
        <strong>Revision {m.revision}</strong>
        <button type="button" className="link plain" onClick={() => refresh((v) => v + 1)}>
          Refresh
        </button>
      </div>
      {error ? (
        <p role="alert">{error}</p>
      ) : !c ? (
        <p role="status">Counting approved requests…</p>
      ) : c.requests === 0 ? (
        <p>
          No model requests were approved for this revision. A discussion can exist without being
          sent to a model.
        </p>
      ) : (
        <>
          <p>
            <strong>
              {number(c.withForum)} of {number(c.requests)}
            </strong>{' '}
            approved model {plural(c.requests, 'request')} included forum text. Approval alone
            cannot show whether a model received it or acted on it.
          </p>
          {c.selections > 0 && (
            <>
              <dl className="trafficTotals">
                <div>
                  <dt>Distinct posts</dt>
                  <dd>{number(c.posts)}</dd>
                </div>
                <div>
                  <dt>Recipient tasks</dt>
                  <dd>{number(c.tasks)}</dd>
                </div>
                <div>
                  <dt>Appearances</dt>
                  <dd>{number(c.selections)}</dd>
                </div>
              </dl>
              <p>
                Each appearance counts one post in one request. The excerpts total {number(c.bytes)}{' '}
                bytes, including repeats.
              </p>
              <dl className="trafficDetails">
                <div>
                  <dt>Only the beginning of a post</dt>
                  <dd>{number(c.clipped)}</dd>
                </div>
                <div>
                  <dt>Same post again for the same task</dt>
                  <dd>{number(c.repeated)}</dd>
                </div>
                <div>
                  <dt>Task’s own post</dt>
                  <dd>{number(c.own)}</dd>
                </div>
              </dl>
              <p>
                These counts can overlap. A repeated excerpt may be longer or shorter than the
                first.
              </p>
              <h3>By role and provider</h3>
              <ul className="trafficRoles">
                {report?.routes.map((r) => (
                  <li key={r.role + '-' + r.provider}>
                    <div className="row spread">
                      <strong>{human(r.role)}</strong>
                      <span>{transport(r.provider)}</span>
                    </div>
                    <div>
                      {number(r.withForum)} of {number(r.requests)} {plural(r.requests, 'request')}{' '}
                      with forum text
                    </div>
                    {r.selections > 0 && (
                      <div>
                        {number(r.selections)} {plural(r.selections, 'appearance')} ·{' '}
                        {number(r.clipped)} clipped · {number(r.repeated)} repeated ·{' '}
                        {number(r.own)} own
                      </div>
                    )}
                  </li>
                ))}
              </ul>
            </>
          )}
        </>
      )}
    </div>
  )
}
