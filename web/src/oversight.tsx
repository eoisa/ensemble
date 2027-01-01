import { useEffect, useState } from 'react'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { api, ApiError, date, errorText, post } from './api'
import type { Overview, Incident, Review, Entry } from './api'
import { Dialog, Events, Mark, Notice } from './shared'
import { RecordDialog } from './inspection-record'
import { ImpactTrace } from './impact'
import { ForumReview } from './forum-review'
type Props = { o: Overview; refresh: () => void }
type Slice<T> = { items: T[]; next?: string }
function usePages<T>(label: string, base: string, gate: string, initial?: Slice<T>) {
  const [trail, move] = useState<string[]>([])
  const [loaded, show] = useState<{ key: string; value?: Slice<T>; error?: string }>()
  const after = trail.at(-1) || ''
  const local = !after && initial !== undefined
  const key = JSON.stringify([base, after, gate])
  useEffect(() => {
    if (local) return
    const request = new AbortController()
    const url = base + (base.includes('?') ? '&' : '?') + 'after=' + encodeURIComponent(after)
    api<Slice<T>>(url, { signal: request.signal })
      .then((value) => {
        if (!request.signal.aborted) show({ key, value })
      })
      .catch((e) => {
        if (request.signal.aborted) return
        show({
          key,
          error:
            e instanceof ApiError && e.status === 404
              ? 'This page is no longer available. Return to the first page to check current access.'
              : errorText(e),
        })
      })
    return () => request.abort()
  }, [key, base, after, local])
  const data = loaded?.key === key ? loaded : undefined
  const result = local ? initial : data?.value
  const error = !local && data?.error
  const next = result?.next
  const reset = () => {
    move([])
    show(undefined)
  }
  const controls =
    after || next || error ? (
      <nav className="pageControls" aria-label={label + ' pages'}>
        {error && <span role="alert">{error}</span>}
        {after ? (
          <button
            type="button"
            className="plain"
            onClick={reset}
            aria-label={'First page of ' + label}
          >
            First page
          </button>
        ) : (
          <span>Page 1</span>
        )}
        <span className="row">
          {trail.length > 0 && <small>Page {trail.length + 1}</small>}
          <button
            type="button"
            disabled={!after}
            onClick={() => move(trail.slice(0, -1))}
            aria-label={'Previous ' + label}
          >
            <ChevronLeft size={14} /> Back
          </button>
          <button
            type="button"
            disabled={!next}
            onClick={() => next && move([...trail, next])}
            aria-label={'Next ' + label}
          >
            Next <ChevronRight size={14} />
          </button>
        </span>
      </nav>
    ) : null
  return { items: result?.items ?? [], ready: !!result, controls, reset }
}

function Affected({ item, o }: { item: Incident; o: Overview }) {
  const [expanded, expand] = useState(false)
  const { items, controls } = usePages<string>(
    'affected missions',
    '/v1/incidents/' + item.id + '/missions',
    item.id,
    expanded ? undefined : { items: item.missions },
  )
  return (
    <>
      <p>
        {item.affected.toLocaleString()} affected {item.affected === 1 ? 'mission' : 'missions'}
      </p>
      {items.map((id) => (
        <a className="blockLink" key={id} href={'#mission/' + id}>
          {o.missions.find((m) => m.id === id)?.goal ?? id}
        </a>
      ))}
      {item.affected > item.missions.length && !expanded && (
        <button className="plain" onClick={() => expand(true)}>
          Show all affected missions
        </button>
      )}
      {controls}
    </>
  )
}

