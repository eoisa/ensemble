import { useState } from 'react'
import { ArrowUpRight } from 'lucide-react'
import { date, errorText, money, NeedsRenewal, post } from './api'
import type { Mission } from './api'
import { Dialog, Notice } from './shared'
import { Dictation } from './voice'

export function Clarification({
  mission: m,
  voice,
  close,
  refresh,
}: {
  mission: Mission
  voice: boolean
  close: () => void
  refresh: () => void
}) {
  const [answer, set] = useState('')
  const [busy, sending] = useState(false)
  const [failure, failed] = useState('')
  const encoder = new TextEncoder()
  const available = Math.max(
    0,
    Math.min(2000, 4000 - encoder.encode(m.goal + '\n\nOwner clarification\n').length),
  )
  const bytes = encoder.encode(answer).length
  const allowed = !!answer.trim() && bytes <= available && !busy
  const [retry, keep] = useState<{ answer: string; key: ReturnType<typeof crypto.randomUUID> }>()
  async function submit() {
    if (!allowed) return
    sending(true)
    failed('')
    const key = retry?.answer === answer ? retry.key : crypto.randomUUID()
    keep({ answer, key })
    try {
      await post(
        '/v1/missions/' + m.id + '/commands',
        { action: 'clarify', revision: m.revision, generation: m.generation, text: answer },
        key,
      )
      close()
      refresh()
    } catch (e) {
      if (e instanceof NeedsRenewal) close()
      else {
        failed(errorText(e))
        refresh()
      }
    } finally {
      sending(false)
    }
  }
  return (
    <Dialog
      title="Add missing detail"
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
          <strong>Current objective</strong>
          <p>{m.goal}</p>
        </div>
        <div>
          <strong>
            {m.waitForOwner
              ? m.state === 'paused'
                ? 'Reason for pause'
                : 'Owner instruction'
              : m.blocker?.role === 'verifier'
                ? 'Verifier reported'
                : 'Lead reported'}
          </strong>
          <p>{m.result}</p>
        </div>
        <label>
          Your clarification
          <textarea
            rows={3}
            maxLength={available}
            value={answer}
            disabled={busy}
            onChange={(e) => set(e.target.value)}
            placeholder="Add the detail the team needs…"
          />
        </label>
        <div className="row spread">
          <small role={bytes > available ? 'alert' : undefined}>
            {available
              ? bytes.toLocaleString() + ' / ' + available.toLocaleString() + ' bytes'
              : 'The objective is full. Use Change objective instead.'}
          </small>
          {!busy && (
            <Dictation enabled={voice} accept={(s) => set((t) => [t, s].join(' ').trim())} />
          )}
        </div>
        <Notice>
          The team sees your reply and the current objective. Keep credentials and private details
          out.
        </Notice>
        <p>
          Start again with the same product source and permissions. Prior charges stay on the
          ledger. Approved increases expire.{' '}
          {m.localModel
            ? 96 - (m.deviceTurns ?? 0) + ' model calls left'
            : money((m.baseBudget ?? 0) - m.held - m.spent) + ' of the starting budget left'}
          . Due {date(m.expires)}.
        </p>
        {failure && <div role="alert">{failure}</div>}
        <div className="row spread">
          <button className="plain" type="button" disabled={busy} onClick={close}>
            Cancel
          </button>
          <button className="primary" type="submit" disabled={!allowed}>
            Start revision {m.revision + 1}
            <ArrowUpRight size={16} />
          </button>
        </div>
      </form>
    </Dialog>
  )
}
