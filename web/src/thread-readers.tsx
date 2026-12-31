import { useEffect, useRef, useState } from 'react'
import { api, errorText, type Entry, type Overview, type Review, type Thread } from './api'
import { Notice } from './shared'

type Reader = {
  id: string
  participant?: boolean
  administrator?: boolean
  reviews?: Review[]
}
type Access = {
  thread: string
  revision: number
  asOf: string
  readers: Reader[]
  nextExpiry?: string
}

type Inspection = Entry & {
  private: boolean
  inspection?: {
    action: string
    role: 'admin' | 'security'
    participant?: boolean
    grant?: Review
  }
}
type History = {
  thread: string
  revision: number
  asOf: string
  items: Inspection[]
  next?: string
}
const actions: Record<string, string> = {
  forum: 'Forum listing or discussion',
  page_marker: 'Forum page marker',
  readers: 'Reader list',
  history: 'Inspection history',
  incident: 'Case review',
  report: 'Report',
  hold: 'Hold',
  resolve: 'Resolution',
  release: 'Sharing review',
  claim: 'Claim review',
  challenge: 'Challenge response',
}

// Never infer access from the first page of the oversight inbox. Each
// explicit inspection is logged. Expire the result even when offline.
export function ThreadReaders({ o, th, purpose }: { o: Overview; th: Thread; purpose: string }) {
  const [result, set] = useState<Access | History>()
  const [error, warn] = useState('')
  const [loading, busy] = useState('')
  const request = useRef<AbortController | undefined>(undefined)
  const deadline = useRef({ monotonic: 0, wall: 0 })
  // Some devices suspend the monotonic timer during sleep. Either clock
  // can shorten this display window. Neither can extend it alone.
  function remaining() {
    return Math.min(
      deadline.current.monotonic - performance.now(),
      deadline.current.wall - Date.now(),
    )
  }
  const names = new Map(o.members.map((m) => [m.id, m.name]))
  function name(id: string) {
    return names.get(id) ?? id
  }
  useEffect(() => () => request.current?.abort(), [])
  useEffect(() => {
    if (!result) return
    const clear = () => {
      set(undefined)
      warn('This snapshot expired. Check again for a new copy.')
    }
    const visible = () => {
      if (!(remaining() > 0)) clear()
    }
    const timer = setTimeout(clear, Math.max(0, remaining()))
    document.addEventListener('visibilitychange', visible)
    window.addEventListener('pageshow', visible)
    window.addEventListener('focus', visible)
    return () => {
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', visible)
      window.removeEventListener('pageshow', visible)
      window.removeEventListener('focus', visible)
    }
  }, [result])
  async function inspect(kind: 'readers' | 'inspections', before?: string) {
    set(undefined)
    warn('')
    busy(kind)
    request.current?.abort()
    const controller = new AbortController()
    request.current = controller
    const started = performance.now()
    const wall = Date.now()
    try {
      const r = await api<Access | History>(
        '/v1/workspaces/' + o.workspace.id + '/thread-' + kind,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ thread: th.id, purpose, before }),
          signal: controller.signal,
        },
      )
      if (controller.signal.aborted) return
      if (r.thread !== th.id || r.revision !== th.revision)
        throw new Error('Membership changed. Reopen thread access.')
      if (
        (kind === 'readers') !== 'readers' in r ||
        ('items' in r &&
          r.items.some((e) => !e.private || e.subject !== th.id || e.kind !== 'private.inspected'))
      )
        throw new Error('The inspection response did not match this thread.')
      const ttl =
        'nextExpiry' in r && r.nextExpiry ? Date.parse(r.nextExpiry) - Date.parse(r.asOf) : 60000
      deadline.current = {
        monotonic: started + Math.min(ttl, 60000),
        wall: wall + Math.min(ttl, 60000),
      }
      if (!(remaining() > 0)) throw new Error('This review expired. Check again.')
      set(r)
    } catch (e) {
      if (!controller.signal.aborted) warn(errorText(e))
    } finally {
      if (!controller.signal.aborted) busy('')
    }
  }
  return (
    <section className="threadReaders" aria-label="Restricted thread readers">
      <h4>Who can read this thread?</h4>
      <p>Check participants, administrators and temporary reviewers. Your inspection is logged.</p>
      <div className="row">
        <button type="button" disabled={!!loading} onClick={() => void inspect('readers')}>
          {loading === 'readers'
            ? 'Checking readers…'
            : result && 'readers' in result
              ? 'Check readers again'
              : 'Check readers'}
        </button>
        <button type="button" disabled={!!loading} onClick={() => void inspect('inspections')}>
          {loading === 'inspections'
            ? 'Loading history…'
            : result && 'items' in result
              ? 'Latest inspections'
              : 'Inspection history'}
        </button>
      </div>
      {error && <p role="status">{error}</p>}
      {result && 'items' in result && (
        <InspectionHistory
          history={result}
          older={(before) => void inspect('inspections', before)}
        />
      )}
      {result && 'readers' in result && (
        <>
          <p role="status">
            <strong>
              {result.readers.length === 1 ? '1 reader' : result.readers.length + ' readers'}
            </strong>{' '}
            · {new Date(result.asOf).toLocaleString()}
          </p>
          {result.readers.map((r) => (
            <section className="ledgerRow" key={r.id} aria-label={'Access for ' + name(r.id)}>
              <strong>{name(r.id)}</strong>
              <code>{r.id}</code>
              {r.participant && <div>Participant · can read and reply</div>}
              {r.administrator && <div>Administrator · reads are logged</div>}
              {r.reviews?.map((g) => (
                <div key={g.id}>
                  Review · {g.case} · approved by {name(g.approver)} until{' '}
                  {new Date(g.expires).toLocaleString()}
                </div>
              ))}
              {r.participant && (r.administrator || !!r.reviews?.length) && r.id !== th.owner && (
                <Notice>
                  Removing this participant leaves separate read access through{' '}
                  {r.administrator
                    ? 'the administrator role.'
                    : 'an active review until expiry or revocation.'}
                </Notice>
              )}
            </section>
          ))}
          <p>
            Only participants may reply. Agents and service accounts cannot read restricted threads.
          </p>
        </>
      )}
    </section>
  )
}

