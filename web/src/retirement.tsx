import { useEffect, useState } from 'react'
import { Archive } from 'lucide-react'
import { api, date, errorText, post } from './api'
import type { Overview } from './api'
import { Dialog } from './shared'

type Status =
  | { state: 'none' | 'withdrawn' | 'invalidated' | 'expired' }
  | { state: 'pending'; case: string; by: string; request: string; expires: string }

export function Retirement({ o, refresh }: { o: Overview; refresh: () => void }) {
  const identity = o.tenant + '/' + o.workspace.id
  const path = '/v1/workspaces/' + o.workspace.id + '/retirement'
  const [record, setRecord] = useState<Status>()
  const [retry, setRetry] = useState(0)
  const [issue, setIssue] = useState('')
  const [loadError, setLoadError] = useState('')
  const [busy, setBusy] = useState(false)
  const [review, setReview] = useState(false)
  const [ticket, setTicket] = useState('')
  const [typed, setTyped] = useState('')

  useEffect(() => {
    const controller = new AbortController()
    void api<Status>(path, { signal: controller.signal }).then(
      (r) => {
        if (controller.signal.aborted) return
        setLoadError('')
        setRecord(r)
        if (r.state === 'pending') setReview(false)
      },
      (e) => {
        if (!controller.signal.aborted) {
          setRecord(undefined)
          setLoadError(errorText(e))
        }
      },
    )
    return () => controller.abort()
  }, [path, retry, o.cursor])

  const deadline = record?.state === 'pending' ? record.expires : ''
  useEffect(() => {
    if (!deadline) return
    const id = window.setTimeout(
      () => setRetry((x) => x + 1),
      Math.max(1000, Date.parse(deadline) - Date.parse(o.now) + 100),
    )
    return () => clearTimeout(id)
  }, [deadline, o.now])

  function close() {
    setIssue('')
    setReview(false)
    setTicket('')
    setTyped('')
  }

  const canRequest = typed === identity && /^[A-Za-z0-9][A-Za-z0-9_.-]{0,95}$/.test(ticket)
  async function change() {
    if (!record || busy) return
    const pending = record.state === 'pending'
    if (!pending && (!review || !canRequest)) return
    setBusy(true)
    setIssue('')
    try {
      await post(path, {
        tenant: o.tenant,
        space: o.workspace.id,
        revision: o.workspace.revision,
        ...(pending
          ? { action: 'withdraw', request: record.request }
          : { action: 'request', case: ticket, authorizeWorkspaceErasure: true }),
      })
      close()
      setRecord(undefined)
      refresh()
    } catch (e) {
      setIssue(errorText(e))
    } finally {
      setBusy(false)
      setRetry((x) => x + 1)
    }
  }

  return (
    <section className="card" aria-label="Workspace retirement">
      <h3>
        <Archive size={17} />
        Workspace retirement
      </h3>
      {loadError ? (
        <>
          <p role="alert">{loadError}</p>
          <button onClick={() => setRetry((x) => x + 1)}>Check again</button>
        </>
      ) : !record ? (
        <p>Checking requests…</p>
      ) : record.state === 'pending' ? (
        <>
          <p role="status">
            Awaiting offline review. An operator can remove this workspace until{' '}
            {date(record.expires)}.
          </p>
          <div className="kv">
            <span>Requester</span>
            <strong>{record.by}</strong>
            <span>Case</span>
            <code>{record.case}</code>
            <span>Request</span>
            <code>{record.request}</code>
          </div>
          <p>
            Withdraw before the operator takes the database offline. Reopening this workspace also
            invalidates the request.
          </p>
          <button disabled={busy} onClick={() => void change()}>
            Withdraw retirement request
          </button>
        </>
      ) : (
        <>
          {record.state !== 'none' && <p role="status">Previous request {record.state}.</p>}
          <p>
            Authorize an operator to remove this workspace after a separate offline review. This
            page can only request a review or withdraw one.
          </p>
          <button
            disabled={busy}
            onClick={() => {
              setIssue('')
              setReview(true)
            }}
          >
            Review retirement
          </button>
        </>
      )}
      {!review && issue && <p role="alert">{issue}</p>}
      {review && record && record.state !== 'pending' && (
        <Dialog
          title="Authorize workspace retirement?"
          close={() => {
            if (!busy) close()
          }}
        >
          <form
            onSubmit={(e) => {
              e.preventDefault()
              void change()
            }}
          >
            <p>
              This gives an operator one hour to permanently remove all workspace records from the
              active database after review. Members, missions, private discussions, evidence and
              spending history are included.
            </p>
            <p>
              The service keeps fingerprints to block identity reuse. Backups and copies at other
              services need separate handling.
            </p>
            <label>
              Customer request reference
              <input
                autoFocus
                required
                maxLength={96}
                value={ticket}
                onChange={(e) => setTicket(e.target.value)}
              />
              <small>
                Use a case ID with letters, digits, dots, underscores or hyphens. Leave out personal
                details.
              </small>
            </label>
            <label>
              Type <code style={{ overflowWrap: 'anywhere' }}>{identity}</code> to confirm
              <input
                autoComplete="off"
                spellCheck={false}
                required
                value={typed}
                onChange={(e) => setTyped(e.target.value)}
              />
            </label>
            {issue && <p role="alert">{issue}</p>}
            <button type="submit" className="danger big" disabled={busy || !canRequest}>
              Authorize offline removal
            </button>
          </form>
        </Dialog>
      )}
    </section>
  )
}
