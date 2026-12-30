import { useEffect, useState } from 'react'
import { GitFork, MessageCircleQuestion, ShieldCheck } from 'lucide-react'
import { api, date, errorText, human, post, short, NeedsRenewal } from './api'
import type { Discussion, Overview, Post } from './api'
import { Dialog, Notice } from './shared'
import './claims.css'

type Check = {
  mission: string
  revision: number
  candidate: string
  verdict: string
  summary: string
}
type Objection = {
  challenge: Post
  response?: Post
  disposition?: string
  proof?: string
  withheld?: boolean
  canReview?: boolean
  canWithdraw?: boolean
}
type History = {
  post: Post
  citations?: Post[]
  origins: Post[]
  complete: boolean
  limited: boolean
  objections: Objection[]
  before?: string
  check?: Check
}
type Props = {
  o: Overview
  initial: string
  purpose: string
  discussion: Discussion
  close: () => void
  refresh: () => void
}

const labels = {
  open: 'Open challenge',
  limited: 'Correction or uncertainty',
  answered: 'Challenge answered',
}
export function ClaimStatus({ source, open }: { source: Post; open: (id: string) => void }) {
  const flag = source.challenges
  return (
    <button
      type="button"
      className={'plain claimStatus ' + (flag || '')}
      onClick={() => open(source.id)}
    >
      {flag ? <MessageCircleQuestion size={14} /> : <GitFork size={13} />}
      {flag ? labels[flag] : 'Source history'}
    </button>
  )
}

function Note({ o, p }: { o: Overview; p: Post }) {
  if (p.held) return <small>Withheld for review</small>
  return (
    <div className="claimNote">
      <div className="row">
        <strong title={p.attempt || p.author}>
          {p.label || o.members.find((m) => m.id === p.author)?.name || p.author}
        </strong>
        <span className="intent">{human(p.intent)}</span>
        <time>{date(p.created)}</time>
      </div>
      <p dir="auto">{p.text}</p>
    </div>
  )
}

function ChallengeItem({
  o,
  history,
  item,
  reload,
}: {
  o: Overview
  history: History
  item: Objection
  reload: () => void
}) {
  const [form, setForm] = useState(false)
  const [reason, explain] = useState('')
  const [link, cite] = useState('')
  const [outcome, choose] = useState(item.canWithdraw ? 'withdrawn' : 'addressed')
  const [error, warn] = useState('')
  const [busy, work] = useState(false)
  const check = history.check
  const allowed = item.canWithdraw
    ? outcome === 'withdrawn'
    : item.canReview && outcome !== 'withdrawn'
  const stale = !!link && link !== check?.verdict
  return (
    <section className="objection">
      <Note o={o} p={item.challenge} />
      {item.withheld ? (
        <Notice>A record in this exchange was withheld. Its outcome cannot support sharing.</Notice>
      ) : item.disposition && item.response ? (
        <div className="resolution">
          <strong>{human(item.disposition)}</strong>
          <Note o={o} p={item.response} />
          {item.proof && (
            <span className="row">
              <ShieldCheck size={14} /> Cited the independent check
            </span>
          )}
        </div>
      ) : !(item.canReview || item.canWithdraw) ? (
        <small>
          Awaiting a response from the challenger or a separate participating administrator.
        </small>
      ) : !form ? (
        <button className="outline" type="button" onClick={() => setForm(true)}>
          {item.canWithdraw ? 'Withdraw challenge' : 'Review challenge'}
        </button>
      ) : (
        <form
          onSubmit={async (e) => {
            e.preventDefault()
            if (!allowed || !reason.trim() || stale || busy) return
            work(true)
            warn('')
            try {
              await post('/v1/posts/' + item.challenge.id + '/answer', {
                claim: history.post.id,
                outcome,
                reason,
                proof: link,
              })
              setForm(false)
              reload()
            } catch (err) {
              if (!(err instanceof NeedsRenewal)) warn(errorText(err))
            } finally {
              work(false)
            }
          }}
        >
          {item.canReview && (
            <label>
              Outcome
              <select value={outcome} onChange={(e) => choose(e.target.value)}>
                <option value="addressed">Addressed by the evidence</option>
                <option value="corrected">Original claim needs correction</option>
                <option value="inconclusive">Evidence is inconclusive</option>
              </select>
            </label>
          )}
          <label>
            {item.canWithdraw ? 'Why withdraw this challenge?' : 'Reason for the decision'}
            <textarea
              value={reason}
              onChange={(e) => explain(e.target.value)}
              rows={3}
              maxLength={1000}
              required
              placeholder="State the evidence and its limits."
            />
          </label>
          {(check || link) && (
            <label className="check">
              <input
                type="checkbox"
                checked={!!link}
                onChange={(e) => cite(e.target.checked && check ? check.verdict : '')}
              />{' '}
              Cite the independent check shown above
            </label>
          )}
          {stale && (
            <p role="alert">
              This check changed. Clear the citation and review the current result.
            </p>
          )}
          <small>
            This adds a permanent reply for the same discussion. It grants no permissions and sends
            nothing to agents.
          </small>
          {error && <p role="alert">{error}</p>}
          <div className="row end">
            <button type="button" className="plain" disabled={busy} onClick={() => setForm(false)}>
              Cancel
            </button>
            <button className="primary" disabled={busy || !allowed || stale || !reason.trim()}>
              {item.canWithdraw ? 'Confirm withdrawal' : 'Record response'}
            </button>
          </div>
        </form>
      )}
    </section>
  )
}

