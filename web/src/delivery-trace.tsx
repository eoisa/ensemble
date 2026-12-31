import { useEffect, useRef, useState } from 'react'
import { ArrowUpRight, ChevronDown, GitPullRequest, ShieldCheck } from 'lucide-react'
import { api, errorText, human, money, short, viewFor } from './api'
import type { Overview } from './api'
import { AttemptInputs } from './attempt-inputs'
import { Mark, Notice } from './shared'
import './delivery-trace.css'

type Work = {
  artifact: string
  attempt: string
  provider: string
  executor?: string
  poolTag?: string
  issued: string
  created: string
  reserved: number
  charged: number
  inputDigest: string
  requestDigest?: string
  chain: { id: string; role: string }[]
}
type Change = {
  base: string
  hash: string
  passed: boolean
  scores?: { baseline: number; candidate: number; total: number }
  patch: Work
  verification: Work
}
type Round = {
  number: number
  matched?: string
  change: Change
  components?: Change[]
  steps: {
    id: string
    target: string
    state: string
    head?: string
    ownerChecksPassed?: boolean
  }[]
}
type Trace = {
  mission: string
  owner: string
  mode: string
  revision: number
  state: string
  spent: number
  held: number
  budget: number
  rounds: Round[]
}

function Contributor({ work, mission, label }: { work: Work; mission: string; label: string }) {
  const author = work.chain.at(-1)!
  return (
    <section className="deliveryWork">
      <strong>{label}</strong>
      <span>{work.chain.map((step) => human(step.role)).join(' → ')}</span>
      <small>
        {work.provider} · {money(work.charged)} charged · {money(work.reserved)} reserved at start
      </small>
      <details>
        <summary>Assignment and receipts</summary>
        <dl>
          {work.chain.map((step) => (
            <div key={step.id}>
              <dt>{human(step.role)}</dt>
              <dd>{step.id}</dd>
            </div>
          ))}
          <div>
            <dt>Attempt</dt>
            <dd>{work.attempt}</dd>
          </div>
          <div>
            <dt>Artifact</dt>
            <dd>{work.artifact}</dd>
          </div>
          <div>
            <dt>Created</dt>
            <dd>{work.created}</dd>
          </div>
          {work.executor && (
            <div>
              <dt>Executor</dt>
              <dd>{work.executor}</dd>
            </div>
          )}
          {work.poolTag && (
            <div>
              <dt>Pool</dt>
              <dd>{work.poolTag}</dd>
            </div>
          )}
          {work.inputDigest && (
            <div>
              <dt>Input digest</dt>
              <dd>{work.inputDigest}</dd>
            </div>
          )}
          {work.requestDigest && (
            <div>
              <dt>Request digest</dt>
              <dd>{work.requestDigest}</dd>
            </div>
          )}
        </dl>
      </details>
      <AttemptInputs mode="ledger" mission={mission} task={author.id} attempt={work.attempt} />
    </section>
  )
}

function EvidencePair({ mission, change }: { mission: string; change: Change }) {
  const s = change.scores
  return (
    <>
      <p className={change.passed ? 'deliveryVerdict' : 'deliveryVerdict partial'}>
        <ShieldCheck size={16} />{' '}
        <strong>{change.passed ? 'Independent check passed' : 'Incomplete on its own'}</strong>
        {s && (
          <span>
            {s.baseline}/{s.total} → {s.candidate}/{s.total}
          </span>
        )}
      </p>
      <div className="deliveryPair">
        <Contributor
          work={change.patch}
          mission={mission}
          label={change.patch.chain.at(-1)?.role === 'builder' ? 'Builder' : 'Assembly'}
        />
        <Contributor work={change.verification} mission={mission} label="Verifier" />
      </div>
      <details>
        <summary>Source and candidate digests</summary>
        <dl>
          <div>
            <dt>Source</dt>
            <dd>{change.base}</dd>
          </div>
          <div>
            <dt>Candidate</dt>
            <dd>{change.hash}</dd>
          </div>
        </dl>
      </details>
    </>
  )
}

