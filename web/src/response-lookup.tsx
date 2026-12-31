import { useRef, useEffect, useState } from 'react'
import { ChevronDown, Fingerprint } from 'lucide-react'
import { api, human, type Overview } from './api'
import { AttemptInputs } from './attempt-inputs'
import { Notice } from './shared'
import { sha256 } from './survey'
import './response-lookup.css'

type Match = {
  mission: string
  revision: number
  owner: string
  attempt: string
  account: string
  model: string
  issued: string
  expired: boolean
  poolTag?: string
  input: number
  output: number
  reservedMicros: number
  chargedMicros: number
  requestSHA256?: string
  chain: { role: string; id: string }[]
}
type ResponseRecord = {
  scope: { tenant: string; space: string }
  provider: string
  responseSHA256: string
  multiple: boolean
  more: boolean
  matches: Match[]
}
export function ResponseLookup({ o }: { o: Overview }) {
  const [active, toggle] = useState(false)
  const [provider, select] = useState('openai')
  const [result, display] = useState<ResponseRecord>()
  const [error, warn] = useState('')
  const [loading, busy] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const request = useRef<AbortController | undefined>(undefined)
  useEffect(() => () => request.current?.abort(), [])
  useEffect(() => {
    if (active) input.current?.focus()
  }, [active])
  function clear() {
    request.current?.abort()
    display(undefined)
    warn('')
    busy(false)
  }
  async function trace() {
    clear()
    const id = input.current?.value.trim() ?? ''
    if (input.current) input.current.value = ''
    if (
      !/^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,95}$/.test(id) ||
      /^(sk-|gh[pours]_|github_pat_)/i.test(id)
    ) {
      warn('Enter one response object ID. Do not enter credentials.')
      return
    }
    const controller = new AbortController()
    request.current = controller
    busy(true)
    try {
      const responseSHA256 = await sha256(id)
      if (controller.signal.aborted) return
      const record = await api<ResponseRecord>(
        '/v1/workspaces/' + o.workspace.id + '/model-response',
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ provider, responseSHA256 }),
          signal: controller.signal,
        },
      )
      if (controller.signal.aborted) return
      if (
        record.scope.tenant !== o.tenant ||
        record.scope.space !== o.workspace.id ||
        record.provider !== provider ||
        record.responseSHA256 !== responseSHA256 ||
        !record.matches.length ||
        record.multiple !== record.matches.length > 1 ||
        record.matches.some((m) => !m.chain.length || !/^[a-zA-Z0-9_.-]+$/.test(m.mission))
      )
        throw Error()
      display(record)
    } catch {
      if (!controller.signal.aborted)
        warn('No accessible receipt confirmed. Check the ID, provider and workspace.')
    } finally {
      if (!controller.signal.aborted) busy(false)
    }
  }
  return (
    <div className="deliveryLookup responseLookup">
      <button
        type="button"
        className="plain"
        aria-expanded={active}
        onClick={() => {
          clear()
          toggle(!active)
        }}
      >
        <Fingerprint size={15} />
        Trace a model response
        <ChevronDown size={14} className={active ? 'expanded' : ''} />
      </button>
      {active && (
        <section aria-label="Model response lookup">
          <form
            onSubmit={(e) => {
              e.preventDefault()
              void trace()
            }}
          >
            <label htmlFor="response-id">
              Enter the response or message ID. Only its digest goes to the harness.
            </label>
            <div>
              <select
                aria-label="Response provider"
                value={provider}
                onChange={(e) => {
                  clear()
                  select(e.target.value)
                  if (input.current) input.current.value = ''
                }}
              >
                <option value="openai">OpenAI</option>
                <option value="anthropic">Anthropic</option>
              </select>
              <input
                id="response-id"
                aria-label="Model response ID"
                ref={input}
                maxLength={96}
                required
                autoComplete="off"
                autoCorrect="off"
                autoCapitalize="off"
                spellCheck={false}
                onChange={clear}
              />
              <button className="primary" type="submit" disabled={loading}>
                {loading ? 'Looking up…' : 'Find receipt'}
              </button>
            </div>
          </form>
          {error && <Notice>{error}</Notice>}
          {result && (
            <>
              <p role="status">
                {result.multiple
                  ? (result.more
                      ? 'Showing the first 20 matches.'
                      : 'Multiple attempts use this response ID.') + ' Review before reconciling.'
                  : 'One metered response found.'}
              </p>
              {result.matches.map((m) => (
                <article key={m.attempt} className="deliveryRecord responseRecord">
                  <strong>
                    {m.model} · {(m.chargedMicros / 1000000).toFixed(6)} USD recorded
                  </strong>
                  <a href={'#mission/' + m.mission}>
                    {m.mission} · revision {m.revision}
                  </a>
                  <p>
                    Owner {m.owner} · {new Date(m.issued).toLocaleString()}
                  </p>
                  <p>
                    {m.chain.map((x) => human(x.role)).join(' → ')}
                    {m.poolTag ? ' · ' + m.poolTag : ''}
                  </p>
                  <p>
                    {m.input.toLocaleString()} input and {m.output.toLocaleString()} output tokens
                    {m.expired ? ' · Attempt expired' : ''}
                  </p>
                  <details>
                    <summary>Account and request details</summary>
                    <p>Account</p>
                    <code>{m.account}</code>
                    <p>Attempt</p>
                    <code>{m.attempt}</code>
                    {m.requestSHA256 && (
                      <>
                        <p>Request SHA-256</p>
                        <code>{m.requestSHA256}</code>
                      </>
                    )}
                  </details>
                  <AttemptInputs
                    mode="ledger"
                    mission={m.mission}
                    task={m.chain[m.chain.length - 1].id}
                    attempt={m.attempt}
                  />
                </article>
              ))}
            </>
          )}
        </section>
      )}
    </div>
  )
}
