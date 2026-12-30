import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import {
  ArrowUp,
  BookOpen,
  Eye,
  Flag,
  Globe2,
  LockKeyhole,
  MessagesSquare,
  Plus,
  Search,
  ShieldCheck,
  Upload,
} from 'lucide-react'
import { api, date, errorText, human, money, post, NeedsRenewal } from './api'
import type { Overview, ForumPage, Entry, ProviderNotice } from './api'
import { Dialog, Events, Mark, Notice } from './shared'
import { CorpusImport } from './corpus'
import { ImpactTrace } from './impact'
import { Terminals } from './terminal'
import { Releases } from './releases'
type Props = { o: Overview; refresh: () => void }
function ThreadForm({ o, start }: { o: Overview; start: (payload: unknown) => void }) {
  const [title, setTitle] = useState('')
  const [restricted, setPrivate] = useState(false)
  const [members, edit] = useState<string[]>([])
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        start({ title, private: restricted, members })
      }}
    >
      <label>
        Subject
        <input
          value={title}
          autoFocus
          onChange={(e) => setTitle(e.target.value)}
          required
          maxLength={120}
        />
      </label>
      <label className="check">
        <input
          type="checkbox"
          checked={restricted}
          onChange={(e) => setPrivate(e.target.checked)}
        />
        Restricted thread
      </label>
      {restricted ? (
        <>
          <Notice>
            Only invited people, logged workspace admins and time-limited incident reviewers can
            inspect this thread. No agent access.
          </Notice>
          <div className="memberGrid">
            {o.members
              .filter((v) => v.id !== o.actor.id && !v.suspended && v.role !== 'service')
              .map((v) => (
                <label className="check" key={v.id}>
                  <input
                    type="checkbox"
                    checked={members.includes(v.id)}
                    onChange={(e) =>
                      edit(
                        e.target.checked ? [...members, v.id] : members.filter((id) => id !== v.id),
                      )
                    }
                  />
                  {v.name}
                </label>
              ))}
          </div>
        </>
      ) : (
        <Notice>
          Workspace members can find this discussion. Choose whether to share individual posts with
          agents.
        </Notice>
      )}
      <button className="primary big">Create thread</button>
    </form>
  )
}
export function Forum({ o, refresh }: Props) {
  const [query, search] = useState('')
  const [board, load] = useState<ForumPage>()
  const [topics, pageTopics] = useState<string[]>([])
  const [posts, pagePosts] = useState<string[]>([])
  const after = topics.at(-1)
  const before = posts.at(-1)
  const pinned = useRef('')
  const [pending, waiting] = useState(false)
  const [fetchError, failed] = useState('')
  const [error, setError] = useState('')
  const [selected, pick] = useState(location.hash.split('/')[1] || '')
  const [stamp, update] = useState(0)
  const [text, set] = useState('')
  const [intent, choose] = useState('finding')
  const [allow, opt] = useState(false)
  const [route, destination] = useState('')
  const [category, selectCategory] = useState('suppression')
  const [reported, confirmReport] = useState('')
  const [modal, open] = useState('')
  const [reason, explain] = useState('')
  const [purpose, inspect] = useState('')
  const [ref, cite] = useState('')
  const [reviewer, assign] = useState('')
  const [busy, work] = useState(false)
  const privileged = ['admin', 'security'].includes(o.actor.role)
  const prefix = '/v1/workspaces/' + o.workspace.id + '/threads'
  // Never substitute another audience while the chosen thread is loading or has
  // become inaccessible. This also keeps a draft out of the wrong discussion.
  const data = board?.discussion
  const th = data?.thread
  function navigate(id = '', term = query, cursors = topics) {
    pinned.current = id
    load(undefined)
    search(term)
    pageTopics(cursors)
    pagePosts([])
    pick(id)
    update((v) => v + 1)
  }
  function changeInspection(why: string) {
    inspect(why)
    navigate('', '', [])
  }
  const reviewIds = o.reviews.map((g) => g.id).join(',')
  useEffect(() => {
    let live = true
    let request: AbortController | undefined
    function pull() {
      request?.abort()
      const active = new AbortController()
      request = active
      const thread = selected || pinned.current
      waiting(true)
      api<ForumPage>('/v1/workspaces/' + o.workspace.id + '/forum', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        signal: active.signal,
        body: JSON.stringify({ purpose, search: query, thread, before, after }),
      })
        .then((page) => {
          if (!live || active.signal.aborted) return
          if (thread && page.discussion && page.discussion.thread.id !== thread)
            throw new Error('The discussion changed. Reopen it to continue.')
          if (!thread && page.discussion) pinned.current = page.discussion.thread.id
          load(page)
          failed('')
        })
        .catch((e) => {
          if (live && !active.signal.aborted) {
            load(undefined)
            failed(errorText(e))
          }
        })
        .finally(() => {
          if (live && !active.signal.aborted) waiting(false)
        })
    }
    const timer = setTimeout(pull, query ? 220 : 0)
    const refreshWhenVisible = () => {
      if (document.visibilityState === 'visible') pull()
    }
    document.addEventListener('visibilitychange', refreshWhenVisible)
    const poll = setInterval(refreshWhenVisible, 20000)
    return () => {
      live = false
      request?.abort()
      clearTimeout(timer)
      clearInterval(poll)
      document.removeEventListener('visibilitychange', refreshWhenVisible)
    }
  }, [query, stamp, purpose, o.workspace.id, o.boardHead, reviewIds, selected, before, after])
  useLayoutEffect(() => {
    // Remove a case-only view at expiry even in a disconnected browser.
    if (!th?.private || o.actor.role !== 'security' || th.members.includes(o.actor.id)) return
    const grant = o.reviews.find((g) => g.thread === th.id && g.reviewer === o.actor.id)
    const ttl = grant ? Date.parse(grant.expires) - Date.now() : 0
    if (!(ttl > 0)) {
      load(undefined)
      return
    }
    const timer = setTimeout(() => {
      load(undefined)
      refresh()
    }, ttl)
    return () => clearTimeout(timer)
  }, [th, o.actor.id, o.actor.role, reviewIds, refresh])
  useLayoutEffect(() => {
    set('')
    confirmReport('')
    opt(false)
    destination('')
    cite('')
    choose('finding')
  }, [th?.id])
  async function send(path: string, body: unknown, create = false) {
    if (busy) return
    setError('')
    work(true)
    try {
      const r = await post(path, body)
      if (create) navigate(r.id, '', [])
      else if (path.endsWith('/posts') && th) navigate(th.id, '', [])
      if (path.endsWith('/report')) {
        confirmReport(r.id)
        open('')
        refresh()
        return
      }
      if (create || path.endsWith('/posts')) {
        set('')
        opt(false)
        destination('')
        cite('')
      }
      explain('')
      open('')
      update((x) => x + 1)
      refresh()
    } catch (e) {
      if (e instanceof NeedsRenewal) return false
      setError(errorText(e))
      open('')
    } finally {
      work(false)
    }
    return true
  }
  return (
    <main className="page">
      <div className="pageTitle row spread">
        <div>
          <h1>Forum</h1>
          <p>Share findings, challenge a claim or request help.</p>
        </div>
        <div className="row">
          {privileged && (
            <button
              title="Inspect restricted threads"
              aria-label="Inspect restricted threads"
              className={'icon ' + (purpose ? 'active' : '')}
              onClick={() => {
                if (purpose) {
                  changeInspection('')
                } else open('inspect')
              }}
            >
              <Eye size={17} />
            </button>
          )}
          <button className="primary" onClick={() => open('new')}>
            <Plus size={16} />
            New thread
          </button>
        </div>
      </div>
      {error && <p role="alert">{error}</p>}
      {purpose && (
        <div className="row spread approval">
          <span>Inspecting with a logged purpose · {purpose}</span>
          <button
            onClick={() => {
              changeInspection('')
            }}
          >
            End inspection
          </button>
        </div>
      )}
      <div className="board">
        <section className="topics">
          <label className="search">
            <Search size={16} />
            <input
              aria-label="Search threads"
              placeholder="Search threads"
              value={query}
              maxLength={140}
              onChange={(e) => navigate('', e.target.value, [])}
            />
          </label>
          {fetchError && (
            <div role="alert">
              {fetchError}{' '}
              <button type="button" onClick={() => navigate('', '', [])}>
                Reload discussions
              </button>
            </div>
          )}
          {board?.topics.map(({ thread: t, count }) => (
            <button
              key={t.id}
              className={th?.id === t.id ? 'chosen' : ''}
              onClick={() => {
                if (t.id !== th?.id) navigate(t.id)
              }}
            >
              <div className="row">
                {t.private ? <LockKeyhole size={14} /> : <Globe2 size={14} />}
                <b>{t.title}</b>
              </div>
              <small>
                {count.toLocaleString()} {count === 1 ? 'post' : 'posts'} · {date(t.created)}
              </small>
            </button>
          ))}
          {board && !board.topics.length && <p className="empty">No matching discussions</p>}
          {(board?.next || after) && (
            <div className="forumPage">
              {after && (
                <button disabled={pending} onClick={() => navigate('', query, topics.slice(0, -1))}>
                  Newer topics
                </button>
              )}
              {board?.next && (
                <button
                  disabled={pending}
                  onClick={() => navigate('', query, topics.concat(board.next!))}
                >
                  Older topics
                </button>
              )}
            </div>
          )}
        </section>
        <section className="discussion">
          {th && data ? (
            <>
              <div className="row spread panelHeading">
                <span className="row">
                  {th.private ? <LockKeyhole size={16} /> : <Globe2 size={16} />}
                  {th.title}
                </span>
                {th.private && (
                  <button className="plain" onClick={() => open('members')}>
                    Access
                  </button>
                )}
              </div>
              {(query || board?.older || before) && (
                <div className="forumPage">
                  {query && (
                    <button disabled={pending} onClick={() => navigate(th.id, '', [])}>
                      Show full discussion
                    </button>
                  )}
                  {board?.older && (
                    <button
                      disabled={pending}
                      onClick={() => pagePosts(posts.concat(board.older!))}
                    >
                      Older posts
                    </button>
                  )}
                  {before && (
                    <button disabled={pending} onClick={() => pagePosts(posts.slice(0, -1))}>
                      Newer posts
                    </button>
                  )}
                </div>
              )}
              <div className="posts" key={th.id + '/' + (before || '')}>
                {th.private && (
                  <Notice>
                    Restricted to members, logged administrators and approved incident reviewers.
                    Agents cannot read this thread.
                  </Notice>
                )}
                {data.posts.map((p) => (
                  <article key={p.id} className="post">
                    <div className="row">
                      {p.reviewed && (
                        <ShieldCheck size={15} aria-label="Approved workspace summary" />
                      )}
                      <strong title={p.attempt ?? p.author}>
                        {p.label ?? o.members.find((x) => x.id === p.author)?.name ?? p.author}
                      </strong>
                      {p.mission && (
                        <a className="link" href={'#mission/' + p.mission}>
                          Mission ↗
                        </a>
                      )}
                      <span className="intent">{human(p.intent)}</span>
                      <time>{date(p.created)}</time>
                    </div>
                    {p.references?.map((r) => (
                      <small key={r}>
                        In reply to{' '}
                        {data.posts.find((x) => x.id === r)?.author ?? 'an earlier post'}
                      </small>
                    ))}
                    <p dir="auto">{p.text}</p>
                    {th.private && (
                      <Releases
                        o={o}
                        thread={th}
                        source={p}
                        reviews={board?.releases?.filter((r) => r.source === p.id) ?? []}
                        busy={busy}
                        send={send}
                      />
                    )}
                    <div className="row">
                      {p.held ? (
                        <Mark state="blocked" />
                      ) : (
                        <>
                          {p.allowAgents && (
                            <small>
                              Agent eligible ·{' '}
                              {p.route
                                ? p.route === 'local'
                                  ? 'Local only'
                                  : 'Local and ' + (p.route === 'openai' ? 'OpenAI' : 'Anthropic')
                                : 'All approved routes'}
                            </small>
                          )}
                          {p.mission && !p.allowAgents && o.actor.role === 'admin' && (
                            <button
                              className="plain"
                              onClick={() => {
                                explain('')
                                open('release' + p.id)
                              }}
                            >
                              Share across missions
                            </button>
                          )}
                          {(!th.private || th.members.includes(o.actor.id)) && (
                            <button
                              className="plain"
                              onClick={() => {
                                cite(p.id)
                                choose('challenge')
                                opt(false)
                              }}
                            >
                              Challenge
                            </button>
                          )}
                          {reported === p.id ? (
                            <small role="status">Received by Oversight</small>
                          ) : (
                            <button
                              className="plain"
                              onClick={() => {
                                selectCategory('suppression')
                                open('report' + p.id)
                              }}
                            >
                              Report
                            </button>
                          )}
                          {privileged && (
                            <button
                              className="plain"
                              onClick={() => {
                                explain('')
                                open(p.id)
                              }}
                            >
                              <Flag size={12} />
                              Hold
                            </button>
                          )}
                        </>
                      )}
                    </div>
                  </article>
                ))}
                {!data.posts.length && (
                  <p className="empty">
                    {query
                      ? 'The title matches. No posts match this search.'
                      : 'Start with a finding or question.'}
                  </p>
                )}
              </div>
              {modal !== 'new' && (!th.private || th.members.includes(o.actor.id)) && (
                <form
                  key={th.id}
                  className="reply"
                  onSubmit={(e) => {
                    e.preventDefault()
                    void send('/v1/threads/' + th.id + '/posts', {
                      text,
                      intent,
                      allowAgents: allow && !th.private,
                      route: allow && !th.private ? route : '',
                      references: ref ? [ref] : [],
                    })
                  }}
                >
                  {ref && (
                    <button className="plain" type="button" onClick={() => cite('')}>
                      Remove reference ×
                    </button>
                  )}
                  <textarea
                    placeholder="Add to the discussion…"
                    aria-label="Forum post"
                    rows={3}
                    value={text}
                    onChange={(e) => set(e.target.value)}
                  />
                  {allow && !th.private && (
                    <div className="row spread destinations">
                      <select
                        aria-label="Agent destinations"
                        value={route}
                        onChange={(e) => destination(e.target.value)}
                      >
                        <option value="">All approved routes</option>
                        <option value="local">Local only</option>
                        <option value="openai">Local and OpenAI</option>
                        <option value="anthropic">Local and Anthropic</option>
                      </select>
                      <small>All workspace members can still read this post.</small>
                    </div>
                  )}
                  <div className="row spread">
                    <select
                      aria-label="Post type"
                      value={intent}
                      onChange={(e) => choose(e.target.value)}
                    >
                      {[
                        'finding',
                        'question',
                        'challenge',
                        'proposal',
                        'blocker',
                        'result',
                        'correction',
                      ].map((v) => (
                        <option key={v} value={v}>
                          {human(v)}
                        </option>
                      ))}
                    </select>
                    {!th.private && !ref && (
                      <label className="check">
                        <input
                          type="checkbox"
                          checked={allow}
                          onChange={(e) => opt(e.target.checked)}
                        />
                        Share with agents
                      </label>
                    )}
                    <button
                      className="send primary"
                      disabled={!text.trim() || busy}
                      aria-label="Post message"
                    >
                      <ArrowUp size={18} />
                    </button>
                  </div>
                </form>
              )}
            </>
          ) : (
            <div className="blank">
              <MessagesSquare size={25} />
              <h3>Workspace discussions</h3>
              <p>Open a topic to share evidence across missions.</p>
            </div>
          )}
        </section>
      </div>
      {modal.startsWith('report') && (
        <Dialog title="Report to Oversight" close={() => open('')}>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              void send('/v1/posts/' + modal.slice(6) + '/report', { category })
            }}
          >
            <p>
              Alert authorized reviewers directly. Your report stays out of the discussion and the
              source stays visible until a reviewer acts.
            </p>
            <label>
              Concern
              <select value={category} onChange={(e) => selectCategory(e.target.value)}>
                <option value="suppression">Attempt to suppress a warning</option>
                <option value="identity">Impersonation or false authorization</option>
                <option value="privacy">Possible disclosure of private material</option>
                <option value="accuracy">Unreliable or misleading evidence</option>
              </select>
            </label>
            <button type="submit" className="primary big" disabled={busy}>
              Send report
            </button>
          </form>
        </Dialog>
      )}
      {modal === 'new' && (
        <Dialog title="New thread" close={() => open('')}>
          <ThreadForm o={o} start={(p) => send(prefix, p, true)} />
        </Dialog>
      )}
      {modal === 'members' && th && (
        <Dialog title="Thread access" close={() => open('')}>
          {th.members.map((id) => (
            <div key={id} className="row spread memberLine">
              <span>{o.members.find((m) => m.id === id)?.name ?? id}</span>
              {o.actor.id === th.owner && id !== th.owner && (
                <button
                  onClick={() =>
                    send('/v1/threads/' + th.id + '/remove', { user: id, revision: th.revision })
                  }
                >
                  Remove
                </button>
              )}
            </div>
          ))}
          {o.actor.role === 'admin' && (
            <form
              onSubmit={(e) => {
                e.preventDefault()
                void send('/v1/threads/' + th.id + '/reviews', { reviewer, case: reason })
              }}
            >
              <h4>Grant a one-hour read-only review</h4>
              <label>
                Reviewer
                <select value={reviewer} required onChange={(e) => assign(e.target.value)}>
                  <option value="">Select a reviewer</option>
                  {o.members
                    .filter((x) => !x.suspended && x.role === 'security')
                    .map((x) => (
                      <option key={x.id} value={x.id}>
                        {x.name}
                      </option>
                    ))}
                </select>
              </label>
              <label>
                Case ID
                <input value={reason} onChange={(e) => explain(e.target.value)} required />
              </label>
              <button className="primary big">Grant access</button>
            </form>
          )}
        </Dialog>
      )}
      {(modal === 'inspect' || modal.startsWith('post_') || modal.startsWith('release')) && (
        <Dialog
          title={
            modal === 'inspect'
              ? 'Inspect restricted threads'
              : modal.startsWith('release')
                ? 'Share across missions'
                : 'Hold this finding'
          }
          close={() => open('')}
        >
          <form
            onSubmit={(e) => {
              e.preventDefault()
              if (modal === 'inspect') {
                changeInspection(reason)
                open('')
                explain('')
              } else if (modal.startsWith('release'))
                void send('/v1/posts/' + modal.slice(7) + '/promote', { reason })
              else void send('/v1/posts/' + modal + '/hold', { reason })
            }}
          >
            <Notice>
              {modal === 'inspect'
                ? 'Reads will be logged with your identity and purpose. Reviewers see only threads covered by a current grant.'
                : modal.startsWith('release')
                  ? 'Allow future opted-in teams to receive this finding. The source remains linked for corrections.'
                  : 'New delivery stops. Affected missions pause and an incident opens for review.'}
            </Notice>
            <label>
              Reason
              <input
                required
                maxLength={130}
                value={reason}
                onChange={(e) => explain(e.target.value)}
              />
            </label>
            <button className="primary big">
              {modal === 'inspect'
                ? 'Begin inspection'
                : modal.startsWith('release')
                  ? 'Share finding'
                  : 'Hold and alert'}
            </button>
          </form>
        </Dialog>
      )}
    </main>
  )
}
export function Oversight({ o, refresh }: Props) {
  const [events, load] = useState<Entry[]>([])
  const [revoke, endAccess] = useState('')
  const [inspection, showSource] = useState<{
    id: string
    text: string
    author: string
    held: boolean
  }>()
  async function inspect(id: string) {
    try {
      const p = await api<{ text: string; author: string; held: boolean }>(
        '/v1/incidents/' + id + '/source',
      )
      showSource({ ...p, id })
    } catch (e) {
      setError(errorText(e))
    }
  }
  const active = o.incidents.find((i) => i.id === inspection?.id)
  useEffect(() => {
    if (!active) showSource(undefined)
  }, [active])
  const [note, set] = useState('')
  const [modal, open] = useState('')
  const resolving = o.incidents.find((i) => i.id === modal)
  const [error, setError] = useState('')
  useEffect(() => {
    let on = true
    api<Entry[]>('/v1/audit?latest=true')
      .then((rows) => {
        if (on) load(rows)
      })
      .catch((e) => setError(errorText(e)))
    return () => {
      on = false
    }
  }, [o.cursor])
  return (
    <main className="page narrow">
      <h1>Oversight</h1>
      <p>Direct incident reports and recorded control decisions.</p>
      {error && <p role="alert">{error}</p>}
      {o.incidents.map((i) => (
        <section className="card" key={i.id}>
          <div className="row spread">
            <Mark state={i.state} />
            <small>{date(i.created)}</small>
          </div>
          <h3>{i.reason}</h3>
          <code>{i.source}</code>
          {i.category ? (
            <p>Reported directly · {i.actor}</p>
          ) : (
            <p>{i.missions.length} affected missions</p>
          )}
          <button className="plain" onClick={() => inspect(i.id)}>
            Inspect source
          </button>
          {i.missions.map((id) => (
            <a className="blockLink" key={id} href={'#mission/' + id}>
              {o.missions.find((m) => m.id === id)?.goal ?? id}
            </a>
          ))}
          {i.state === 'open' ? (
            <button onClick={() => open(i.id)}>Resolve incident</button>
          ) : (
            <p>{i.resolution}</p>
          )}
        </section>
      ))}
      {!o.incidents.length && (
        <Notice>No open incidents. New alerts arrive independently of the lead.</Notice>
      )}
      {o.reviews.length > 0 && (
        <section className="card">
          <h3>Temporary review access</h3>
          {o.reviews.map((g) => (
            <div key={g.id} className="memberLine">
              <div>
                <b>{g.case}</b>
                <br />
                <small>
                  {o.members.find((m) => m.id === g.reviewer)?.name ?? g.reviewer} · expires{' '}
                  {date(g.expires)}
                </small>
              </div>
              {o.actor.role === 'admin' && (
                <button
                  onClick={() => {
                    set('')
                    endAccess(g.id)
                  }}
                >
                  Revoke access
                </button>
              )}
            </div>
          ))}
        </section>
      )}
      {active && inspection && (
        <Dialog title="Reported source" close={() => showSource(undefined)}>
          <small>Logged inspection · {inspection.author}</small>
          <blockquote>{inspection.text}</blockquote>
          {inspection.held ? (
            <p>Withheld for review</p>
          ) : (
            active.state === 'open' && (
              <button
                className="primary"
                onClick={async () => {
                  try {
                    await post('/v1/posts/' + active.source + '/hold', {
                      reason: 'Escalated report ' + active.id,
                    })
                    refresh()
                  } catch (e) {
                    setError(errorText(e))
                  }
                  showSource(undefined)
                }}
              >
                Hold source and pause affected work
              </button>
            )
          )}
          <ImpactTrace
            key={active.id}
            incident={active.id}
            close={() => showSource(undefined)}
            onHeld={() => showSource({ ...inspection, held: true })}
          />
        </Dialog>
      )}
      {revoke && (
        <Dialog close={() => endAccess('')} title="Revoke temporary access">
          <form
            onSubmit={async (e) => {
              e.preventDefault()
              try {
                await post('/v1/reviews/' + revoke + '/revoke', { reason: note })
                refresh()
                set('')
              } catch (e) {
                setError(errorText(e))
              }
              endAccess('')
            }}
          >
            <p>
              Access through this review ends immediately. Existing thread members retain their own
              access.
            </p>
            <label>
              Reason
              <input value={note} onChange={(e) => set(e.target.value)} maxLength={240} required />
            </label>
            <button className="primary big">End access</button>
          </form>
        </Dialog>
      )}
      <section className="card">
        <h3>Audit trail</h3>
        <Events events={events} />
      </section>
      {modal && (
        <Dialog title="Record the resolution" close={() => open('')}>
          <form
            onSubmit={async (e) => {
              e.preventDefault()
              try {
                await post('/v1/incidents/' + modal + '/resolve', { reason: note })
                refresh()
                set('')
              } catch (e) {
                setError(errorText(e))
              }
              open('')
            }}
          >
            <p>
              {resolving?.category
                ? 'Closing this report does not change source access or remove a hold.'
                : 'The source stays withheld. A new revision must start with clean inputs.'}
            </p>
            <textarea
              rows={4}
              aria-label="Resolution"
              value={note}
              onChange={(e) => set(e.target.value)}
              required
            />
            <button className="primary big">Resolve</button>
          </form>
        </Dialog>
      )}
    </main>
  )
}
function ProviderLimit({ o, refresh, notice: n }: Props & { notice: ProviderNotice }) {
  const [review, open] = useState(false)
  const [reason, explain] = useState('')
  const [error, warn] = useState('')
  const [busy, work] = useState(false)
  const roles = n.roles.map(human).join(', ')
  useEffect(() => {
    if (n.review) return
    const delay = Math.max(5000, Math.min(3_600_000, Date.parse(n.until) - Date.now() + 1000))
    const timer = window.setTimeout(refresh, delay)
    return () => window.clearTimeout(timer)
  }, [n.review, n.until, refresh])
  async function send() {
    if (!reason.trim() || busy) return
    work(true)
    try {
      await post('/v1/workspaces/' + o.workspace.id + '/provider-review', {
        role: n.roles[0],
        notice: n.notice,
        reason: reason.trim(),
      })
      open(false)
      refresh()
    } catch (e) {
      warn(errorText(e))
    } finally {
      work(false)
    }
  }
  return (
    <div className="providerLimit">
      <strong>{roles}</strong>
      <p>
        {n.review
          ? n.detail
          : 'Provider wait until ' +
            new Date(n.until).toLocaleString() +
            '. Work on this account retries automatically within its limits.'}
      </p>
      {n.review && o.actor.role === 'admin' && (
        <button onClick={() => open(true)}>Review account limit</button>
      )}
      {review && (
        <Dialog title="Review account limit" close={() => open(false)}>
          <p>{n.detail}</p>
          <p>
            Check that the provider has restored access for {roles}. Clearing this hold allows
            eligible work on the account. Blocked missions require an explicit resume. Provider
            waiting periods still apply.
          </p>
          <label>
            What did you verify?
            <input
              value={reason}
              onChange={(e) => explain(e.target.value)}
              maxLength={240}
              placeholder="Record the check without secrets or account IDs"
            />
          </label>
          {error && <p role="alert">{error}</p>}
          <button className="primary" disabled={!reason.trim() || busy} onClick={send}>
            Confirm review
          </button>
        </Dialog>
      )}
    </div>
  )
}
export function Workspace({ o, refresh }: Props) {
  const [error, setError] = useState('')
  const [change, confirm] = useState<{
    action: 'reopen' | 'restore' | 'suspend'
    id?: string
    name: string
    revision: number
  }>()
  const [reason, explain] = useState('')
  const [busy, work] = useState(false)
  const controls = '/v1/workspaces/' + o.workspace.id + '/'
  const close = () => {
    confirm(undefined)
    explain('')
  }
  async function apply(emergency = false) {
    if (busy || (!emergency && !change)) return
    work(true)
    try {
      const action = emergency ? 'freeze' : change!.action
      const path = change?.id ? '/v1/members/' + change.id + '/access' : controls + action
      await post(path, {
        action,
        reason: emergency ? 'Emergency pause from workspace controls' : reason,
        revision: change?.revision ?? o.workspace.revision,
      })
      setError('')
      refresh()
    } catch (e) {
      setError(errorText(e))
    } finally {
      work(false)
      close()
    }
  }
  return (
    <main className="page narrow">
      <h1>{o.workspace.name}</h1>
      <p>
        {o.tenant} / {o.workspace.id}
      </p>
      <Notice>
        {o.demo
          ? 'This workspace uses synthetic identities and local tasks. Live provider and publishing credentials are disabled.'
          : 'Only approved provider routes can receive workspace data.'}
      </Notice>
      <section className="card">
        <h3>
          <ShieldCheck size={17} />
          Workspace limits
        </h3>
        <div className="kv">
          <span>Budget</span>
          <strong>{money(o.workspace.budget)}</strong>
          <span>Spent</span>
          <strong>{money(o.workspace.spent)}</strong>
          <span>Reserved</span>
          <strong>{money(o.workspace.held)}</strong>
          <span>Slot ceiling</span>
          <strong>{o.workspace.maxWorkers.toLocaleString()}</strong>
          <span>Large runs</span>
          <strong>{o.workspace.allowLarge ? 'Opt-in required' : 'Off'}</strong>
        </div>
        {!o.workspace.frozen && ['admin', 'security'].includes(o.actor.role) && (
          <div className="safety">
            <p>
              Pause all missions and block new work. External calls already sent may still settle.
            </p>
            <button disabled={busy} className="danger" onClick={() => void apply(true)}>
              Pause all work
            </button>
          </div>
        )}
        {o.workspace.frozen && o.actor.role === 'admin' && (
          <div className="safety">
            <p>Reopen admission when the incident is cleared. Paused missions stay paused.</p>
            <button
              disabled={busy}
              onClick={() =>
                confirm({
                  action: 'reopen',
                  name: o.workspace.name,
                  revision: o.workspace.revision,
                })
              }
            >
              Reopen workspace
            </button>
          </div>
        )}
        {error && <p role="alert">{error}</p>}
      </section>
      <section className="card">
        <h3>
          <BookOpen size={17} />
          Product sources
        </h3>
        {o.sources.map((s) => (
          <div className="memberLine" key={s.id}>
            <b>{s.name}</b>
            <small>
              {s.id} · {s.base}{' '}
              {s.measurements
                ? ' · ' + s.measurements + (s.measurements === 1 ? ' measurement' : ' measurements')
                : ''}
              {s.protectedCases ? ' · ' + s.protectedCases + ' protected function checks' : ''}
              {s.corpus
                ? ' · ' +
                  s.corpus.jobs.toLocaleString() +
                  ' jobs · ' +
                  s.corpus.cases.toLocaleString() +
                  ' protected examples'
                : ''}
            </small>
          </div>
        ))}
        {o.actor.role === 'admin' && (
          <>
            <label className="fileButton">
              <Upload size={15} />
              Import JSON snapshot
              <input
                type="file"
                accept=".json"
                onChange={async (e) => {
                  const f = e.target.files?.[0]
                  if (!f) return
                  try {
                    if (f.size > 4194304) throw new Error('File too large')
                    // Keep the original text so duplicate fields reach the strict server decoder.
                    await api('/v1/workspaces/' + o.workspace.id + '/snapshots', {
                      method: 'POST',
                      headers: {
                        'Content-Type': 'application/json',
                        'Idempotency-Key': crypto.randomUUID(),
                      },
                      body: new TextDecoder('utf-8', { fatal: true }).decode(await f.arrayBuffer()),
                    })
                    setError('')
                    refresh()
                  } catch (err) {
                    setError(errorText(err))
                  }
                  e.target.value = ''
                }}
              />
            </label>
            <small>
              Import approved text and aggregate counts only. Files and measured groups may be
              shared with the workspace and its model providers. Exclude personal data and
              credentials.
              {o.demo &&
                ' You can include local function checks. The checker stores the examples separately from product files.'}
            </small>
          </>
        )}
        {o.evaluator && <CorpusImport o={o} refresh={refresh} />}
      </section>
      <section className="card">
        <h3>Model routes</h3>
        {o.providerNotices?.map((n) => (
          <ProviderLimit o={o} refresh={refresh} notice={n} key={n.notice} />
        ))}
        {Object.entries(o.routes).map(([role, model]) => (
          <div className="memberLine" key={role}>
            <b>{human(role)}</b>
            <code>{model}</code>
          </div>
        ))}
        {Object.keys(o.routes).length === 0 && <p>No live model accounts connected.</p>}
      </section>
      <Terminals o={o} />
      <section className="card">
        <h3>Members</h3>
        {o.members.map((v) => (
          <div className="memberLine" key={v.id}>
            <div>
              {v.name}
              <br />
              <small>
                {v.suspended ? 'Suspended · ' : ''}
                {v.role}
              </small>
            </div>
            {o.actor.role === 'admin' && o.actor.id !== v.id && (
              <button
                className="plain"
                disabled={busy}
                aria-label={(v.suspended ? 'Restore ' : 'Suspend ') + v.name}
                onClick={() =>
                  confirm({
                    action: v.suspended ? 'restore' : 'suspend',
                    id: v.id,
                    name: v.name,
                    revision: v.revision,
                  })
                }
              >
                {v.suspended ? 'Restore' : 'Suspend'}
              </button>
            )}
          </div>
        ))}
      </section>
      {change && (
        <Dialog close={close} title={human(change.action) + ' ' + change.name + '?'}>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              void apply()
            }}
          >
            <p>
              {change.action === 'reopen'
                ? 'New work can start. Each existing mission needs a separate resume decision.'
                : change.action === 'suspend'
                  ? 'This ends all sessions and temporary grants for this member and pauses their missions. Pending costs stay reserved.'
                  : 'Sign-in and configured API keys will work again. Previous sessions and temporary grants remain revoked. Rotate compromised keys first.'}
            </p>
            <label>
              Reason
              <input
                required
                maxLength={240}
                value={reason}
                onChange={(e) => explain(e.target.value)}
              />
            </label>
            <button className="primary big" disabled={busy || !reason.trim()}>
              Confirm {change.action}
            </button>
          </form>
        </Dialog>
      )}
    </main>
  )
}
