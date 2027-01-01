import { useEffect, useState } from 'react'
import { api, money, type Mission } from './api'

type Account = {
  provider: string
  account: string
  firstReservation: string
  lastReservation: string
  receipts: number
  input: number
  output: number
  chargedMicros: number
  zeroUsage: number
  unverified: number
  unverifiedMicros: number
  repeatedReferences: number
  held: number
  unknown: number
  heldMicros: number
}
type Usage = {
  mission: string
  revision: number
  generation: number
  state: string
  heldMicros: number
  spentMicros: number
  ledgerSHA256: string
  comparable: boolean
  unpricedAttempts: number
  accounts: Account[]
}

function matches(r: Usage, m: Mission) {
  return (
    r.mission === m.id &&
    r.revision === m.revision &&
    r.generation === m.generation &&
    r.state === m.state &&
    r.heldMicros === m.held &&
    r.spentMicros === m.spent &&
    /^[a-f0-9]{64}$/.test(r.ledgerSHA256) &&
    r.accounts.reduce((sum, a) => sum + a.chargedMicros, 0) === m.spent &&
    r.accounts.reduce((sum, a) => sum + a.heldMicros, 0) === m.held
  )
}

// Fetch the whole ledger on demand only. The parent remounts this view
// when the mission or its accounting changes. No statement upload.
export function AccountUsage({ m }: { m: Mission }) {
  const [open, show] = useState(false)
  const [result, display] = useState<Usage>()
  const [error, warn] = useState(false)
  const [refresh, reload] = useState(0)
  useEffect(() => {
    if (!open) return
    const stop = new AbortController()
    api<Usage>('/v1/missions/' + m.id + '/account-usage', { signal: stop.signal })
      .then((r) => {
        if (!stop.signal.aborted) display(r)
      })
      .catch(() => {
        if (!stop.signal.aborted) warn(true)
      })
    return () => stop.abort()
  }, [open, m.id, refresh])
  function toggle(next: boolean) {
    show(next)
    warn(false)
    display(undefined)
  }
  return (
    <section className="ledgerRow" aria-label="Model accounts">
      <div className="row spread">
        <button type="button" onClick={() => toggle(!open)} aria-expanded={open}>
          {open ? 'Hide model accounts' : 'Review model accounts'}
        </button>
        {open && (
          <button
            type="button"
            onClick={() => {
              toggle(true)
              reload((x) => x + 1)
            }}
          >
            Refresh totals
          </button>
        )}
      </div>
      {open &&
        (error ? (
          <p role="alert">Couldn’t load the account totals. Refresh to try again.</p>
        ) : !result ? (
          <p role="status">Reading all revisions…</p>
        ) : !matches(result, m) ? (
          <p role="alert">
            These totals don’t match the current mission. Refresh when the ledger settles.
          </p>
        ) : (
          <>
            <p>
              All revisions of this mission. Amounts use the workspace’s rates. The provider’s bill
              may differ.
            </p>
            {!result.accounts.length && <p>No model account reservations.</p>}
            {result.accounts.map((a) => (
              <section
                key={a.provider + '/' + a.account}
                className="ledgerRow"
                aria-label={a.provider + ' account'}
              >
                <div className="row spread">
                  <strong>
                    {a.provider === 'openai'
                      ? 'OpenAI'
                      : a.provider === 'anthropic'
                        ? 'Anthropic'
                        : a.provider}
                  </strong>
                  <strong>{money(a.chargedMicros)}</strong>
                </div>
                <code>{a.account}</code>
                <div className="kv">
                  <span>Receipts</span>
                  <strong>{a.receipts.toLocaleString()}</strong>
                  <span>Tokens</span>
                  <span>
                    {a.input.toLocaleString()} in · {a.output.toLocaleString()} out
                  </span>
                  {!!(a.held + a.unknown) && (
                    <>
                      <span>Reserved</span>
                      <span>
                        {money(a.heldMicros)} · {a.held} active · {a.unknown} unknown
                      </span>
                    </>
                  )}
                  {!!a.zeroUsage && (
                    <>
                      <span>Zero usage</span>
                      <span>{a.zeroUsage}</span>
                    </>
                  )}
                </div>
                {!!a.unverified && (
                  <p>
                    {money(a.unverifiedMicros)} included without a verified receipt. Review{' '}
                    {a.unverified} {a.unverified === 1 ? 'entry' : 'entries'}.
                  </p>
                )}
                {!!a.repeatedReferences && (
                  <p>Repeated receipt references · {a.repeatedReferences}</p>
                )}
                <details>
                  <summary>Reservation times</summary>
                  <code>
                    {a.firstReservation}
                    <br />
                    {a.lastReservation}
                  </code>
                </details>
              </section>
            ))}
            <strong>Ledger SHA-256</strong>
            <code>{result.ledgerSHA256}</code>
            {!!result.unpricedAttempts && (
              <p>Attempts without a model account charge · {result.unpricedAttempts}</p>
            )}
            {result.comparable ? (
              <>
                <p>
                  Compare a separate provider statement on your paired terminal. Keep the bill on
                  that machine.
                </p>
                <code>ensemble usage {m.id} --statement statement.json</code>
              </>
            ) : (
              !!result.accounts.length && (
                <p>
                  Comparison needs a stopped mission and distinct, settled receipts for every
                  account.
                </p>
              )
            )}
          </>
        ))}
    </section>
  )
}
