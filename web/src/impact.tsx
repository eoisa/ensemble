import { useLayoutEffect, useRef, useState } from 'react'
import { ArrowLeft, ArrowUpRight, ChevronRight, GitBranch, RefreshCw } from 'lucide-react'
import { api, ApiError, date, errorText, human, money } from './api'
import { Mark } from './shared'
import './impact.css'

type Count = { kind: string; state: string; count: number }
type Revision = {
  mission: string
  revision: number
  current: number
  state: string
  mode: string
  withheld: boolean
  causes: number
  decisions: Count[]
  effects: Count[]
}
type Impact = {
  at: string
  held: boolean
  posts: number
  citations: number
  contexts: number
  releases: number
  missions: number
  revisions: number
  items: Revision[]
  next?: string
}
type Delivery = {
  attempt: string
  at: string
  role: string
  link: 'direct' | 'descendant' | 'context'
  provider: string
  request?: 'direct' | 'descendant' | 'absent'
  usage: boolean
  gate: boolean
  cost: string
  charged: number
  reserved: number
  outputs: string[]
}
type Ledger = {
  at: string
  total: number
  direct: number
  descendant: number
  context: number
  requests: number
  sourceRequests: number
  linkedRequests: number
  usage: number
  gates: number
  outputs: number
  patches: number
  passed: number
  failed: number
  charged: number
  reserved: number
  items: Delivery[]
  next?: string
}
type Props = { incident: string; close: () => void; onHeld: () => void }
const origins = {
  direct: 'Source included',
  descendant: 'Follow-up included',
  context: 'Context only',
}
const selection = {
  direct: 'Source in request',
  descendant: 'Follow-up only in request',
  absent: 'No linked forum excerpt',
}
const target: Record<string, string> = {
  '1-branch': 'Branch',
  '2-pull-request': 'Pull request',
  '3-checks': 'CI checks',
  '4-issue': 'Issue update',
}

