import { useEffect, useState } from 'react'
import { Dialog } from './shared'
import { Boxes, CheckCircle2 } from 'lucide-react'
import type { AnalysisTool, Mission, ToolGrant, ToolProof } from './api'
import { human, api, errorText } from './api'
import './analysis-tools.css'

function Identity({ tool }: { tool: AnalysisTool }) {
  return (
    <div className="kv toolIdentity">
      <span>Files supplied</span>
      <code>{tool.files.join(', ')}</code>
      <span>Can request</span>
      <span>{tool.roles.map(human).join(', ')}</span>
      <span>Grant</span>
      <code>{tool.id}</code>
      <span>Program</span>
      <code>{tool.sha256}</code>
      <span>Source</span>
      <code>{tool.source}</code>
    </div>
  )
}

export function ToolPicker({
  tools,
  selected,
  change,
  stale,
}: {
  tools: AnalysisTool[]
  selected: string[]
  change: (v: string[]) => void
  stale: boolean
}) {
  return (
    <section className="toolPicker" aria-label="Analysis tools">
      <h4>
        <Boxes size={16} />
        Analysis tools <small>{selected.length} of 4 allowed</small>
      </h4>
      <p>
        Allow the team to run a read-only program on the original files. Counts become workspace
        evidence and can reach the selected models. Each tool can run once per revision, with up to
        three attempts across the mission and six seconds per attempt.
      </p>
      {stale && (
        <button type="button" onClick={() => change([])}>
          Clear changed selection
        </button>
      )}
      {tools.map((tool) => {
        const on = selected.includes(tool.id)
        return (
          <div className="toolItem" key={tool.id}>
            <label className="check">
              <input
                type="checkbox"
                checked={on}
                disabled={stale || (!on && selected.length >= 4)}
                onChange={() =>
                  change(on ? selected.filter((v) => v !== tool.id) : [...selected, tool.id])
                }
              />
              <span>
                <strong>Allow {human(tool.key)}</strong>
                <span>{tool.purpose}</span>
              </span>
            </label>
            <details>
              <summary>Inputs and permissions</summary>
              <p>Outputs · {tool.fields.map(human).join(', ')}</p>
              <Identity tool={tool} />
            </details>
          </div>
        )
      })}
    </section>
  )
}

function usage(tool: ToolGrant, m: Mission) {
  if (tool.revision !== m.revision) return 'Unused this revision'
  if (tool.result) return 'Counts returned'
  if (m.state === 'cancelled' || m.state === 'delivered' || m.state === 'blocked')
    return 'No result'
  if (m.state === 'paused') return 'Paused'
  return 'Requested'
}

export function ToolUsage({ mission: m, inspect }: { mission: Mission; inspect: boolean }) {
  const [open, show] = useState(false)
  if (!m.tools?.length || (m.withheldThrough ?? 0) >= m.revision) return null
  return (
    <section className="toolLedger" aria-label="Tool permissions">
      <div className="row spread">
        <h4>Tool permissions</h4>
        {inspect && (
          <button className="link plain" onClick={() => show(true)}>
            Inspect model requests
          </button>
        )}
      </div>
      {open && inspect && (
        <Dialog title="Analysis in model requests" close={() => show(false)}>
          <Recipients m={m} />
        </Dialog>
      )}
      {m.tools.map((tool) => (
        <details key={tool.id}>
          <summary>
            <span>{human(tool.key)}</span> · {usage(tool, m)}
          </summary>
          <p>{tool.purpose}</p>
          <p>Attempts across revisions · {tool.attempts ?? 0} of 3</p>
          <Identity tool={tool} />
        </details>
      ))}
    </section>
  )
}

export function ToolCounts({ proof: p }: { proof: ToolProof }) {
  return (
    <section className="toolCounts" aria-label={human(p.key) + ' counts'}>
      <p>
        <CheckCircle2 size={15} />
        Requested by {human(p.requesterRole)} · Attempt {p.attempt}
      </p>
      <dl>
        {p.fields.map((field, i) => (
          <div key={field}>
            <dt>{human(field)}</dt>
            <dd>{p.values[i].toLocaleString()}</dd>
          </div>
        ))}
      </dl>
      <p>{p.purpose}</p>
      <details>
        <summary>Program and input receipt</summary>
        <Identity tool={p} />
        <div className="kv toolIdentity">
          <span>Tool input</span>
          <code>{p.input}</code>
          <span>Parent task</span>
          <code>{p.parent}</code>
          <span>Requested by</span>
          <code>{p.requestedBy}</code>
        </div>
      </details>
    </section>
  )
}

type Audit = {
  mission: string
  revision: number
  items: {
    id: string
    key: string
    state: string
    requests: number
    counts?: { artifact: string; body: string }
    audience: { role: string; provider: string; requests: number }[]
  }[]
}

function Recipients({ m }: { m: Mission }) {
  const [rows, display] = useState<Audit['items']>()
  const [error, warn] = useState('')
  const [revision, refresh] = useState(0)
  useEffect(() => {
    const request = new AbortController()
    warn('')
    display(undefined)
    api<Audit>('/v1/missions/' + encodeURIComponent(m.id) + '/analysis', { signal: request.signal })
      .then((data) => {
        if (request.signal.aborted) return
        if (
          data.mission !== m.id ||
          data.revision !== m.revision ||
          !Array.isArray(data.items) ||
          data.items.length !== m.tools?.length ||
          data.items.some(
            (row) =>
              !m.tools?.some(
                (t) =>
                  t.id === row.id &&
                  t.key === row.key &&
                  (t.revision === m.revision ? t.result : undefined) === row.counts?.artifact,
              ),
          )
        )
          throw new Error('Review the current revision and tool permissions.')
        display(data.items)
      })
      .catch((e) => {
        if (!request.signal.aborted) warn(errorText(e))
      })
    return () => request.abort()
  }, [m.id, m.revision, m.state, revision])
  return (
    <div className="toolAudience">
      <div className="row spread">
        <strong>Revision {m.revision}</strong>
        <button className="plain link" onClick={() => refresh((v) => v + 1)}>
          Refresh
        </button>
      </div>
      <p>
        Each row counts requests approved with the complete result in the analysis field. A transfer
        can fail after approval. Mentions and partial copies are excluded.
      </p>
      {error && <p role="alert">{error}</p>}
      {!rows && !error && <p>Checking request receipts…</p>}
      {rows?.map((row) => (
        <section key={row.id}>
          <h4>
            {human(row.key)} · {row.requests.toLocaleString()} approved{' '}
            {row.requests === 1 ? 'request' : 'requests'}
          </h4>
          {row.counts ? (
            <>
              <code>{row.counts.artifact}</code>
              <p>{row.counts.body}</p>
            </>
          ) : (
            <p>
              {row.state === 'unused'
                ? 'Unused this revision.'
                : 'No counts accepted this revision.'}
            </p>
          )}
          {row.audience?.map((a) => (
            <div className="toolRoute" key={a.provider + a.role}>
              <span>
                {human(a.role)}
                <code>{a.provider}</code>
              </span>
              <strong>{a.requests.toLocaleString()}</strong>
            </div>
          ))}
        </section>
      ))}
    </div>
  )
}