function InspectionHistory({
  history,
  older,
}: {
  history: History
  older: (before: string) => void
}) {
  return (
    <section aria-label="Inspection history">
      <p role="status">
        {history.items.length
          ? 'Privileged access through ' + new Date(history.asOf).toLocaleString()
          : 'No earlier inspections.'}
      </p>
      <p>
        This list includes forum listings and case reviews. Ordinary participant reads are excluded.
        Your request will appear on the next visit.
      </p>
      {history.items.map((e) => {
        const record = e.inspection
        const grant = record?.grant
        return (
          <article className="ledgerRow" key={e.seq} aria-label={'Inspection by ' + e.actor}>
            <strong>{e.actor}</strong> ·{' '}
            <time dateTime={e.at}>{new Date(e.at).toLocaleString()}</time>
            <div>
              {record
                ? (actions[record.action] ?? 'Other inspection')
                : 'Older record · Route unavailable'}
            </div>
            {record?.role === 'admin' && (
              <div>Administrator{record.participant ? ' · Participant' : ''}</div>
            )}
            {grant && (
              <>
                <div>Temporary review · Case {grant.case}</div>
                <div>
                  Granted by {grant.approver} · Original expiry{' '}
                  {new Date(grant.expires).toLocaleString()}
                </div>
                <code>{grant.id}</code>
              </>
            )}
            <div>Recorded purpose</div>
            <p>
              <bdi>{e.detail}</bdi>
            </p>
          </article>
        )
      })}
      {history.next && (
        <button type="button" onClick={() => older(history.next!)}>
          Older inspections
        </button>
      )}
    </section>
  )
}
