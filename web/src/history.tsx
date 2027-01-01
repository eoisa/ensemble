import { useEffect, useRef, useState } from 'react'
import {
  ChevronLeft,
  ChevronRight,
  Cpu,
  Network,
  Search,
  Zap,
  Inbox,
  ArrowRight,
} from 'lucide-react'
import { api, date, errorText, money, running, viewFor } from './api'
import type { Mission, Overview } from './api'
import { Mark } from './shared'
import { DeliveryLookup } from './delivery-trace'
import { ResponseLookup } from './response-lookup'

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
> & {
  withheld?: boolean
  snapshot?: string
  verifies?: Mission['verifies']
  withheldThrough?: number
}
type HistoryPage = { items: Row[]; next?: string }
type Result = { key: string; page?: HistoryPage; error?: string }
export function modeLabel(m: Pick<Mission, 'mode' | 'localModel'>) {
  return m.mode === 'evaluation'
    ? 'Evaluation'
    : m.localModel
      ? 'On-device'
      : m.mode === 'connected'
        ? 'Connected'
        : 'Practice'
}

export function historySource(o: Overview, m: Row) {
  if (m.withheld || (m.withheldThrough ?? 0) >= m.revision || m.verifies || !m.snapshot) return ''
  return o.sources.find((source) => source.id === m.snapshot)?.name ?? ''
}

export function ProjectList({ o }: { o: Overview }) {
  const [query, search] = useState('')
  const [status, filter] = useState('')
  const [mine, own] = useState(false)
  const [source, pickSource] = useState('')
  const [browse, expand] = useState(false)
  const [markers, move] = useState<string[]>([])
  const [result, display] = useState<Result>()
  const [retry, again] = useState(0)
  const heading = useRef<HTMLElement>(null)
  const full = browse || !!query.trim() || !!status || mine || !!source
  const body = JSON.stringify({
    search: query.trim(),
    source: source || undefined,
    running: status === 'running',
    state: status && status !== 'running' ? status : undefined,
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
    filter('')
    own(false)
    pickSource('')
    expand(false)
    navigate([])
  }
  return (
    <section className="recents" ref={heading} aria-label="Missions">
      <div className="row spread">
        <h3>{full ? 'Mission history' : 'Recent missions'}</h3>
        <div className="row historySearch">
          <label className="search">
            <Search size={15} />
            <input
              aria-label="Search missions"
              type="search"
              placeholder="Find a mission"
              value={query}
              maxLength={240}
              onChange={(e) => {
                move([])
                search(e.target.value)
              }}
            />
          </label>
        </div>
      </div>
      <div className="missionFilters" role="group" aria-label="Mission status">
        {['', 'running', 'paused', 'delivered'].map((value) => (
          <button
            key={value}
            aria-pressed={status === value}
            aria-label={value === 'running' ? 'Only running missions' : undefined}
            onClick={() => {
              move([])
              filter(status === value ? '' : value)
              if (!value) expand(true)
            }}
          >
            {value ? value[0].toUpperCase() + value.slice(1) : 'All'}
          </button>
        ))}
      </div>
      {o.attention && o.actor.role !== 'service' && (
        <a className="reviewPrompt" href="#attention">
          <Inbox size={17} />
          Work needs your review <ArrowRight size={16} />
        </a>
      )}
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
          <select
            aria-label="Filter by product source"
            value={source}
            onChange={(event) => {
              move([])
              pickSource(event.target.value)
            }}
          >
            <option value="">All product sources</option>
            {o.sources.map((s) => (
              <option key={s.id} value={s.id} dir="auto">
                {s.name} · {s.id.slice(-6)}
              </option>
            ))}
          </select>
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
          const goal =
            m.withheld || (m.withheldThrough ?? 0) >= m.revision ? 'Withheld mission' : m.goal
          const name = historySource(o, m)
          const changed = m.created !== m.updated
          const label = full ? date(m.created) : date(m.updated)
          return (
            <a
              className="missionRow"
              key={m.id}
              href={'#mission/' + m.id}
              title={[goal, name, m.id, full && changed ? 'Updated ' + date(m.updated) : '']
                .filter(Boolean)
                .join('\n')}
            >
              <div className={'missionGlyph ' + (running(m) ? 'on' : '')}>
                {m.localModel ? (
                  <Cpu size={18} />
                ) : m.mode === 'local' ? (
                  <Zap size={18} />
                ) : (
                  <Network size={18} />
                )}
              </div>
              <div>
                <b dir="auto">{goal}</b>
                <small>
                  {name && (
                    <>
                      <bdi className="missionSource">{name}</bdi> ·{' '}
                    </>
                  )}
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
      {['admin', 'security'].includes(o.actor.role) && <DeliveryLookup key={viewFor(o)} o={o} />}
      {full && o.actor.role === 'admin' && (
        <ResponseLookup
          key={[viewFor(o), o.openIncidents, o.closedIncidents, o.boardHead].join('/')}
          o={o}
        />
      )}
    </section>
  )
}
