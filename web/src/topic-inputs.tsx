import { useState, useEffect } from 'react'
import { X } from 'lucide-react'
import { api, errorText, short } from './api'
import type { ForumPage, Thread } from './api'
import { Notice } from './shared'

export type Feed = { kind: 'recent' | 'team' | 'follow'; selected: Pick<Thread, 'id' | 'title'>[] }
type Props = { space: string; value: Feed; update: (next: Feed) => void }

export function TopicInputs({ space, value, update }: Props) {
  const { kind, selected } = value
  const [query, search] = useState('')
  const [history, move] = useState<string[]>([])
  const [page, show] = useState<ForumPage>()
  const [error, warn] = useState('')
  const after = history.at(-1)
  useEffect(() => {
    if (kind !== 'follow') return
    const req = new AbortController()
    warn('')
    const timer = setTimeout(
      () => {
        api<ForumPage>('/v1/workspaces/' + space + '/forum', {
          method: 'POST',
          signal: req.signal,
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ publicOnly: true, search: query, after }),
        })
          .then((result) => {
            if (!req.signal.aborted) show(result)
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
  }, [kind, space, after, query])
  function reset(stack: string[], term = query) {
    move(stack)
    search(term)
    show(undefined)
  }
  const available = page?.topics.filter(
    ({ thread: t }) => !t.private && !selected.some((s) => s.id === t.id),
  )
  return (
    <section className="feedChoice" aria-label="Forum inputs">
      <label>
        Discussions to include
        <select
          value={kind}
          onChange={(e) => {
            update({ kind: e.target.value as Feed['kind'], selected: [] })
            reset([], '')
          }}
        >
          <option value="recent">Team thread and recent workspace posts</option>
          <option value="team">Team thread only</option>
          <option value="follow">Team thread and selected topics</option>
        </select>
      </label>
      {kind === 'recent' && (
        <small>
          Include up to six recent posts cleared for agents when work starts. Later updates come
          from the team thread.
        </small>
      )}
      {kind === 'team' && (
        <small>
          Only posts in this mission’s thread can reach its workers. Workspace members can still
          read the discussion.
        </small>
      )}
      {kind === 'follow' && (
        <>
          <small>
            Choose up to four public discussions. Each can supply up to four eligible posts per
            revision as the team works. Restricted threads stay private.
          </small>
          {selected.map((t) => (
            <div className="row spread chosenTopic" key={t.id}>
              <span>
                {t.title} <small>{short(t.id)}</small>
              </span>
              <button
                className="plain"
                type="button"
                aria-label={'Remove ' + t.title}
                onClick={() => update({ kind, selected: selected.filter((x) => x.id !== t.id) })}
              >
                <X size={15} />
              </button>
            </div>
          ))}
          {selected.length < 4 && (
            <>
              <input
                aria-label="Search public discussions"
                placeholder="Search public discussions"
                value={query}
                maxLength={100}
                onChange={(e) => reset([], e.target.value)}
              />
              <select
                aria-label="Add public discussion"
                value=""
                disabled={!available?.length}
                onChange={(e) => {
                  const item = available?.find((row) => row.thread.id === e.target.value)?.thread
                  if (item)
                    update({ kind, selected: [...selected, { id: item.id, title: item.title }] })
                }}
              >
                <option value="" disabled>
                  {!page
                    ? error
                      ? 'Unavailable'
                      : 'Loading discussions…'
                    : !available?.length
                      ? 'No other discussions on this page'
                      : 'Choose a discussion…'}
                </option>
                {available?.map(({ thread: t }) => (
                  <option key={t.id} value={t.id}>
                    {t.title} · {short(t.id)}
                    {t.agentsPaused ? ' · Agents paused' : ''}
                  </option>
                ))}
              </select>
              {error && <Notice>{error}</Notice>}
              {(after || page?.next) && (
                <div className="forumPage">
                  {after && (
                    <button type="button" onClick={() => reset(history.slice(0, -1))}>
                      Newer topics
                    </button>
                  )}
                  {page?.next && (
                    <button type="button" onClick={() => reset(history.concat(page.next!))}>
                      Older topics
                    </button>
                  )}
                </div>
              )}
            </>
          )}
        </>
      )}
    </section>
  )
}
