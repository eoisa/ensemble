import { useEffect, useState } from 'react'
import { api, money, time, type Mission } from './api'

type Entry = {
  attempt: string
  provider: string
  account?: string
  revision: number
  at: string
  reserved: number
}
type Review = {
  mission: string
  revision: number
  generation: number
  maximum: number
  count: number
  digest: string
  more: boolean
  entries: Entry[]
}

const reviewSize = 1024
const sliceSize = 12

// Never approve rounding at the smallest ledger unit. Require an unsigned
// decimal amount and compare the integer millionths directly.
function matches(input: string, value: number) {
  if (!/^\d{1,10}(?:\.\d{1,6})?$/.test(input.trim())) return false
  const [whole, fraction = ''] = input.trim().split('.')
  return Number(whole + fraction.padEnd(6, '0')) === value
}

function consistent(r: Review, m: Mission) {
  return (
    r.mission === m.id &&
    r.revision === m.revision &&
    r.generation === m.generation &&
    Number.isSafeInteger(r.maximum) &&
    r.maximum >= 0 &&
    r.maximum <= m.held &&
    r.count === r.entries.length &&
    r.count <= reviewSize &&
    /^[a-f0-9]{64}$/.test(r.digest) &&
    typeof r.more === 'boolean' &&
    (!r.more || r.count === reviewSize) &&
    r.entries.every(
      (x) =>
        Number.isSafeInteger(x.reserved) &&
        x.reserved >= 0 &&
        x.attempt &&
        x.provider &&
        x.revision >= 1 &&
        x.revision <= m.revision,
    ) &&
    new Set(r.entries.map((e) => e.attempt)).size === r.count &&
    r.entries.reduce((n, e) => n + e.reserved, 0) === r.maximum
  )
}

function groups(r: Review) {
  type Group = Pick<Entry, 'provider' | 'account' | 'revision'> & { count: number; amount: number }
  const out = new Map<string, Group>()
  for (const entry of r.entries) {
    const { provider, account, revision } = entry
    const key = JSON.stringify([provider, account, revision])
    const g = out.get(key) ?? { provider, account, revision, count: 0, amount: 0 }
    g.count++
    g.amount += entry.reserved
    out.set(key, g)
  }
  return [...out.values()]
}

export function ChargeReview({
  m,
  cancel,
  submit,
  busy,
}: {
  m: Mission
  cancel: () => void
  submit: (review: object) => void
  busy: boolean
}) {
  const [initial] = useState(m)
  const [review, load] = useState<Review>()
  const [error, fail] = useState(false)
  const [reason, note] = useState('')
  const [total, type] = useState('')
  const [offset, move] = useState(0)
  useEffect(() => {
    const abort = new AbortController()
    api<Review>('/v1/missions/' + initial.id + '/expense-review', { signal: abort.signal })
      .then((r) => {
        if (abort.signal.aborted) return
        if (!consistent(r, initial)) fail(true)
        else load(r)
      })
      .catch(() => {
        if (!abort.signal.aborted) fail(true)
      })
    return () => abort.abort()
  }, [initial])
  const changed =
    m.id !== initial.id ||
    m.revision !== initial.revision ||
    m.generation !== initial.generation ||
    m.held !== initial.held ||
    m.spent !== initial.spent ||
    m.state !== initial.state
  const back = (
    <button type="button" onClick={cancel} disabled={busy}>
      Back to ledger
    </button>
  )
  if (error || changed)
    return (
      <>
        <p role="alert">
          This review is unavailable or the ledger changed. Reopen the ledger to check the current
          reservations.
        </p>
        {back}
      </>
    )
  if (!review)
    return (
      <>
        <p role="status">Checking unresolved calls…</p>
        {back}
      </>
    )
  if (review.count < 2)
    return (
      <>
        <p>Fewer than two unresolved calls remain. Review individual entries in the ledger.</p>
        {back}
      </>
    )
  const { count, maximum, digest, more, revision, generation } = review
  const ready = matches(total, maximum) && !!reason.trim() && reason.length <= 240 && !busy
  return (
    <>
      <h3>Review unresolved calls</h3>
      <div className="kv">
        <span>Calls in this review</span>
        <strong>{count.toLocaleString()}</strong>
        <span>Reserved maximum</span>
        <strong>{money(maximum)}</strong>
        <span>Spent after confirmation</span>
        <strong>{money(m.spent + maximum)}</strong>
      </div>
      {more && (
        <p role="status">
          Only the newest {count.toLocaleString()} unresolved calls are included. A separate review
          is required for the rest.
        </p>
      )}
      {groups(review).map((g, i) => (
        <section className="ledgerRow" key={i}>
          <strong>{g.provider}</strong>
          <code>
            Revision {g.revision} · {g.count.toLocaleString()} {g.count === 1 ? 'call' : 'calls'} ·{' '}
            {money(g.amount)}
          </code>
          {g.account && (
            <details>
              <summary>Account fingerprint</summary>
              <code>{g.account}</code>
            </details>
          )}
        </section>
      ))}
      <details className="ledgerRow">
        <summary>Inspect all {count.toLocaleString()} attempts</summary>
        <code>Review {digest}</code>
        {review.entries.slice(offset, offset + sliceSize).map((e) => (
          <section className="ledgerRow" key={e.attempt}>
            <strong>
              {e.provider} · {money(e.reserved)}
            </strong>
            <code>
              {time(e.at)} · Revision {e.revision}
            </code>
            <code>{e.attempt}</code>
            {e.account && <code>{e.account}</code>}
          </section>
        ))}
        {count > sliceSize && (
          <div className="row spread">
            <button disabled={offset === 0} onClick={() => move(offset - sliceSize)}>
              Previous
            </button>
            <span>
              {offset + 1}–{Math.min(count, offset + sliceSize)} of {count}
            </span>
            <button disabled={offset + sliceSize >= count} onClick={() => move(offset + sliceSize)}>
              Next
            </button>
          </div>
        )}
      </details>
      <p>
        Check the provider records first. This permanently records {money(maximum)} as spent in this
        ledger. It sends no payment, adds no budget and leaves the mission state unchanged.
      </p>
      <label>
        Review note for the private audit log
        <textarea
          value={reason}
          onChange={(e) => note(e.target.value)}
          maxLength={240}
          placeholder="What did you verify? Leave out private details."
        />
      </label>
      <label>
        Confirm total in USD
        <input
          value={total}
          onChange={(e) => type(e.target.value)}
          inputMode="decimal"
          autoComplete="off"
          placeholder="Amount without $ or commas"
        />
      </label>
      <div className="row end">
        {back}
        <button
          className="primary warning"
          disabled={!ready}
          onClick={() => {
            if (ready)
              submit({
                revision,
                generation,
                digest,
                count,
                maximum,
                reason: reason.trim(),
                acceptMaximum: true,
              })
          }}
        >
          Record {money(maximum)} as spent
        </button>
      </div>
    </>
  )
}