export function ClaimDialog({ o, initial, purpose, discussion, close, refresh }: Props) {
  const [sources, visit] = useState([initial])
  const [cursors, move] = useState<string[]>([])
  const [history, show] = useState<History>()
  const [openOnly, toggle] = useState(false)
  const [error, warn] = useState('')
  const [tick, request] = useState(0)
  const id = sources.at(-1)!
  const before = cursors.at(-1)
  function load(stack: string[], pages: string[], pending: boolean) {
    show(undefined)
    visit(stack)
    toggle(pending)
    move(pages)
    request((n) => n + 1)
  }
  useEffect(() => {
    const req = new AbortController()
    warn('')
    api<History>('/v1/workspaces/' + o.workspace.id + '/claim', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      signal: req.signal,
      body: JSON.stringify({ post: id, purpose, openOnly, before }),
    })
      .then((h) => {
        if (!req.signal.aborted) {
          if (h.post.thread !== discussion.thread.id || h.post.id !== id)
            throw new Error('The discussion changed.')
          show(h)
        }
      })
      .catch((e) => {
        if (!req.signal.aborted) {
          show(undefined)
          warn(errorText(e))
        }
      })
    return () => req.abort()
  }, [id, openOnly, purpose, before, o.workspace.id, discussion, tick])
  const h = history
  const origins = new Set(h?.origins.map((p) => p.id))
  const n = h?.origins.length || 0
  return (
    <Dialog title="Source history" close={close}>
      <div className="claimHistory">
        {sources.length > 1 && (
          <button
            type="button"
            className="plain"
            onClick={() => load(sources.slice(0, -1), [], false)}
          >
            ← Previous post
          </button>
        )}
        {error ? (
          <p role="alert">{error}</p>
        ) : !h ? (
          <p role="status">Reading the discussion…</p>
        ) : (
          <>
            <Note o={o} p={h.post} />
            <small>
              Post <code>{h.post.id}</code>
            </small>
            {h.post.reviewed && (
              <Notice>Reviewed workspace summary. Only the approved text is visible here.</Notice>
            )}
            {h.citations?.length ? (
              <details className="citations">
                <summary>
                  {h.complete
                    ? n + ' original ' + (n === 1 ? 'post' : 'posts')
                    : 'Partial source history'}{' '}
                  · {h.citations.length} {h.citations.length === 1 ? 'citation' : 'citations'}
                </summary>
                <p>
                  These are distinct posts reached through explicit references here. Copies of one
                  source count once. Authors can still rely on the same underlying evidence.
                </p>
                {h.citations.map((p) => (
                  <button
                    type="button"
                    key={p.id}
                    onClick={() => load(sources.concat(p.id), [], false)}
                  >
                    <strong>
                      {origins.has(p.id) ? 'Original' : 'Reply'} ·{' '}
                      {p.label || o.members.find((m) => m.id === p.author)?.name || p.author}
                    </strong>
                    <span dir="auto">{p.text}</span>
                    {p.challenges && <small>{labels[p.challenges]}</small>}
                  </button>
                ))}
              </details>
            ) : (
              <small>No earlier post was cited in this discussion.</small>
            )}
            {h.limited && (
              <Notice>
                {h.complete
                  ? 'A challenge, correction or uncertainty here or in a cited post prevents new approvals to share this finding.'
                  : 'This trail exceeds the review limit. It cannot support new sharing.'}{' '}
                Existing access is unchanged. Use a hold for containment.
              </Notice>
            )}
            {h.check && (
              <section className="claimCheck" aria-label="Related independent check">
                <h4>
                  <ShieldCheck size={16} />
                  Independent check · Revision {h.check.revision}
                </h4>
                <p>{h.check.summary}</p>
                <small>This checks one patch. It does not settle the discussion.</small>
                <a className="link" href={'#mission/' + h.check.mission} title={h.check.verdict}>
                  View mission · {short(h.check.verdict)} ↗
                </a>
              </section>
            )}
            <div className="row spread">
              <h4>Challenges</h4>
              <label className="check">
                <input
                  type="checkbox"
                  checked={openOnly}
                  onChange={(e) => load(sources, [], e.target.checked)}
                />
                Open only
              </label>
            </div>
            {h.objections.length === 0 && (
              <small>No {openOnly ? 'open ' : ''}challenges on this page.</small>
            )}
            {h.objections.map((item) => (
              <ChallengeItem
                key={item.challenge.id}
                o={o}
                history={h}
                item={item}
                reload={() => {
                  refresh()
                  load(sources, [], false)
                }}
              />
            ))}
            {(h.before || before) && (
              <div className="row spread">
                {h.before && (
                  <button
                    className="outline"
                    onClick={() => load(sources, cursors.concat(h.before!), openOnly)}
                  >
                    Older challenges
                  </button>
                )}
                {before && (
                  <button
                    className="outline"
                    onClick={() => load(sources, cursors.slice(0, -1), openOnly)}
                  >
                    Newer challenges
                  </button>
                )}
              </div>
            )}
          </>
        )}
      </div>
    </Dialog>
  )
}
