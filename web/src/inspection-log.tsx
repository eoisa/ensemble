import { useState } from 'react'
import { ArrowLeft, ArrowRight, ShieldCheck } from 'lucide-react'
import { api } from './api'
import { Dialog } from './shared'
import { actions, InspectionHistory, type History } from './thread-readers'
import { useInspectionSnapshot } from './use-inspection-snapshot'
import { inspectRecord, AccessRecordView, type AccessReceipt } from './inspection-record'
import './inspection-log.css'

type Item = {
  record: string
  at: string
  actor: string
  thread?: string
  access: 'admin' | 'participant_admin' | 'case' | 'unknown'
  action?: string
}
type LogPage = {
  asOf: string
  viewers: boolean
  items: Item[]
  next?: string
}
const labels = {
  admin: 'Administrator',
  participant_admin: 'Administrator · participant',
  case: 'Temporary case access',
  unknown: 'Access type unavailable',
}
function action(item: Item, viewers: boolean) {
  if (item.action === 'receipt') return 'Access record'
  if (viewers) {
    if (item.action === 'log') return 'Thread inspections'
    if (item.action === 'viewers') return 'Log readers'
  } else if (item.action && Object.hasOwn(actions, item.action)) return actions[item.action]
  return 'Action unavailable'
}

export function InspectionLog({ space, close }: { space: string; close: () => void }) {
  const [purpose, setPurpose] = useState('')
  const [viewingReaders, remember] = useState(false)
  const [cursors, move] = useState<string[]>([])
  const { result, error, loading, read, reset } = useInspectionSnapshot<
    LogPage | History | AccessReceipt
  >()
  const oversized = new TextEncoder().encode(purpose.trim()).length > 180
  const canRead = !!purpose.trim() && !loading && !oversized
  function request<T>(route: string, args: object, signal: AbortSignal) {
    return api<T>('/v1/workspaces/' + space + '/' + route, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ purpose: purpose.trim(), ...args }),
      signal,
    })
  }
  function page(viewers: boolean, stack: string[] = []) {
    if (!canRead) return
    move(stack)
    remember(viewers)
    void read('log', async (signal) => {
      const r = await request<LogPage>('inspection-log', { viewers, before: stack.at(-1) }, signal)
      if (r.viewers !== viewers || r.items.some((i) => viewers && i.thread !== undefined))
        throw new Error('The reply did not match the requested log.')
      return r
    })
  }
  function history(thread: string, before?: string) {
    if (!canRead) return
    void read('history', async (signal) => {
      const r = await request<History>('thread-inspections', { thread, before }, signal)
      if (
        r.thread !== thread ||
        r.items.some((e) => !e.private || e.subject !== thread || e.kind !== 'private.inspected')
      )
        throw new Error('The reply did not match the requested thread.')
      return r
    })
  }
  return (
    <Dialog title="Restricted access log" close={close}>
      <div className="inspectionLog">
        <p>
          Review privileged reads across this workspace. Ordinary participant reads are excluded.
          Each request records your reason.
        </p>
        <label>
          Reason for access
          <input
            value={purpose}
            aria-invalid={oversized}
            required
            maxLength={180}
            placeholder="What are you checking?"
            onChange={(e) => {
              reset()
              move([])
              setPurpose(e.target.value)
            }}
          />
        </label>
        {oversized && <p role="alert">Shorten the reason to 180 UTF-8 bytes or less.</p>}
        <div className="row">
          <button type="button" className="primary" disabled={!canRead} onClick={() => page(false)}>
            Thread inspections
          </button>
          <button type="button" disabled={!canRead} onClick={() => page(true)}>
            Log readers
          </button>
        </div>
        {loading && <p role="status">Checking access…</p>}
        {error && <p role="alert">{error}</p>}
        {result && 'entry' in result && (
          <div className="inspectionDetail">
            <button type="button" onClick={() => page(viewingReaders, cursors)}>
              <ArrowLeft size={14} /> Reload list
            </button>
            <AccessRecordView receipt={result} />
          </div>
        )}
        {result && 'thread' in result && (
          <div className="inspectionDetail">
            <button type="button" onClick={() => page(false, cursors)}>
              <ArrowLeft size={14} /> Reload list
            </button>
            <code>{result.thread}</code>
            <InspectionHistory
              history={result}
              older={(before) => history(result.thread, before)}
            />
          </div>
        )}

        {result && 'viewers' in result && (
          <section aria-label={result.viewers ? 'Log readers' : 'Thread inspections'}>
            <h3>
              <ShieldCheck size={17} />
              {result.viewers ? 'Log readers' : 'Thread inspections'}
            </h3>
            <p role="status">
              {result.items.length ? (
                <>
                  Page {cursors.length + 1} · Read at {new Date(result.asOf).toLocaleString()}
                </>
              ) : result.viewers ? (
                'No earlier log readers.'
              ) : (
                'No earlier inspections.'
              )}
            </p>
            <p>
              {result.viewers
                ? 'Your request will appear on the next visit. Open one record to read the reason.'
                : 'Records and histories can reveal reasons and case details. Each request is logged.'}
            </p>
            {result.items.map((item) => (
              <article
                className="ledgerRow"
                aria-label={'Access by ' + item.actor}
                key={item.record}
              >
                <div className="row spread">
                  <strong>{item.actor}</strong>
                  <time dateTime={item.at}>{new Date(item.at).toLocaleString()}</time>
                </div>
                <div>
                  {action(item, result.viewers)} · {labels[item.access]}
                </div>
                {!result.viewers &&
                  (item.thread ? <code>{item.thread}</code> : <div>Thread ID unavailable</div>)}
                <div className="inspectionTarget">
                  <button
                    type="button"
                    onClick={() =>
                      void read('record', (signal) =>
                        inspectRecord(space, item.record, purpose, signal),
                      )
                    }
                  >
                    Read record
                  </button>
                  {item.thread && (
                    <button type="button" onClick={() => history(item.thread!)}>
                      Thread history
                    </button>
                  )}
                </div>
              </article>
            ))}
            <div className="row">
              {cursors.length > 0 && (
                <button type="button" onClick={() => page(result.viewers, cursors.slice(0, -1))}>
                  <ArrowLeft size={14} /> Newer entries
                </button>
              )}
              {result.next && (
                <button
                  type="button"
                  onClick={() => page(result.viewers, [...cursors, result.next!])}
                >
                  Older entries <ArrowRight size={14} />
                </button>
              )}
            </div>
          </section>
        )}
      </div>
    </Dialog>
  )
}
