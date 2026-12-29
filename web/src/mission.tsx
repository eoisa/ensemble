import { useEffect, useRef, useState } from 'react'
import {
  ArrowUp,
  ArrowUpRight,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Clipboard,
  Code2,
  FileText,
  GitBranch,
  GitPullRequest,
  History,
  MessagesSquare,
  Network,
  Pause,
  Play,
  ScanSearch,
  ShieldCheck,
  SlidersHorizontal,
  Square,
  Workflow,
} from 'lucide-react'
import { api, date, errorText, finished, human, money, post, running, short, time } from './api'
import type { Artifact, Detail, Exposure, Mission, Overview, Task } from './api'
import { Dialog, Events, Mark, Notice, SafeLink } from './shared'
import { Dictation, Speak } from './voice'

function Teams({
  tasks,
  selected,
  select,
}: {
  tasks: Task[]
  selected?: string
  select: (x: Task) => void
}) {
  function branch(x: Task) {
    const nested = tasks.filter((t) => t.parent === x.id)
    const Icon =
      x.role === 'lead'
        ? Workflow
        : x.role === 'builder'
          ? Code2
          : x.role === 'verifier' || x.role === 'reviewer'
            ? ShieldCheck
            : x.role === 'coordinator'
              ? GitBranch
              : ScanSearch
    return (
      <li key={x.id}>
        <button
          className={'taskItem ' + (selected === x.id ? 'current' : '')}
          onClick={() => select(x)}
        >
          <span className={'taskIcon ' + x.role}>
            <Icon size={16} />
          </span>
          <span className="taskTitle">
            <b>{x.name}</b>
            <small>
              {human(x.role)}
              {x.provider ? ' · ' + x.provider : ''}
            </small>
          </span>
          <Mark state={x.state} />
          <ChevronRight size={14} />
        </button>
        {nested.length > 0 && <ul>{nested.map(branch)}</ul>}
      </li>
    )
  }
  return (
    <div className="teamPanel">
      <div className="row spread">
        <h3>Team structure</h3>
        <span className="label">{tasks.length} assignments</span>
      </div>
      <ul className="tree">{tasks.filter((t) => !t.parent).map(branch)}</ul>
    </div>
  )
}
function TaskInfo({ t, inspect }: { t: Task; inspect: boolean }) {
  const [inputs, show] = useState<Exposure>()
  const [error, fail] = useState('')
  const [pending, busy] = useState(false)
  async function load() {
    busy(true)
    try {
      show(await api<Exposure>('/v1/attempts/' + t.attempt + '/inputs'))
    } catch {
      fail('This attempt has no available input record.')
    } finally {
      busy(false)
    }
  }
  return (
    <>
      <Mark state={t.state} />
      <p>{t.goal}</p>
      {t.output && <blockquote>{t.output}</blockquote>}
      <div className="kv">
        <span>Role</span>
        <strong>{human(t.role)}</strong>
        <span>Route</span>
        <code>{t.provider ?? 'Waiting'}</code>
        <span>Permissions</span>
        <span>
          {Object.entries(t.grant)
            .filter(([k, v]) => k !== 'delegate' && v)
            .map(([k]) => human(k))
            .join(', ')}
        </span>
        <span>Can assign</span>
        <span>{t.grant.delegate?.join(', ') ?? 'None'}</span>
        <span>Attempt</span>
        <code>{t.attempt ?? 'Pending'}</code>
        <span>Assignment</span>
        <code>{t.id}</code>
        <span>Revision</span>
        <code>{t.revision}</code>
        <span>Turns</span>
        <code>{t.turn}</code>
      </div>
      {inspect && t.attempt && !inputs && !error && (
        <button className="outline" type="button" disabled={pending} onClick={load}>
          Inspect inputs
        </button>
      )}
      {error && <Notice>{error}</Notice>}
      {inputs && (
        <>
          <h3>Inputs for this attempt</h3>
          <div className="kv">
            <span>Source snapshot</span>
            <code>{inputs.snapshot}</code>
            <span>Input digest</span>
            <code>{inputs.inputDigest}</code>
            <span>Forum posts supplied</span>
            <code>{inputs.direct?.join(', ') || 'None'}</code>
            <span>All source restrictions</span>
            <code>{inputs.sources?.join(', ') || 'None'}</code>
            <span>Messages</span>
            <code>{inputs.messages?.length ?? 0}</code>
            <span>Artifacts</span>
            <code>{inputs.artifacts?.length ?? 0}</code>
            <span>Child reports</span>
            <code>{inputs.children?.length ?? 0}</code>
            <span>History entries</span>
            <code>{inputs.history?.length ?? 0}</code>
          </div>
        </>
      )}
    </>
  )
}
async function copy(text: string) {
  await navigator.clipboard.writeText(text)
}
function ArtifactView({ a }: { a: Artifact }) {
  const [copied, done] = useState(false)
  return (
    <details className="artifact" open={a.kind === 'verdict' || a.kind === 'patch'}>
      <summary>
        <ChevronDown size={15} />
        {a.kind === 'patch' ? (
          <Code2 size={16} />
        ) : a.kind === 'verdict' ? (
          <ShieldCheck size={16} />
        ) : (
          <FileText size={16} />
        )}
        <b>{a.title}</b>
        <small>{human(a.kind)}</small>
      </summary>
      {a.kind === 'patch' ? (
        <pre className="diff">
          {a.body.split('\n').map((line, i) => (
            <span
              key={i}
              className={line.startsWith('-') ? 'minus' : line.startsWith('+') ? 'plus' : ''}
            >
              {line || ' '}
              {'\n'}
            </span>
          ))}
        </pre>
      ) : (
        <p>{a.body}</p>
      )}
      <div className="artifactMeta">
        <code title={a.hash}>{short(a.hash)}</code>
        <button className="plain" onClick={() => copy(a.body).then(() => done(true))}>
          <Clipboard size={13} />
          {copied ? 'Copied' : 'Copy'}
        </button>
      </div>
    </details>
  )
}
function Evidence({ d }: { d: Detail }) {
  const artifacts = d.artifacts.filter((a) => a.revision === d.mission.revision)
  return (
    <div>
      <h3>Evidence</h3>
      {d.effects.length > 0 && (
        <section className="publication">
          <h4>
            <GitPullRequest size={16} />
            {d.mission.mode === 'local' ? 'Local publication simulation' : 'GitHub publication'}
          </h4>
          {d.effects.map((e) => (
            <div key={e.id} className="row spread">
              <span className="line">
                <span>
                  {human(e.target.substring(2))} <SafeLink href={e.reference} />
                </span>
                <small>{e.detail}</small>
              </span>
              <Mark state={e.state} />
            </div>
          ))}
        </section>
      )}
      {[...artifacts].reverse().map((a) => (
        <ArtifactView key={a.id} a={a} />
      ))}
      {!artifacts.length && (
        <p className="empty">Findings, diffs and verification results will appear here.</p>
      )}
    </div>
  )
}
function Limits({ m, run, o }: { m: Mission; run: (v: object) => void; o: Overview }) {
  const [type, toggle] = useState('scale')
  const next = Math.min(
    o.workspace.maxWorkers,
    [16, 100, 1000, 5000, 10000, 25000, 35000].find((n) => n > m.slots) ?? o.workspace.maxWorkers,
  )
  const [value, setValue] = useState(next)
  const [why, explain] = useState('')
  const [optIn, opt] = useState(false)
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        run({
          action: type,
          text: why,
          proposed: type === 'budget' ? Math.round(value * 1e6) : value,
          optIn,
        })
      }}
    >
      <Notice>
        Each request expires after 15 minutes. A human must approve the exact increase.
      </Notice>
      <label>
        Limit
        <select
          value={type}
          onChange={(e) => {
            toggle(e.target.value)
            setValue(
              e.target.value === 'scale' ? next : Math.min(o.workspace.budget, m.budget * 2) / 1e6,
            )
          }}
        >
          <option value="scale">Worker slots</option>
          <option value="budget">Mission budget in USD</option>
        </select>
      </label>
      <label>
        Proposed maximum
        <input
          type="number"
          step={type === 'scale' ? 1 : 0.01}
          min={type === 'scale' ? m.slots + 1 : m.budget / 1e6 + 0.01}
          max={type === 'scale' ? next : o.workspace.budget / 1e6}
          value={value}
          onChange={(e) => setValue(Number(e.target.value))}
          required
        />
      </label>
      <label>
        What will the increase accomplish?
        <textarea rows={3} value={why} onChange={(e) => explain(e.target.value)} required />
      </label>
      {type === 'scale' && value > 1000 && (
        <label className="check">
          <input type="checkbox" required checked={optIn} onChange={(e) => opt(e.target.checked)} />
          Opt in to a large run within the current financial ceiling
        </label>
      )}
      <button className="primary big">Request increase</button>
    </form>
  )
}
const tabs = [
  { key: 'team', name: 'Team', icon: Network },
  { key: 'evidence', name: 'Evidence', icon: FileText },
  { key: 'events', name: 'Activity', icon: History },
]
export function MissionPage({ id, o, refresh }: { id: string; o: Overview; refresh: () => void }) {
  const [d, show] = useState<Detail>()
  const [error, setError] = useState('')
  const [tab, select] = useState('team')
  const [modal, open] = useState('')
  const [text, set] = useState('')
  const [edit, revise] = useState(false)
  const [busy, work] = useState(false)
  const feed = useRef<HTMLDivElement>(null)
  useEffect(() => {
    let active = true
    api<Detail>('/v1/missions/' + encodeURIComponent(id))
      .then((d) => {
        if (active) show(d)
      })
      .catch((e) => {
        if (active) setError(errorText(e))
      })
    return () => {
      active = false
    }
  }, [id, o.cursor])
  useEffect(() => {
    if (feed.current) feed.current.scrollTop = feed.current.scrollHeight
  }, [d?.messages.length])
  if (!d) return <main className="page">{error || 'Loading mission…'}</main>
  const m = d.mission
  const tasks = d.tasks.filter((t) => t.revision === m.revision)
  const task = tasks.find((t) => t.id === modal)
  const cited = d.messages.find((v) => v.id === modal && v.kind === 'answer')?.evidence
  const sources = cited ? d.artifacts.filter((a) => cited.includes(a.id)) : []
  const active = tasks.filter((t) => t.state === 'running').length
  const canEdit = o.actor.id === m.owner || o.actor.role === 'admin'
  const canRevise = canEdit && !finished(m) && !o.workspace.frozen && d.effects.length === 0
  const canAsk = canEdit && (m.withheldThrough ?? 0) < m.revision && o.actor.role !== 'service'
  const changing = canRevise && (edit || !canAsk)
  async function send(path: string, payload: object) {
    work(true)
    setError('')
    try {
      await post(path, payload)
      set('')
      revise(false)
      open('')
      refresh()
    } catch (e) {
      setError(errorText(e))
      open('')
    } finally {
      work(false)
    }
  }
  const command = (control: object) =>
    send('/v1/missions/' + m.id + '/commands', {
      revision: m.revision,
      generation: m.generation,
      ...control,
    })
  const pending = d.decisions.filter(
    (a) => a.state === 'pending' && new Date(a.expires) > new Date(),
  )
  return (
    <main className="mission">
      <div className="missionHeader">
        <div>
          <div className="row meta">
            <Mark state={m.state} />
            <span>Rev {m.revision}</span>
            <span>{m.mode === 'local' ? 'Local run' : 'Connected run'}</span>
          </div>
          <h1>{m.goal}</h1>
        </div>
        <div className="row actions">
          {canEdit && !finished(m) && (
            <button
              className="icon"
              title="Adjust limits"
              aria-label="Adjust limits"
              onClick={() => open('limits')}
            >
              <SlidersHorizontal size={17} />
            </button>
          )}
          {!finished(m) && (canEdit || o.actor.role === 'security') && (
            <>
              {running(m) ? (
                <button onClick={() => command({ action: 'pause' })} disabled={busy}>
                  <Pause size={14} />
                  Pause
                </button>
              ) : canEdit ? (
                <button onClick={() => command({ action: 'resume' })} disabled={busy}>
                  <Play size={14} />
                  Resume
                </button>
              ) : null}
              <button className="danger" onClick={() => open('stop')}>
                <Square size={13} />
                Stop
              </button>
            </>
          )}
          <button
            className="icon"
            title="Mission information"
            aria-label="Mission information"
            onClick={() => open('info')}
          >
            <ListIcon />
          </button>
        </div>
      </div>
      <div className="stats">
        <div>
          <span>Active assignments</span>
          <strong>
            {active} <small>/ {m.slots} slots</small>
          </strong>
        </div>
        <div>
          <span>Accepted</span>
          <strong>
            {tasks.filter((t) => t.state === 'accepted').length}{' '}
            <small>/ {tasks.length} tasks</small>
          </strong>
        </div>
        <div>
          <span>Spent</span>
          <strong>
            {money(m.spent)} <small>/ {money(m.budget)}</small>
          </strong>
        </div>
        <div>
          <span>Reserved</span>
          <strong>{money(m.held)}</strong>
        </div>
      </div>
      {error && <p role="alert">{error}</p>}
      {pending.map((a) => (
        <section className="approval" key={a.id}>
          <h4>
            {a.kind === 'scale'
              ? 'Increase worker limit to ' + a.proposed
              : 'Increase the budget to ' + money(a.proposed)}
          </h4>
          <p>{a.rationale}</p>
          <small>
            Expires {time(a.expires)} · {short(a.digest)}
          </small>
          {o.actor.id === m.owner && o.actor.role !== 'service' && (
            <div className="row">
              {[false, true].map((ok) => (
                <button
                  key={String(ok)}
                  disabled={busy}
                  className={ok ? 'primary' : ''}
                  onClick={() =>
                    send('/v1/decisions/' + a.id + '/responses', { accept: ok, digest: a.digest })
                  }
                >
                  {ok ? 'Approve increase' : 'Decline'}
                </button>
              ))}
            </div>
          )}
        </section>
      ))}
      {d.expenses
        .filter((e) => e.state === 'unknown')
        .map((e) => (
          <section className="approval" key={e.id}>
            Unresolved charge up to {money(e.reserved)} · {e.provider}
            {o.actor.role === 'admin' && <button onClick={() => open(e.id)}>Review hold</button>}
          </section>
        ))}
      {d.effects
        .filter((e) => e.state === 'unknown' && m.state === 'partial')
        .map((e) => (
          <section className="approval" key={e.id}>
            Unconfirmed publication · {e.target}
            {canEdit && (
              <button onClick={() => send('/v1/effects/' + e.id + '/reconcile', {})}>
                Check remote status
              </button>
            )}
          </section>
        ))}
      <div className="split">
        <section className="conversation">
          <div className="panelHeading">
            <MessagesSquare size={16} />
            Lead conversation
            {m.topic && (
              <a className="link" style={{ marginLeft: 'auto' }} href={'#forum/' + m.topic}>
                Team thread <ArrowUpRight size={13} />
              </a>
            )}
          </div>
          <div className="chat" ref={feed}>
            {m.withheldThrough && (
              <Notice>
                Evidence through revision {m.withheldThrough} was withheld following a source
                review.
              </Notice>
            )}
            {d.messages.map((entry) => (
              <article
                key={entry.id}
                className={'bubble ' + (entry.author === 'lead' ? 'lead' : 'human')}
              >
                <div className="row">
                  <span className="chatAvatar">
                    {entry.author === 'lead' ? (
                      <Workflow size={15} />
                    ) : (
                      entry.author[0].toUpperCase()
                    )}
                  </span>
                  <strong>
                    {entry.author === 'lead'
                      ? 'Mission lead'
                      : (o.members.find((a) => a.id === entry.author)?.name ?? entry.author)}
                  </strong>
                  <time>{time(entry.at)}</time>
                  {entry.kind === 'answer' && <small>From mission records</small>}
                </div>
                <p>{entry.text}</p>
                {entry.kind === 'answer' && (
                  <div className="row">
                    {entry.evidence?.length ? (
                      <button className="plain link" onClick={() => open(entry.id)}>
                        {entry.evidence.length} linked{' '}
                        {entry.evidence.length === 1 ? 'record' : 'records'}{' '}
                        <ArrowUpRight size={14} />
                      </button>
                    ) : null}
                    <Speak text={entry.text} />
                  </div>
                )}
                {entry.kind === 'result' && (
                  <div className="row">
                    <button className="plain link" onClick={() => select('evidence')}>
                      Review evidence <ArrowUpRight size={14} />
                    </button>
                    <Speak text={entry.text} />
                  </div>
                )}
              </article>
            ))}
            {running(m) && (
              <div className="activityPulse">
                <i className="dot" />{' '}
                {active === 1
                  ? '1 assignment running'
                  : active
                    ? active + ' assignments running'
                    : m.state === 'publishing'
                      ? 'Confirming publication'
                      : 'Preparing next step'}
              </div>
            )}
            {!running(m) && m.state !== 'delivered' && m.result && <Notice>{m.result}</Notice>}
          </div>
          {m.state === 'delivered' && (
            <div className="delivered">
              <CheckCircle2 size={16} />{' '}
              {m.mode === 'local' ? 'Local run complete' : 'Delivery confirmed'}
            </div>
          )}
          {(canAsk || canRevise) && (
            <form
              className="steer"
              onSubmit={(e) => {
                e.preventDefault()
                if (!text.trim() || busy) return
                if (changing) void command({ action: 'steer', text })
                else
                  void send('/v1/missions/' + m.id + '/questions', { revision: m.revision, text })
              }}
            >
              <textarea
                rows={2}
                placeholder={
                  changing
                    ? 'Revise the objective…'
                    : 'Ask about progress, decisions, checks or cost…'
                }
                aria-label={changing ? 'Revised objective' : 'Question for the lead'}
                maxLength={changing ? 4000 : 2000}
                value={text}
                onChange={(e) => set(e.target.value)}
                onKeyDown={(e) => {
                  if (!changing && e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
                    e.preventDefault()
                    e.currentTarget.form?.requestSubmit()
                  }
                }}
              />
              {changing && <small>New revision · restores starting limits</small>}
              <div className="row spread">
                {canRevise && canAsk ? (
                  <button
                    disabled={busy}
                    type="button"
                    className="plain toggleIntent"
                    onClick={() => {
                      set('')
                      revise(!edit)
                    }}
                  >
                    {changing ? 'Ask a question' : 'Change objective'}
                  </button>
                ) : (
                  <small>Read-only · mission records</small>
                )}
                <span className="row">
                  <Dictation enabled={!!o.voice} accept={(s) => set([text, s].join(' ').trim())} />
                  <button
                    type="submit"
                    className="primary send"
                    aria-label={changing ? 'Update objective' : 'Ask lead'}
                    disabled={busy || !text.trim()}
                  >
                    <ArrowUp size={17} />
                  </button>
                </span>
              </div>
            </form>
          )}
        </section>
        <section className="inspector">
          <div className="tabs">
            {tabs.map(({ key, name, icon: Icon }) => (
              <button
                key={key}
                className={tab === key ? 'current' : ''}
                aria-pressed={tab === key}
                onClick={() => select(key)}
              >
                <Icon size={15} />
                {name}
                {key === 'evidence' && d.artifacts.length > 0 && (
                  <small>{d.artifacts.length}</small>
                )}
              </button>
            ))}
          </div>
          <div className="inspectorContent">
            {tab === 'team' ? (
              <Teams tasks={tasks} select={(x) => open(x.id)} selected={task?.id} />
            ) : tab === 'events' ? (
              <Events events={d.events} />
            ) : (
              <Evidence d={d} />
            )}
          </div>
        </section>
      </div>
      {cited && (
        <Dialog close={() => open('')} title="Linked records">
          {sources.map((a) => (
            <ArtifactView key={a.id} a={a} />
          ))}
          {sources.length === 0 && <Notice>These records are no longer available.</Notice>}
        </Dialog>
      )}
      {task && (
        <Dialog close={() => open('')} title={task.name}>
          <TaskInfo t={task} inspect={['admin', 'security'].includes(o.actor.role)} />
        </Dialog>
      )}
      {modal === 'limits' && (
        <Dialog title="Adjust limits" close={() => open('')}>
          <Limits o={o} m={m} run={command} />
        </Dialog>
      )}
      {modal === 'stop' && (
        <Dialog title="Stop this mission?" close={() => open('')}>
          <p>
            New work will stop. Outstanding remote requests may still finish and incur charges. This
            mission cannot be resumed.
          </p>
          <div className="row end">
            <button onClick={() => open('')}>Cancel</button>
            <button
              className="primary warning"
              disabled={busy}
              onClick={() => command({ action: 'stop' })}
            >
              Stop mission
            </button>
          </div>
        </Dialog>
      )}
      {d.expenses
        .filter((e) => e.id === modal)
        .map((e) => (
          <Dialog key={e.id} title="Reconcile the reservation" close={() => open('')}>
            <p>
              Accept the full {money(e.reserved)} as spent. This conservative charge cannot be
              undone.
            </p>
            <button
              className="primary"
              onClick={() =>
                send('/v1/expenses/' + e.id + '/reconcile', {
                  reason: 'Owner confirmed maximum charge',
                })
              }
            >
              Charge reserved maximum
            </button>
          </Dialog>
        ))}
      {modal === 'info' && (
        <Dialog close={() => open('')} title="Mission information">
          <div className="kv">
            <span>Mission ID</span>
            <code>{id}</code>
            <span>Source</span>
            <code>{m.snapshot}</code>
            <span>Owner</span>
            <span>{m.owner}</span>
            <span>Started</span>
            <span>{date(m.created)}</span>
            <span>Expires</span>
            <span>{date(m.expires)}</span>
            <span>Forum</span>
            <span>{m.forum ? 'Approved posts only' : 'Off'}</span>
            <span>External writes</span>
            <span>{m.publish ? 'Approved GitHub target' : 'Disabled'}</span>
          </div>
          <Notice>
            Active assignments count live leases. Proving simultaneous model or tool execution
            requires separate measurements.
          </Notice>
        </Dialog>
      )}
    </main>
  )
}
function ListIcon() {
  return <Workflow size={17} />
}