function Trail({ o, data, onMission }: { o: Overview; data: Trace; onMission: boolean }) {
  const name = o.members.find((m) => m.id === data.owner)?.name ?? data.owner
  return (
    <section className="deliveryRecord" aria-label="Publication record">
      <header>
        <div>
          <b>{data.mode === 'local' ? 'Local publication simulation' : 'GitHub publication'}</b>
          <Mark state={data.state} />
        </div>
        <p>
          {name} · Revision {data.revision}
        </p>
        {!onMission && (
          <a href={'#mission/' + data.mission}>
            Open mission <ArrowUpRight size={14} />
          </a>
        )}
      </header>
      <div className="deliveryCosts">
        <span>
          Spent <b>{money(data.spent)}</b>
        </span>
        <span>
          Held <b>{money(data.held)}</b>
        </span>
        <span>
          Mission limit <b>{money(data.budget)}</b>
        </span>
      </div>
      {[...data.rounds].reverse().map((r) => (
        <article key={r.number}>
          <h4>
            Round {r.number}{' '}
            <small>
              {r.matched
                ? 'Matched ' + human(r.matched.substring(2)).toLowerCase()
                : 'Related round'}
            </small>
          </h4>
          <ol>
            {r.steps.map((step) => (
              <li key={step.id}>
                <span>
                  {human(step.target.substring(2))}
                  {step.head && <code title={step.head}>{short(step.head)}</code>}
                </span>
                <Mark state={step.state} />
                {step.ownerChecksPassed !== undefined && (
                  <small>Owner checks {step.ownerChecksPassed ? 'passed' : 'failed'}</small>
                )}
              </li>
            ))}
          </ol>
          <EvidencePair mission={data.mission} change={r.change} />
          {r.components?.map((part, i) => (
            <details key={part.patch.artifact}>
              <summary>Component {i + 1}</summary>
              <EvidencePair mission={data.mission} change={part} />
            </details>
          ))}
        </article>
      ))}
      <small>
        Recorded by this workspace. Opening this record makes no request to GitHub. Amounts above
        are for the whole mission. Each attempt shows its own charge.
      </small>
    </section>
  )
}

type Result = { key: string; data?: Trace; error?: string }

export function DeliveryLookup({
  o,
  link,
  mission,
}: {
  o: Overview
  link?: string
  mission?: string
}) {
  const [active, toggle] = useState(false)
  const [query, edit] = useState('')
  const [submitted, set] = useState('')
  const [version, refresh] = useState(0)
  const [result, display] = useState<Result>()
  const input = useRef<HTMLInputElement>(null)
  const reference = active ? (link ?? submitted) : ''
  const key = reference
    ? JSON.stringify([
        viewFor(o),
        reference,
        o.openIncidents,
        o.closedIncidents,
        o.boardHead,
        version,
        mission,
      ])
    : ''
  const url = '/v1/workspaces/' + o.workspace.id + '/delivery'
  const value = key && result?.key === key ? result : undefined
  useEffect(() => {
    if (active && !link) input.current?.focus()
  }, [active, link])
  useEffect(() => {
    if (!key) {
      display(undefined)
      return
    }
    const ac = new AbortController()
    void api<Trace>(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ reference }),
      signal: ac.signal,
    })
      .then((data) => {
        if (mission && data.mission !== mission)
          throw new Error('This link no longer matches the selected mission.')
        if (!ac.signal.aborted) display({ key, data })
      })
      .catch((e) => {
        if (!ac.signal.aborted) display({ key, error: errorText(e) })
      })
    return () => ac.abort()
  }, [url, key, reference, mission])
  return (
    <div className="deliveryLookup">
      <button
        className="plain"
        type="button"
        aria-expanded={active}
        onClick={() => {
          toggle(!active)
          set('')
          edit('')
          display(undefined)
        }}
      >
        <GitPullRequest size={15} />
        {link ? 'Inspect publication record' : 'Trace a publication link'}
        <ChevronDown size={14} className={active ? 'expanded' : ''} />
      </button>
      {active && (
        <section aria-label="Publication lookup">
          {!link && (
            <form
              onSubmit={(e) => {
                e.preventDefault()
                set(query.trim())
                refresh((v) => v + 1)
              }}
            >
              <label htmlFor="delivery-ref">
                Paste the exact pull request, branch, checks or issue comment link.
              </label>
              <div>
                <input
                  id="delivery-ref"
                  aria-label="Publication link"
                  ref={input}
                  placeholder="GitHub or local simulation link"
                  value={query}
                  autoComplete="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  maxLength={512}
                  onChange={(e) => {
                    edit(e.target.value)
                    set('')
                  }}
                />
                <button className="primary" disabled={!query.trim()} type="submit">
                  Trace link
                </button>
              </div>
              <small>Searches only this workspace. No external lookup.</small>
            </form>
          )}
          {value?.error ? (
            <Notice>{value.error}</Notice>
          ) : value?.data ? (
            <Trail o={o} data={value.data} onMission={!!mission} />
          ) : key ? (
            <p role="status">Finding the recorded delivery…</p>
          ) : null}
          {link && value?.error && (
            <button type="button" className="plain" onClick={() => refresh((v) => v + 1)}>
              Try again
            </button>
          )}
        </section>
      )}
    </div>
  )
}