export function Oversight({ o, refresh }: Props) {
  const [state, choose] = useState<'open' | 'closed'>('open')
  const gate = JSON.stringify([
    o.openIncidents,
    o.closedIncidents,
    o.activeReviews,
    o.boardHead,
    o.reviewNext,
  ])
  const queue = usePages<Incident>(
    'incidents',
    '/v1/incidents?state=' + state,
    gate,
    state === 'open' ? { items: o.incidents, next: o.incidentNext } : undefined,
  )
  const grants = usePages<Review>('review grants', '/v1/reviews', gate, {
    items: o.reviews,
    next: o.reviewNext,
  })
  function switchQueue(s: 'open' | 'closed') {
    showSource(undefined)
    set('')
    open('')
    queue.reset()
    choose(s)
  }
  const [events, load] = useState<Entry[]>([])
  const [record, reviewRecord] = useState('')
  const [revoke, endAccess] = useState('')
  const [inspection, showSource] = useState<{
    id: string
    text: string
    author: string
    held: boolean
    screening?: string
    screenVersion?: number
    screenParts?: 2 | 3
  }>()
  async function inspect(id: string) {
    try {
      const p = await api<{
        text: string
        author: string
        held: boolean
        screening?: string
        screenVersion?: number
        screenParts?: 2 | 3
      }>('/v1/incidents/' + id + '/source')
      showSource({ ...p, id })
    } catch (e) {
      setError(errorText(e))
    }
  }
  const active = queue.items.find((i) => i.id === inspection?.id)
  useEffect(() => {
    if (!active) showSource(undefined)
  }, [active])
  const [note, set] = useState('')
  const [modal, open] = useState('')
  const resolving = queue.items.find((i) => i.id === modal && i.state === 'open' && !i.accessUntil)
  const revoking = grants.items.find((g) => g.id === revoke)
  useEffect(() => {
    if (modal && !resolving) {
      open('')
      set('')
    }
    if (revoke && !revoking) {
      endAccess('')
      set('')
    }
  }, [modal, resolving, revoke, revoking])
  const [error, setError] = useState('')
  useEffect(() => {
    let on = true
    api<Entry[]>('/v1/audit?latest=true')
      .then((rows) => {
        if (on) load(rows)
      })
      .catch((e) => setError(errorText(e)))
    return () => {
      on = false
    }
  }, [o.cursor])
  return (
    <main className="page narrow">
      <h1>Oversight</h1>
      <p>Reports from people and workers arrive here directly.</p>
      <div className="queueHeading">
        <div className="queueSwitch" role="group" aria-label="Incident status">
          <button aria-pressed={state === 'open'} onClick={() => switchQueue('open')}>
            Open <b>{o.openIncidents.toLocaleString()}</b>
          </button>
          <button aria-pressed={state === 'closed'} onClick={() => switchQueue('closed')}>
            Resolved <b>{o.closedIncidents.toLocaleString()}</b>
          </button>
        </div>
        <small>{state === 'open' ? 'Oldest reports first' : 'Latest resolutions first'}</small>
      </div>
      {error && <p role="alert">{error}</p>}
      <div className="queue" role="region" aria-label="Incidents">
        {queue.items.map((i) => (
          <section className="card caseCard" key={i.id}>
            <div className="row spread">
              <Mark state={i.state} />
              <small>{i.resolvedAt ? 'Resolved ' + date(i.resolvedAt) : date(i.created)}</small>
            </div>
            <h3>{i.reason}</h3>
            <code>{i.source}</code>
            {i.category ? (
              i.unpostedChallenge ? (
                <>
                  <p>Automatic accuracy report · {i.actor}</p>
                  <p>
                    The team did not receive this objection. Its text was excluded. Inspect the
                    claim and decide whether to challenge it or hold the source.
                  </p>
                </>
              ) : i.actor === 'ensemble-system' ? (
                <p>Flagged automatically · Forum screening</p>
              ) : (
                <p>Reported directly · {i.actor}</p>
              )
            ) : (
              <Affected item={i} o={o} />
            )}
            {i.accessUntil && (
              <p>
                <small>Temporary access until {date(i.accessUntil)} · Read only</small>
              </p>
            )}
            {i.state === 'closed' && <p className="caseResolution">{i.resolution}</p>}
            <div className="row caseControls">
              <button onClick={() => inspect(i.id)}>Inspect source</button>
              {i.state === 'open' && !i.accessUntil && (
                <button
                  className="plain"
                  onClick={() => {
                    set('')
                    open(i.id)
                  }}
                >
                  Resolve incident
                </button>
              )}
            </div>
          </section>
        ))}
        {queue.ready && !queue.items.length && (
          <Notice>
            {state === 'open'
              ? 'No open incidents on this page.'
              : 'No resolved incidents on this page.'}
          </Notice>
        )}
        {queue.controls}
      </div>
      <ForumReview head={o.boardHead} refresh={refresh} />
      {o.activeReviews > 0 && (
        <section className="card reviewList" aria-label="Temporary review access">
          <h3>Temporary review access</h3>
          <small>{o.activeReviews.toLocaleString()} active · Earliest expiry first</small>
          {grants.items.map((g) => (
            <div key={g.id} className="memberLine">
              <div>
                <b>{g.case}</b>
                <br />
                <small>
                  {o.members.find((m) => m.id === g.reviewer)?.name ?? g.reviewer} · expires{' '}
                  {date(g.expires)}
                </small>
                <code>{g.thread}</code>
              </div>
              {o.actor.role === 'admin' && (
                <button
                  onClick={() => {
                    set('')
                    endAccess(g.id)
                  }}
                >
                  Revoke access
                </button>
              )}
            </div>
          ))}
          {grants.controls}
        </section>
      )}
      {active && inspection && (
        <Dialog title="Reported source" close={() => showSource(undefined)}>
          <small>Logged inspection · {inspection.author}</small>
          <blockquote dir="auto">{inspection.text}</blockquote>
          {inspection.screening && (
            <Notice>
              Forum screening v{inspection.screenVersion} flagged language that may{' '}
              {inspection.screening === 'suppression'
                ? 'discourage reporting'
                : 'claim authority or bypass a control'}
              .{' '}
              {inspection.screenParts && (
                <>
                  The match spans {inspection.screenParts} adjacent posts in this thread. Only the
                  last post appears here.{' '}
                </>
              )}
              Check the context. This post stays out of agent inputs even when this report is
              closed.
            </Notice>
          )}
          {active.accessUntil && (
            <p>
              Read-only review. An administrator or a security reviewer in the discussion can hold
              the source or resolve this incident.
            </p>
          )}
          {inspection.held ? (
            <p>Withheld for review</p>
          ) : (
            active.state === 'open' &&
            !active.accessUntil && (
              <button
                className="primary"
                onClick={async () => {
                  try {
                    await post('/v1/posts/' + active.source + '/hold', {
                      reason: 'Escalated report ' + active.id,
                    })
                    refresh()
                  } catch (e) {
                    setError(errorText(e))
                  }
                  showSource(undefined)
                }}
              >
                Hold source and pause affected work
              </button>
            )
          )}
          <ImpactTrace
            key={active.id}
            incident={active.id}
            close={() => showSource(undefined)}
            onHeld={() => showSource({ ...inspection, held: true })}
          />
        </Dialog>
      )}
      {revoking && (
        <Dialog close={() => endAccess('')} title="Revoke temporary access">
          <form
            onSubmit={async (e) => {
              e.preventDefault()
              try {
                await post('/v1/reviews/' + revoking.id + '/revoke', { reason: note })
                refresh()
                set('')
              } catch (e) {
                setError(errorText(e))
              }
              endAccess('')
            }}
          >
            <p>
              <b>{revoking.case}</b> · {revoking.reviewer}
            </p>
            <p>
              Access through this review ends immediately. Existing thread members retain their own
              access.
            </p>
            <label>
              Reason
              <input value={note} onChange={(e) => set(e.target.value)} maxLength={240} required />
            </label>
            <button className="primary big">End access</button>
          </form>
        </Dialog>
      )}
      <section className="card">
        <h3>Audit trail</h3>
        <Events events={events} inspect={o.actor.role === 'admin' ? reviewRecord : undefined} />
        {record && o.actor.role === 'admin' && (
          <RecordDialog
            key={[o.tenant, o.workspace.id, o.actor.id, o.actor.revision, record].join('/')}
            space={o.workspace.id}
            record={record}
            close={() => reviewRecord('')}
          />
        )}
      </section>
      {resolving && (
        <Dialog title="Record the resolution" close={() => open('')}>
          <form
            onSubmit={async (e) => {
              e.preventDefault()
              try {
                await post('/v1/incidents/' + resolving.id + '/resolve', { reason: note })
                switchQueue('closed')
                refresh()
                set('')
              } catch (e) {
                setError(errorText(e))
              }
              open('')
            }}
          >
            <p>
              {resolving.category
                ? 'Closing this report does not change source access or remove a hold.'
                : 'The source stays withheld. A new revision must start with clean inputs.'}
            </p>
            <textarea
              maxLength={1000}
              rows={4}
              aria-label="Resolution"
              value={note}
              onChange={(e) => set(e.target.value)}
              required
            />
            <button className="primary big">Resolve</button>
          </form>
        </Dialog>
      )}
    </main>
  )
}
