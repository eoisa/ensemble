import { useEffect, useRef, useState } from 'react'
import { ChevronLeft, ChevronRight, GitBranch, ListFilter, Search } from 'lucide-react'
import { api, date, errorText, money, running, viewFor } from './api'
import type { Mission, Overview } from './api'
import { Mark } from './shared'
import { DeliveryLookup } from './delivery-trace'

type Row = Pick<
  Mission,
  | 'id'
  | 'owner'
  | 'goal'
  | 'mode'
  | 'localModel'
  | 'state'
  | 'created'
  | 'updated'
  | 'spent'
  | 'revision'
> & { withheld?: boolean }
type HistoryPage = { items: Row[]; next?: string }
type Result = { key: string; page?: HistoryPage; error?: string }
export function modeLabel(m: Pick<Mission, 'mode' | 'localModel'>) {
  return m.mode === 'evaluation'
    ? 'Evaluation'
    : m.localModel
      ? 'On-device'
      : m.mode === 'connected'
        ? 'Connected'
        : 'Local'
}

export function ProjectList({ o }: { o: Overview }) {
  const [query, search] = useState('')
  const [active, filter] = useState(false)
  const [mine, own] = useState(false)
  const [browse, expand] = useState(false)
  const [markers, move] = useState<string[]>([])
  const [result, display] = useState<Result>()
  const [retry, again] = useState(0)
  const heading = useRef<HTMLElement>(null)
  const full = browse || !!query.trim() || active || mine
  const body = JSON.stringify({
    search: query.trim(),
    running: active,
    mine,
    after: markers.at(-1),
  })
  const path = '/v1/workspaces/' + o.workspace.id + '/history'
  const key = full ? JSON.stringify([viewFor(o), body, retry]) : ''
  const recent: Row[] = o.missions.slice(0, 12)
  const data = key && result?.key === key ? result : undefined
  const page = data?.page
  const next = page?.next
  const visible = full ? page?.items : recent
  // Preserve the prompt draft above. A changed filter never displays
  // the old result, even if an earlier HTTP response arrives last.
  useEffect(() => {
    if (!key) {
      display(undefined)
      return
    }
    const abort = new AbortController()
    const timer = setTimeout(() => {
      void api<HistoryPage>(path, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body,
        signal: abort.signal,
      })
        .then((page) => {
          if (!abort.signal.aborted) display({ key, page })
        })
        .catch((e) => {
          if (!abort.signal.aborted) display({ key, error: errorText(e) })
        })
    }, 150)
    return () => {
      clearTimeout(timer)
      abort.abort()
    }
  }, [key, path, body, o.cursor])
  function navigate(trail: string[]) {
    move(trail)
    heading.current?.scrollIntoView({ block: 'start' })
  }
  function reset() {
    search('')
    filter(false)
    own(false)
    expand(false)
    navigate([])
  }
  return (
    <section className="recents" ref={heading} aria-label="Missions">
      <div className="row spread">
        <h3>{full ? 'Mission history' : 'Recent missions'}</h3>
        <div className="row">
          <label className="search">
            <Search size={15} />
            <input
              aria-label="Search missions"
              type="search"
              placeholder="Search"
              value={query}
              maxLength={240}
              onChange={(e) => {
                move([])
                search(e.target.value)
              }}
            />
          </label>
          <button
            className={'icon ' + (active ? 'active' : '')}
            aria-label="Only running missions"
            aria-pressed={active}
            onClick={() => {
              move([])
              filter(!active)
            }}
          >
            <ListFilter size={17} />
          </button>
        </div>
      </div>
      {['admin', 'security'].includes(o.actor.role) && <DeliveryLookup key={viewFor(o)} o={o} />}
      {full && (
        <div className="historyFilters">
          <label className="check">
            <input
              type="checkbox"
              checked={mine}
              onChange={(e) => {
                move([])
                own(e.target.checked)
              }}
            />
            My missions
          </label>
          <small>Newest starts first</small>
          <button className="plain" onClick={reset}>
            Back to recent
          </button>
        </div>
      )}
      {data?.error ? (
        <div className="pageControls">
          <span role="alert">{data.error}</span>
          <button
            onClick={() => {
              move([])
              again((i) => i + 1)
            }}
          >
            Reload first page
          </button>
        </div>
      ) : !visible ? (
        <p className="empty" role="status">
          Finding missions…
        </p>
      ) : visible.length ? (
        visible.map((m) => {
          const goal = m.withheld ? 'Withheld mission' : m.goal
          const changed = m.created !== m.updated
          const label = full ? date(m.created) : date(m.updated)
          return (
            <a
              className="missionRow"
              key={m.id}
              href={'#mission/' + m.id}
              title={goal + '\n' + m.id + (full && changed ? '\nUpdated ' + date(m.updated) : '')}
            >
              <div className={'missionGlyph ' + (running(m) ? 'on' : '')}>
                <GitBranch size={17} />
              </div>
              <div>
                <b dir="auto">{goal}</b>
                <small>
                  {o.members.find((a) => a.id === m.owner)?.name ?? m.owner} · {modeLabel(m)} ·{' '}
                  <time dateTime={full ? m.created : m.updated}>{label}</time>
                  {full ? ' · ' + m.id.slice(-6) : ''}
                </small>
              </div>
              <Mark state={m.state} />
              <span className="tabular">{money(m.spent)}</span>
              <ChevronRight size={16} />
            </a>
          )
        })
      ) : (
        <p className="empty">
          {o.missions.length
            ? 'No matching missions.'
            : 'Start a mission above. Your work will appear here.'}
        </p>
      )}
      {!full && o.missions.length > 0 && (
        <button
          className="plain browseHistory"
          onClick={() => {
            expand(true)
            navigate([])
          }}
        >
          Browse mission history <ChevronRight size={14} />
        </button>
      )}
      {full && (markers.length > 0 || next) && (
        <nav className="pageControls" aria-label="Mission history pages">
          {markers.length ? (
            <button className="plain" onClick={() => navigate([])}>
              First page
            </button>
          ) : (
            <span>Page 1</span>
          )}
          <span className="row">
            {markers.length > 0 && <small>Page {markers.length + 1}</small>}
            <button
              disabled={!markers.length}
              onClick={() => navigate(markers.slice(0, -1))}
              aria-label="Previous missions"
            >
              <ChevronLeft size={14} /> Back
            </button>
            <button
              disabled={!next}
              onClick={() => next && navigate([...markers, next])}
              aria-label="Next missions"
            >
              Next <ChevronRight size={14} />
            </button>
          </span>
        </nav>
      )}
    </section>
  )
}
