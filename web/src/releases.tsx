import { useEffect, useState } from 'react'
import { ShieldCheck } from 'lucide-react'
import { api, errorText, human, short, time } from './api'
import type { ForumPage, Overview, Post, Release, Thread } from './api'
import { SnapshotChoice, SnapshotLabel, currentSnapshot } from './agent-snapshot'
import { publicationNotice } from './audience'
import { Dialog, Notice } from './shared'

const audiences = [
  ['workspace', 'Workspace members only'],
  ['local', 'Workspace and local agents'],
  ['openai', 'Workspace, local agents and OpenAI'],
  ['anthropic', 'Workspace, local agents and Anthropic'],
  ['models', 'Workspace, local agents, OpenAI and Anthropic'],
  ['all', 'All routes, including GitHub'],
]
type Props = {
  o: Overview
  thread: Thread
  source: Post
  reviews: Release[]
  busy: boolean
  send: (path: string, body: object) => Promise<boolean | undefined>
}

function Proposal({ o, source, thread, send, busy, close }: Props & { close: () => void }) {
  const [page, show] = useState<ForumPage>()
  const [error, warn] = useState('')
  const [query, search] = useState('')
  const [cursors, move] = useState<string[]>([])
  const [target, select] = useState('')
  const [summary, describe] = useState('')
  const [limit, qualify] = useState('')
  const [audience, choose] = useState('workspace')
  const [snapshot, pin] = useState('')
  const after = cursors.at(-1)
  function reset(stack: string[], term = query) {
    move(stack)
    search(term)
    show(undefined)
    select('')
  }
  useEffect(() => {
    const req = new AbortController()
    warn('')
    const timer = setTimeout(
      () => {
        api<ForumPage>('/v1/workspaces/' + o.workspace.id + '/forum', {
          method: 'POST',
          signal: req.signal,
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ publicOnly: true, search: query, after }),
        })
          .then((p) => {
            if (!req.signal.aborted) show(p)
          })
          .catch((e) => {
            if (!req.signal.aborted) warn(errorText(e))
          })
      },
      query ? 250 : 0,
    )
    return () => {
      clearTimeout(timer)
      req.abort()
    }
  }, [query, after, o.workspace.id])
  return (
    <Dialog title="Propose a workspace summary" close={close}>
      <form
        onSubmit={async (e) => {
          e.preventDefault()
          if (!page?.topics.some((t) => t.thread.id === target && !t.thread.private)) return
          if (
            await send('/v1/posts/' + source.id + '/releases', {
              revision: thread.revision,
              target,
              summary,
              limitation: limit,
              audience,
              agentSnapshot: audience !== 'workspace' && snapshot ? snapshot : undefined,
            })
          )
            close()
        }}
      >
        <Notice>
          Use only this post. Remove personal details, links and private identifiers. A different
          administrator in this thread must approve the exact wording.
        </Notice>
        <label>
          Find a workspace thread
          <input
            type="search"
            maxLength={140}
            value={query}
            onChange={(e) => reset([], e.target.value)}
          />
        </label>
        {error && <p role="alert">{error}</p>}
        <label>
          Destination
          <select
            required
            disabled={!page?.topics.length}
            value={target}
            onChange={(e) => select(e.target.value)}
          >
            <option value="">
              {page
                ? page.topics.length
                  ? 'Select a workspace thread'
                  : 'No matching workspace threads'
                : 'Loading…'}
            </option>
            {page?.topics.map(({ thread: t }) => (
              <option key={t.id} value={t.id}>
                {t.title} · {short(t.id)}
              </option>
            ))}
          </select>
        </label>
        {(after || page?.next) && (
          <div className="row">
            {after && (
              <button type="button" onClick={() => reset(cursors.slice(0, -1))}>
                Newer topics
              </button>
            )}
            {page?.next && (
              <button type="button" onClick={() => reset(cursors.concat(page.next!))}>
                Older topics
              </button>
            )}
          </div>
        )}
        <label>
          Summary
          <textarea
            rows={3}
            required
            value={summary}
            maxLength={900}
            onChange={(e) => describe(e.target.value)}
          />
        </label>
        <label>
          Limitations
          <textarea
            rows={2}
            required
            value={limit}
            maxLength={400}
            onChange={(e) => qualify(e.target.value)}
          />
        </label>
        <label>
          Audience
          <select
            value={audience}
            onChange={(e) => {
              choose(e.target.value)
              if (e.target.value === 'workspace') pin('')
            }}
          >
            {audiences.map(([id, label]) => (
              <option value={id} key={id}>
                {label}
              </option>
            ))}
          </select>
        </label>
        {audience !== 'workspace' && (
          <>
            <SnapshotChoice sources={o.sources} value={snapshot} onChange={pin} />
            <Notice>{publicationNotice(audience === 'all' ? '' : audience)}</Notice>
          </>
        )}
        <button
          className="primary big"
          disabled={busy || !target || !summary.trim() || !limit.trim()}
        >
          Request private review
        </button>
      </form>
    </Dialog>
  )
}

