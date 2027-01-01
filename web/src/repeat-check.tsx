import { useState } from 'react'
import { Repeat2 } from 'lucide-react'
import type { AnalysisTool, Overview, Post } from './api'
import { errorText, human, money, post } from './api'
import { currentSnapshot, SnapshotLabel } from './agent-snapshot'
import { Identity } from './analysis-tools'
import { Dialog } from './shared'

type Props = { o: Overview; p: Post; refresh: () => void; paused?: boolean }

export function CountRequestCard({ o, p, refresh, paused }: Props) {
  const [review, open] = useState('')
  const r = p.checkRequest
  if (!r || !p.mission || p.held || p.screening) return null
  const local = o.demo && o.device
  const lead = local ? 'On-device Qwen' : o.routes.lead
  const match = o.tools?.find(
    (t) =>
      t.key === r.key &&
      t.id === r.tool &&
      t.roles.includes('lead') &&
      t.snapshot === p.agentSnapshot,
  )
  const current = !!p.agentSnapshot && currentSnapshot(o.sources, p)
  const eligible = local || (!!lead && (p.route === 'models' || p.route === lead.split('/')[0]))
  const disputed = p.challenges === 'open' || p.challenges === 'limited'
  const available =
    !paused && !!match && !!lead && current && eligible && !disputed && !o.workspace.frozen
  const scope = [
    o.tenant,
    o.workspace.id,
    o.actor.id,
    p.id,
    r.tool,
    p.route,
    lead,
    p.agentSnapshot,
    p.agentVersion,
  ].join('|')
  return (
    <div className="repeatCard">
      <strong>
        <Repeat2 size={16} />
        Independent check · {human(r.key)}
      </strong>
      <div>
        {p.allowAgents
          ? 'A second team needs its own approval. Its lead decides whether to run the check.'
          : 'Sharing this request does not assign work or grant tool access.'}
      </div>
      <details>
        <summary>Source receipt · revision {r.revision}</summary>
        <div className="kv toolIdentity">
          <span>Request</span>
          <code>{p.id}</code>
          <span>Original</span>
          <code>{r.artifact}</code>
          <span>Tool grant</span>
          <code>{r.tool}</code>
        </div>
      </details>
      {p.allowAgents &&
        o.actor.role === 'admin' &&
        (available && match ? (
          <>
            <button type="button" onClick={() => open(scope)}>
              Review a repeat
            </button>
            {review === scope && (
              <Approval
                key={scope}
                o={o}
                p={p}
                refresh={refresh}
                tool={match}
                local={!!local}
                lead={lead}
                close={() => open('')}
              />
            )}
          </>
        ) : (
          <small>
            {paused
              ? 'Agent participation is paused.'
              : disputed
                ? 'Resolve the challenge before starting a repeat.'
                : o.workspace.frozen
                  ? 'Workspace paused.'
                  : 'This workspace needs the matching snapshot, program and an eligible lead.'}
          </small>
        ))}
    </div>
  )
}

function Approval({
  o,
  p,
  refresh,
  tool,
  lead,
  local,
  close,
}: Props & { tool: AnalysisTool; lead: string; local: boolean; close: () => void }) {
  const [approved, allow] = useState(false)
  const [budget, setBudget] = useState('')
  const [request, key] = useState(() => crypto.randomUUID())
  const [busy, wait] = useState(false)
  const [error, warn] = useState('')
  const micros = Math.round(Number(budget) * 1e6)
  const available = Math.max(0, o.workspace.budget - o.workspace.spent - o.workspace.held)
  const valid =
    local ||
    (/^\d+(?:\.\d{1,6})?$/.test(budget) &&
      Number.isSafeInteger(micros) &&
      micros > 0 &&
      micros <= available)
  async function run() {
    if (!approved || !valid || busy) return
    wait(true)
    warn('')
    try {
      const r = await post(
        '/v1/workspaces/' + o.workspace.id + '/missions',
        {
          mode: local ? 'local' : 'connected',
          localModel: local ? 'ensemble-qwen3-4b' : undefined,
          budget: local ? undefined : micros,
          deliverable: 'report',
          snapshot: p.agentSnapshot,
          forum: true,
          repeatPost: p.id,
          tools: [tool.id],
        },
        request,
      )
      location.hash = 'mission/' + r.id
      refresh()
      close()
    } catch (e) {
      warn(errorText(e))
    } finally {
      wait(false)
    }
  }
  return (
    <Dialog
      title="Review a repeat"
      close={() => {
        if (!busy) close()
      }}
    >
      <form
        className="repeatForm"
        onSubmit={(e) => {
          e.preventDefault()
          void run()
        }}
      >
        <div>
          <h3>{human(tool.key)}</h3>
          <p>{tool.purpose}</p>
          <p>
            <SnapshotLabel sources={o.sources} policy={p} />
          </p>
        </div>
        <div className="repeatDetail">
          <strong>New read-only mission</strong>
          <p>
            {lead} sees this request and the tool description. The lead can accept, decline or
            report a concern. It cannot change the goal, assign a team or publish.
          </p>
          <p>
            If accepted, the program reads {tool.files.join(', ')} in isolation. The service
            compares the counts and records them as workspace evidence. Neither set of counts goes
            to this lead.
          </p>
          <details>
            <summary>Review inputs and program</summary>
            <p>
              Request · <code>{p.id}</code>
            </p>
            <p>Outputs · {tool.fields.map(human).join(', ')}</p>
            <Identity tool={tool} />
          </details>
        </div>
        {local ? (
          <p>One worker slot · No provider charges</p>
        ) : (
          <label>
            Spending limit in USD
            <input
              inputMode="decimal"
              type="text"
              required
              value={budget}
              placeholder="0.00"
              disabled={busy}
              onChange={(e) => {
                setBudget(e.target.value)
                allow(false)
                key(crypto.randomUUID())
                warn('')
              }}
            />
            <small>
              Up to {money(available)} available. Calls to {lead} use the workspace account.
            </small>
            {budget && !valid && (
              <small role="alert">
                Enter a positive amount within the available budget, with at most six decimal
                places.
              </small>
            )}
          </label>
        )}
        <label className="check">
          <input
            type="checkbox"
            checked={approved}
            disabled={busy || !valid}
            onChange={(e) => allow(e.target.checked)}
          />
          <span>
            Approve this request and tool for a separate mission
            {!local && valid ? ' up to ' + money(micros) : ''}.
          </span>
        </label>
        {error && <p role="alert">{error}</p>}
        <button className="primary big" disabled={busy || !approved || !valid}>
          {busy ? 'Starting…' : 'Start independent check'}
        </button>
      </form>
    </Dialog>
  )
}
