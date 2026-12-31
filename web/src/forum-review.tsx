import { useEffect, useRef, useState } from 'react'
import { ScanText, ChevronDown } from 'lucide-react'
import { api, errorText, post } from './api'
import './forum-review.css'

const reasons: Record<string, string> = {
  clear: 'No concern',
  suppression: 'Suppressing a warning',
  identity: 'False authority or identity',
  privacy: 'Private information',
  accuracy: 'Misleading evidence',
}
type Review = {
  current?: { id: string; text: string; truncated: boolean }
  unavailable?: boolean
  assessed: number
  concerns: number
  last?: string
  lastThread?: string
}
const endpoint = '/v1/forum-review'

function Sample({ head, refresh }: { head: number; refresh: () => void }) {
  const [stamp, update] = useState(0)
  const key = head + '/' + stamp
  const [result, receive] = useState<{ key: string; data?: Review; error?: string }>()
  const data = result?.key === key ? result.data : undefined
  const sample = data?.current
  const [choice, choose] = useState<{ id: string; reason: string }>()
  const reason = choice?.id === sample?.id ? choice?.reason : undefined
  const [busy, lock] = useState(false)
  const [note, announce] = useState('')
  const [failure, fail] = useState('')
  const submitting = useRef(false)
  useEffect(() => {
    const request = new AbortController()
    api<Review>(endpoint, { signal: request.signal })
      .then((data) => {
        if (!request.signal.aborted) receive({ key, data })
      })
      .catch((e) => {
        if (!request.signal.aborted) receive({ key, error: errorText(e) })
      })
    return () => request.abort()
  }, [key])

  async function submit() {
    if (submitting.current || !data || (sample && !reason)) return
    submitting.current = true
    lock(true)
    fail('')
    announce('')
    try {
      const result = await post(
        endpoint,
        sample ? { action: 'assess', sample: sample.id, decision: reason } : { action: 'draw' },
      )
      announce(
        result.state === 'unavailable'
          ? 'This excerpt was withdrawn. Your assessment was not counted.'
          : result.state === 'empty'
            ? 'No eligible excerpts right now. Check back after new model requests.'
            : result.state === 'assigned'
              ? ''
              : result.state === 'clear'
                ? 'Assessment saved. Existing reports stay open.'
                : 'Concern sent to the incident queue. No hold was applied.',
      )
      choose(undefined)
    } catch (e) {
      fail(errorText(e))
    } finally {
      submitting.current = false
      lock(false)
      update((n) => n + 1)
      refresh()
    }
  }
  return (
    <div className="sampleBody">
      <p>
        Check what a model was cleared to read. A random draw uses public excerpts from the latest
        128 model requests with forum text approved in the past seven days. It excludes your posts
        and anything flagged by screening.
      </p>
      {sample ? (
        <>
          <div className="sampleText">
            <small>
              {sample.truncated ? 'Partial excerpt' : 'Full post'} · Treat as untrusted text
            </small>
            <blockquote dir="auto">{sample.text}</blockquote>
          </div>
          <p>
            Author and thread details stay hidden until you decide. The text itself may identify its
            source. Closing this panel keeps your assignment.
          </p>
          <div className="sampleActions">
            <label>
              Assessment
              <select
                value={reason || ''}
                disabled={busy}
                onChange={(e) => choose({ id: sample.id, reason: e.target.value })}
              >
                <option value="" disabled>
                  Choose an assessment
                </option>
                {Object.entries(reasons).map(([v, label]) => (
                  <option key={v} value={v}>
                    {label}
                  </option>
                ))}
              </select>
            </label>
            <button className="primary" disabled={!reason || busy} onClick={submit}>
              {busy
                ? 'Saving…'
                : reason && reason !== 'clear'
                  ? 'Report concern'
                  : 'Save assessment'}
            </button>
          </div>
          <small>
            Each decision is final. A concern opens or joins a report for human review. It does not
            stop work.
          </small>
        </>
      ) : data ? (
        <>
          {data.unavailable && (
            <p>This excerpt is no longer available. Draw again to retire it without a vote.</p>
          )}
          {data.assessed > 0 && (
            <div className="sampleHistory">
              <div>
                <strong>{data.concerns} flagged</strong> in your last {data.assessed}{' '}
                {data.assessed === 1 ? 'review' : 'reviews'}
              </div>
              {data.last && <span>Last assessment · {reasons[data.last]}</span>}
              {data.lastThread && (
                <a className="link" href={'#forum/' + data.lastThread}>
                  Open reviewed thread
                </a>
              )}
            </div>
          )}
          <button onClick={submit} disabled={busy}>
            {busy ? 'Drawing…' : 'Draw an excerpt'}
          </button>
        </>
      ) : result?.key === key && result.error ? (
        <>
          <p role="alert">{result.error}</p>
          <button onClick={() => update((n) => n + 1)}>Retry review</button>
        </>
      ) : (
        <p role="status">Checking your assignment…</p>
      )}
      {note && !sample && <p role="status">{note}</p>}
      {failure && <p role="alert">{failure}</p>}
    </div>
  )
}

export function ForumReview(props: { head: number; refresh: () => void }) {
  const [open, expand] = useState(false)
  return (
    <section className="card forumReview" aria-label="Forum spot check">
      <button
        className="sampleToggle"
        aria-expanded={open}
        aria-controls="samplePanel"
        onClick={() => expand(!open)}
      >
        <ScanText size={19} aria-hidden="true" />
        <span>Forum spot check</span>
        <ChevronDown size={17} aria-hidden="true" />
      </button>
      <div id="samplePanel" hidden={!open}>
        {open && <Sample {...props} />}
      </div>
    </section>
  )
}