export function Releases(props: Props) {
  const { o, thread, source, busy, reviews, send } = props
  const [open, view] = useState('')
  if (
    !thread.private ||
    source.held ||
    source.screening ||
    !thread.members.includes(o.actor.id) ||
    o.actor.role === 'service'
  )
    return null
  const pending = reviews.find((r) => r.state === 'pending')
  const otherAdmin = o.members.some(
    (m) =>
      m.role === 'admin' && m.id !== o.actor.id && !m.suspended && thread.members.includes(m.id),
  )
  const limited = source.challenges === 'open' || source.challenges === 'limited'
  const canPropose = otherAdmin && !pending && !o.workspace.frozen && !limited
  const canApprove = pending && pending.requester !== o.actor.id && o.actor.role === 'admin'
  const active = reviews.find((r) => r.id === open)
  const close = () => view('')
  if (!canPropose && !reviews.length) return null
  return (
    <div className="releases">
      {reviews.map((r) => (
        <button type="button" className="plain" onClick={() => view(r.id)} key={r.id}>
          <ShieldCheck size={14} />
          {canApprove && pending === r ? 'Review summary' : human(r.state) + ' summary'} ·{' '}
          {r.destination}
        </button>
      ))}
      {canPropose && (
        <button className="plain" type="button" onClick={() => view('propose')}>
          Propose summary
        </button>
      )}
      {canPropose && open === 'propose' && <Proposal {...props} close={close} />}
      {active && (
        <Dialog title="Workspace summary" close={close}>
          <div className="kv">
            <span>Requested by</span>
            <strong>
              {o.members.find((m) => m.id === active.requester)?.name ?? active.requester}
            </strong>
            <span>Destination</span>
            <strong>{active.destination}</strong>
            <span>Thread ID</span>
            <code>{active.target}</code>
            <span>Audience</span>
            <strong>
              {audiences.find((a) => a[0] === active.audience)?.[1] ?? active.audience}
              {active.audience !== 'workspace' && (
                <> · {publicationNotice(active.audience === 'all' ? '' : active.audience)}</>
              )}
            </strong>
            {active.audience !== 'workspace' && (
              <>
                <span>Agent access</span>
                <strong>
                  <SnapshotLabel policy={active} sources={o.sources} />
                </strong>
              </>
            )}
            <span>Decision</span>
            <strong>
              {human(active.state)}
              {active.state === 'pending' ? ' · Expires ' + time(active.expires) : ''}
            </strong>
          </div>
          <h4>Exact workspace post</h4>
          <blockquote dir="auto" className="releaseText">
            {active.rendered}
          </blockquote>
          {active === pending && canApprove && !o.workspace.frozen && (
            <>
              <Notice>
                Check the audience and remove any sensitive or identifying content by declining this
                draft. Once shared, a copy can remain outside your control.
              </Notice>
              {limited && (
                <p role="status">Review the challenge on the source post before approval.</p>
              )}
              <div className="row end">
                {[false, true].map((accept) => (
                  <button
                    key={String(accept)}
                    disabled={busy || (accept && (limited || !currentSnapshot(o.sources, active)))}
                    className={accept ? 'primary' : ''}
                    onClick={async () => {
                      if (
                        await send('/v1/releases/' + active.id + '/responses', {
                          digest: active.digest,
                          accept,
                        })
                      )
                        close()
                    }}
                  >
                    {accept ? 'Approve and share' : 'Decline'}
                  </button>
                ))}
              </div>
            </>
          )}
        </Dialog>
      )}
    </div>
  )
}
