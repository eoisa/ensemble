import { useEffect, useRef, useState } from 'react'
import { api, errorText, type Overview, type Review, type Thread } from './api'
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

// Never infer access from the first page of the oversight inbox. Each
// explicit inspection is logged. Expire the result even when offline.
export function ThreadReaders({ o, th, purpose }: { o: Overview; th: Thread; purpose: string }) {
  const [result, set] = useState<Access>()
  const [error, warn] = useState('')
  const [loading, busy] = useState(false)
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
      warn('This snapshot expired. Check again to see current readers.')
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
  async function inspect() {
    set(undefined)
    warn('')
    busy(true)
    request.current?.abort()
    const controller = new AbortController()
    request.current = controller
    const started = performance.now()
    const wall = Date.now()
    try {
      const r = await api<Access>('/v1/workspaces/' + o.workspace.id + '/thread-readers', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ thread: th.id, purpose }),
        signal: controller.signal,
      })
      if (controller.signal.aborted) return
      if (r.thread !== th.id || r.revision !== th.revision)
        throw new Error('Membership changed. Reopen thread access.')
      const ttl = r.nextExpiry ? Date.parse(r.nextExpiry) - Date.parse(r.asOf) : 60000
      deadline.current = {
        monotonic: started + Math.min(ttl, 60000),
        wall: wall + Math.min(ttl, 60000),
      }
      if (!(remaining() > 0)) throw new Error('This review expired. Check again.')
      set(r)
    } catch (e) {
      if (!controller.signal.aborted) warn(errorText(e))
    } finally {
      if (!controller.signal.aborted) busy(false)
    }
  }
  return (
    <section className="threadReaders" aria-label="Restricted thread readers">
      <h4>Who can read this thread?</h4>
      <p>Check participants, administrators and temporary reviewers. Your inspection is logged.</p>
      <button type="button" disabled={loading} onClick={inspect}>
        {loading ? 'Checking readers…' : result ? 'Check readers again' : 'Check readers'}
      </button>
      {error && <p role="status">{error}</p>}
      {result && (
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
