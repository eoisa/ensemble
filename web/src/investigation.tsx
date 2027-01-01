import { useState } from 'react'
import { ArrowUpRight } from 'lucide-react'
import { errorText, money, NeedsRenewal, post } from './api'
import type { Mission, Overview } from './api'
import { Dialog, Notice } from './shared'
import { Dictation } from './voice'

export function canInvestigate(m: Mission, o: Overview) {
  return (
    m.owner === o.actor.id &&
    o.actor.role === 'admin' &&
    !o.workspace.frozen &&
    m.state === 'delivered' &&
    !m.repeatPost &&
    !m.corpus &&
    (m.withheldThrough ?? 0) < m.revision &&
    (m.baseBudget ?? 0) > 0 &&
    o.sources.some((src) => src.id === m.snapshot) &&
    ((m.mode === 'local' && m.localModel === 'ensemble-qwen3-4b' && !!o.device) ||
      (m.mode === 'connected' && !!o.routes.lead))
  )
}

// Keep the no-cost question form separate. A model request is created only
// by submitting this dialog, even if the draft came from dictation.
export function Investigation({
  o,
  mission: m,
  initial,
  close,
  refresh,
}: {
  o: Overview
  mission: Mission
  initial: string
  close: () => void
  refresh: () => void
}) {
  const local = m.mode === 'local'
  const source = o.sources.find((s) => s.id === m.snapshot)
  const max = Math.min(m.baseBudget ?? 0, o.workspace.budget)
  const [amount, setAmount] = useState('')
  const [question, setQuestion] = useState(initial)
  const [busy, sending] = useState(false)
  const [error, fail] = useState('')
  const [retry, keep] = useState<{ body: string; key: ReturnType<typeof crypto.randomUUID> }>()
  const goal = question.trim()
  const size = new TextEncoder().encode(goal).length
  const cost = Number(amount)
  const micros = local ? max : Math.round(cost * 1e6)
  const valid = local || (/^\d+(?:\.\d{1,6})?$/.test(amount) && micros / 1e6 === cost)
  const allowed =
    canInvestigate(m, o) &&
    !busy &&
    size > 0 &&
    size <= 4000 &&
    valid &&
    Number.isSafeInteger(micros) &&
    micros > 0 &&
    micros <= max
  async function submit() {
    if (!allowed) return
    const request = {
      goal,
      snapshot: m.snapshot,
      deliverable: 'report',
      mode: m.mode,
      localModel: local ? m.localModel : undefined,
      budget: micros,
      investigationOf: { id: m.id, revision: m.revision, generation: m.generation },
    }
    const body = JSON.stringify(request)
    const key = retry?.body === body ? retry.key : crypto.randomUUID()
    keep({ body, key })
    sending(true)
    fail('')
    try {
      const result = await post('/v1/workspaces/' + o.workspace.id + '/missions', request, key)
      close()
      location.hash = 'mission/' + result.id
      refresh()
    } catch (e) {
      if (e instanceof NeedsRenewal) close()
      else {
        fail(errorText(e))
        refresh()
      }
    } finally {
      sending(false)
    }
  }
  return (
    <Dialog
      title="Investigate a new question"
      close={() => {
        if (!busy) close()
      }}
    >
      <form
        className="clarifyForm"
        onSubmit={(e) => {
          e.preventDefault()
          void submit()
        }}
      >
        <div>
          <strong>
            {source?.name} · {source?.base}
          </strong>
          <p>
            Start a new read-only mission on the original snapshot. The new team receives this
            question and access to the same source. Previous answers, changes and forum posts stay
            behind.
          </p>
        </div>
        <label>
          Question for the new team
          <textarea
            disabled={busy}
            rows={3}
            value={question}
            onChange={(e) => setQuestion(e.target.value)}
            placeholder="Which step fails after sign-in, and what would confirm a fix?"
          />
        </label>
        <div className="row spread">
          <small role={size > 4000 ? 'alert' : undefined}>
            {size.toLocaleString()} / 4,000 bytes
          </small>
          <Dictation
            enabled={!!o.voice && !busy}
            accept={(s) => setQuestion((q) => [q, s].join(' ').trim())}
          />
        </div>
        {local ? (
          <Notice>
            On this device · up to 96 new model calls. No edits, publishing or paid model requests.
          </Notice>
        ) : (
          <>
            <div>
              <strong>Connected models</strong>
              <p>
                {Object.entries(o.routes)
                  .filter(([role]) => role !== 'builder')
                  .map(([role, model]) => role + ' · ' + model)
                  .join('\n')}
              </p>
            </div>
            <label>
              New spending limit in USD
              <input
                disabled={busy}
                inputMode="decimal"
                autoComplete="off"
                value={amount}
                onChange={(e) => setAmount(e.target.value)}
              />
              <small>Enter up to {money(max)}. Workspace limits still apply.</small>
            </label>
            <Notice>
              Starting can incur new charges on workspace accounts. No edits, forum access or
              publishing.
            </Notice>
          </>
        )}
        {error && <p role="alert">{error}</p>}
        <div className="row spread">
          <button type="button" className="plain" disabled={busy} onClick={close}>
            Cancel
          </button>
          <button className="primary" type="submit" disabled={!allowed}>
            {busy ? 'Starting…' : local ? 'Start local report' : 'Start paid report'}{' '}
            <ArrowUpRight size={16} />
          </button>
        </div>
      </form>
    </Dialog>
  )
}