function DeliveryList({ data }: { data: Ledger }) {
  return (
    <>
      <div className="traceStats" aria-label="Input categories">
        <div>
          <b>{data.direct}</b>Source included
        </div>
        <div>
          <b>{data.descendant}</b>Follow-up only
        </div>
        <div>
          <b>{data.context}</b>Context only
        </div>
      </div>
      <p>
        These counts describe inputs issued to workers. An adapter may omit posts. A context link
        alone does not mean the worker received the text.
      </p>
      <dl>
        {data.requests > 0 && (
          <>
            <dt>Request records</dt>
            <dd>
              {data.requests} approved · {data.usage} with usage
            </dd>
            <dt>Forum excerpts</dt>
            <dd>
              {data.sourceRequests} source · {data.linkedRequests} follow-up only ·{' '}
              {data.requests - data.linkedRequests - data.sourceRequests} neither
            </dd>
          </>
        )}
        <dt>Attributed evidence</dt>
        <dd>
          {data.outputs} records · {data.patches} {data.patches === 1 ? 'patch' : 'patches'}
        </dd>
        <dt>Verification</dt>
        <dd>
          {data.passed} passed · {data.failed} failed
        </dd>
        <dt>Paid dispatch approvals</dt>
        <dd>{data.gates}</dd>
        <dt>Charges</dt>
        <dd>
          {money(data.charged)} · {money(data.reserved)} held
        </dd>
      </dl>
      {data.requests > 0 && (
        <p>
          These counts cover the forum field of each request, including shortened posts. Usage
          confirms a metered response. Neither can establish how a model used the information.
        </p>
      )}
      <h4>Worker inputs · {data.total}</h4>
      {data.items.map((row) => (
        <article className="traceLine" key={row.attempt}>
          <div className="row spread">
            <strong>
              {human(row.role)} · {row.provider}
            </strong>
            <small>{origins[row.link]}</small>
          </div>
          <code>{row.attempt}</code>
          {row.request && (
            <div>
              {selection[row.request]} · {row.usage ? 'Usage recorded' : 'No usage recorded'}
            </div>
          )}
          <div>
            {date(row.at)} ·{' '}
            {row.outputs.length ? row.outputs.map(human).join(', ') : 'No evidence saved'}
          </div>
          <small>
            {row.gate ? 'Paid dispatch approved · ' : ''}
            {human(row.cost || 'unrecorded')} · {money(row.charged)}
            {row.reserved > 0 ? ' · ' + money(row.reserved) + ' held' : ''}
          </small>
        </article>
      ))}
    </>
  )
}
export function ImpactTrace({ incident, close, onHeld }: Props) {
  const top = useRef<HTMLElement>(null)
  const [graph, show] = useState<Impact>()
  const [current, select] = useState<Revision>()
  const [ledger, showLedger] = useState<Ledger>()
  const [busy, wait] = useState(false)
  const [error, warn] = useState('')
  const base = '/v1/incidents/' + incident + '/impact'
  async function load(row?: Revision, after = '') {
    wait(true)
    warn('')
    const page = after ? '?after=' + encodeURIComponent(after) : ''
    try {
      if (row) {
        const res = await api<Ledger>(base + '/' + row.mission + '/' + row.revision + page)
        select(row)
        showLedger(res)
      } else {
        const res = await api<Impact>(base + page)
        if (res.held) onHeld()
        show(res)
        select(undefined)
        showLedger(undefined)
      }
    } catch (e) {
      if (e instanceof ApiError && [401, 403, 404].includes(e.status)) {
        close()
        return
      }
      warn(errorText(e))
    } finally {
      wait(false)
    }
  }
  useLayoutEffect(() => {
    if (graph && top.current) top.current.scrollIntoView({ block: 'start' })
  }, [graph, ledger])
  const next = current ? ledger?.next : graph?.next
  const opened = current && ledger
  return (
    <section
      className={'impactTrace' + (graph ? ' active' : '')}
      ref={top}
      aria-label="Source impact"
      aria-busy={busy}
    >
      {!graph ? (
        <button className="plain" disabled={busy} onClick={() => load()}>
          <GitBranch size={16} />
          Trace impact
        </button>
      ) : (
        <>
          <div className="row spread">
            {opened ? (
              <button
                disabled={busy}
                className="plain"
                onClick={() => {
                  select(undefined)
                  showLedger(undefined)
                }}
              >
                <ArrowLeft size={15} />
                All revisions
              </button>
            ) : (
              <h3>Source impact</h3>
            )}
            <button
              className="icon"
              disabled={busy}
              aria-label="Refresh impact"
              onClick={() => load(current)}
            >
              <RefreshCw size={15} />
            </button>
          </div>
          <small>Logged review · {date(ledger?.at ?? graph.at)}</small>
          {opened ? (
            <>
              <h4>Revision {current.revision}</h4>
              <code>{current.mission}</code>
              <DeliveryList data={ledger} />
            </>
          ) : (
            <>
              <div className="traceStats">
                <div>
                  <b>{graph.posts - 1}</b>Linked posts
                </div>
                <div>
                  <b>{graph.missions}</b>Missions
                </div>
                <div>
                  <b>{graph.revisions}</b>Revisions
                </div>
              </div>
              <p>
                {graph.citations} citing the source or a follow-up · {graph.contexts} via agent
                context · {graph.releases} approved summaries. A post may have several links.
              </p>
              {graph.items.length === 0 ? (
                <p>No mission received this source or a linked post.</p>
              ) : (
                <p>
                  Decisions and publication steps belong to the same revision. A link alone cannot
                  establish what influenced a decision.
                </p>
              )}
              {graph.items.map((r) => (
                <article className="traceRevision" key={r.mission + '/' + r.revision}>
                  <a href={'#mission/' + r.mission} className="traceMission">
                    {r.mission}
                    <ArrowUpRight size={14} />
                  </a>
                  <div className="row spread">
                    <b>
                      Revision {r.revision}
                      {r.withheld ? ' · Withheld' : ''}
                    </b>
                    {r.revision === r.current ? (
                      <Mark state={r.state} />
                    ) : (
                      <small>Current revision {r.current}</small>
                    )}
                  </div>
                  {r.decisions.map((d) => (
                    <div key={d.kind + d.state}>
                      {human(d.kind)} · {d.state} × {d.count}
                    </div>
                  ))}
                  {r.effects.length > 0 && (
                    <div className="traceSteps">
                      <h4>{r.mode === 'local' ? 'Simulated GitHub steps' : 'GitHub steps'}</h4>
                      {r.effects.map((d) => (
                        <div key={d.kind} className="row spread">
                          <span>{target[d.kind] ?? d.kind}</span>
                          <Mark state={d.state} />
                        </div>
                      ))}
                    </div>
                  )}
                  <button className="plain" disabled={busy} onClick={() => load(r)}>
                    Review worker inputs
                    <ChevronRight size={16} />
                  </button>
                </article>
              ))}
            </>
          )}
          {next && (
            <button disabled={busy} onClick={() => load(current, next)}>
              {current ? 'Next inputs' : 'Next revisions'}
            </button>
          )}
        </>
      )}
      {busy && <small role="status">Tracing impact…</small>}
      {error && <p role="alert">{error}</p>}
    </section>
  )
}
