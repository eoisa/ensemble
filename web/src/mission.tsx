import { AccountUsage } from './account-usage'
import { ChargeReview } from './charge-review'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import {
  ArrowUp,
  ArrowUpRight,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Clipboard,
  Code2,
  Download,
  FileText,
  GitBranch,
  GitPullRequest,
  History,
  MessagesSquare,
  MessageCircleQuestion,
  Network,
  Pause,
  Play,
  ScanSearch,
  ShieldCheck,
  SlidersHorizontal,
  Square,
  Workflow,
} from 'lucide-react'
import {
  api,
  NeedsRenewal,
  date,
  errorText,
  finished,
  human,
  money,
  post,
  running,
  short,
  time,
} from './api'
import type {
  Artifact,
  Baseline,
  CheckComparison,
  CheckedPatch,
  Detail,
  Mission,
  Overview,
  Task,
} from './api'
import { BrandMark, Dialog, Events, Mark, Notice, SafeLink } from './shared'
import { CheckedSummary } from './checks'
import { InvitationResult, canTry } from './first-run'
import { LeadQuestions } from './lead-questions'
import { StopReceipt } from './recall'
import { Clarification } from './clarify'
import { canInvestigate, Investigation } from './investigation'
import { Dictation, Speak } from './voice'

import { CapacityCheck, CapacityPreview } from './forecast'
import { ToolCounts, ToolUsage } from './analysis-tools'
import { ForumUse } from './forum-traffic'
import { ChoiceReceipt } from './evaluation-choice'
import { MatrixPace } from './matrix-pace'
import { CorpusEvidence, DeliveryChecks } from './corpus'
import { Observations } from './observations'
import { Executors } from './executors'
import { AttemptInputs } from './attempt-inputs'
import { DeliveryLookup } from './delivery-trace'
import { useRecords } from './pages'

// A completed check can reject a candidate. Keep workflow completion
// distinct from the evaluation of a particular patch.
function taskResult(t: Task, d: Detail) {
  if (t.state === 'pending') return 'waiting'
  if (t.state === 'running') return 'running'
  if (t.state === 'accepted' && t.tally)
    return t.tally.cases === t.tally.passed ? 'passed' : 'failed'
  if (t.state !== 'accepted' || !t.artifact) return t.state
  if (d.mission.repairs?.some((r) => r.branch.artifact === t.artifact))
    return t.role === 'verifier' ? 'passed' : 'CI failed'
  if (t.artifact === d.mission.candidate) return t.role === 'verifier' ? 'passed' : 'selected'
  const check = d.artifacts.find((a) => a.kind === 'verdict' && a.verifies === t.artifact)
  if (check) return check.passed ? 'passed' : t.role === 'verifier' ? 'failed' : 'rejected'
  return 'completed'
}

// The assignment detail retains the exact route for inspection.
function teamProvider(provider: string) {
  switch (provider) {
    case 'local/ensemble-qwen3-4b':
      return 'Qwen3 4B'
    case 'local/wasi-invite-checker':
      return 'Invitation checks'
    case 'local/wasi-function-checker':
      return 'Function checks'
    case 'local/sealed-js':
      return 'Local checker'
    case 'local/planner':
    case 'local/inspector':
    case 'local/patch':
      return 'Practice team'
    default:
      return provider
  }
}

function Teams({ d, inspect }: { d: Detail; inspect: boolean }) {
  const [selected, select] = useState('')
  const [state, filter] = useState('')
  const paged = !!d.next.tasks
  const page = useRecords(d, 'tasks', d.tasks, paged ? state : '')
  const tasks = !paged && state ? page.items.filter((t) => t.state === state) : page.items
  const task = page.items.find((t) => t.id === selected)
  const flat = paged || !!state
  function branch(x: Task) {
    const nested = flat ? [] : tasks.filter((t) => t.parent === x.id)
    const Icon =
      x.role === 'builder'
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
          onClick={() => select(x.id)}
        >
          <span className={'taskIcon ' + x.role}>
            {x.role === 'lead' ? <BrandMark size={21} /> : <Icon size={16} />}
          </span>
          <span className="taskTitle">
            <b>{x.name}</b>
            <small>
              {human(x.role)}
              {x.provider && ' · ' + teamProvider(x.provider)}
            </small>
          </span>
          <Mark state={taskResult(x, d)} />
          <ChevronRight size={14} />
        </button>
        {nested.length > 0 && <ul>{nested.map(branch)}</ul>}
      </li>
    )
  }
  return (
    <div className="teamPanel">
      <div className="row spread">
        <h3>{flat ? 'Assignments' : 'Team structure'}</h3>
        <span className="label">{d.counts.total.toLocaleString()} assignments</span>
      </div>
      {(paged || state || !finished(d.mission)) && (
        <>
          <select
            className="taskFilter"
            aria-label="Assignment state"
            value={state}
            onChange={(e) => {
              page.reset()
              filter(e.target.value)
            }}
          >
            <option value="">All assignments</option>
            <option value="running">Working now</option>
            <option value="ready">Ready</option>
            <option value="pending">Waiting for earlier tasks</option>
            <option value="waiting">Waiting for teammates</option>
            <option value="accepted">Accepted</option>
            <option value="cancelled">Cancelled</option>
          </select>
          {page.controls}
          {!page.loading && !page.error && !tasks.length && (
            <p className="empty">No assignments on this page.</p>
          )}
        </>
      )}
      <ul className="tree">{(flat ? tasks : tasks.filter((t) => !t.parent)).map(branch)}</ul>
      {task && (
        <Dialog close={() => select('')} title={task.name}>
          <TaskInfo
            key={task.attempt || task.id}
            t={task}
            d={d}
            inspect={inspect}
            outcome={taskResult(task, d)}
          />
        </Dialog>
      )}
    </div>
  )
}
function TaskInfo({
  t,
  d,
  inspect,
  outcome,
}: {
  t: Task
  d: Detail
  inspect: boolean
  outcome: string
}) {
  const [selected, expand] = useState('')
  return (
    <>
      <Mark state={outcome} />
      <p>{t.goal}</p>
      {t.output && <blockquote>{t.output}</blockquote>}
      {t.pack && (
        <div className="functionChecks">
          <p>
            Protected group {t.pack.number.toLocaleString()} · {t.pack.count.toLocaleString()}{' '}
            examples
          </p>
          {!!t.partial && t.state === 'running' && (
            <p>{t.partial.toLocaleString()} cases reported so far. Grade pending.</p>
          )}
          <p>
            <code>{t.pack.digest}</code>
          </p>
        </div>
      )}
      {!!t.needs?.length && (
        <section aria-label="Prerequisites">
          <h3>Prerequisites</h3>
          {t.state === 'pending' && (
            <p>This assignment can start once all prerequisites have finished.</p>
          )}
          {t.needs.map((item) => {
            const open = selected === item.id
            return (
              <div key={item.id}>
                {item.evidence ? (
                  <button
                    className="plain"
                    aria-expanded={open}
                    onClick={() => expand(open ? '' : item.id)}
                  >
                    {open ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
                    {item.name}
                  </button>
                ) : (
                  <p>{item.name}</p>
                )}
                {open && item.evidence && <Citation key={item.evidence} d={d} id={item.evidence} />}
                {open && item.check && <Citation key={item.check} d={d} id={item.check} />}
              </div>
            )
          })}
        </section>
      )}
      <div className="kv">
        <span>Role</span>
        <strong>{human(t.role)}</strong>
        <span>Route</span>
        <code>{t.provider ?? 'Waiting'}</code>
        <span>Permissions</span>
        <span>
          {t.role === 'tool'
            ? 'Approved inputs only'
            : Object.entries(t.grant)
                .filter(([, v]) => v === true)
                .map(([k]) => human(k))
                .join(', ')}
        </span>
        {t.tool && (
          <>
            <span>Tool grant</span>
            <code>{t.tool}</code>
          </>
        )}
        {t.grant.target && (
          <>
            <span>Editable file</span>
            <code>{t.grant.target}</code>
          </>
        )}
        <span>Can assign</span>
        <span>{t.grant.delegate?.join(', ') ?? 'None'}</span>
        <span>Attempt</span>
        <code>{t.attempt ?? 'Pending'}</code>
        <span>Assignment</span>
        <code>{t.id}</code>
        {t.parent && (
          <>
            <span>Parent</span>
            <code>{t.parent}</code>
          </>
        )}
        <span>Revision</span>
        <code>{t.revision}</code>
        <span>Turns</span>
        <code>{t.turn}</code>
      </div>
      {inspect && t.attempt && (
        <AttemptInputs
          attempt={t.attempt}
          task={t.id}
          mission={t.mission}
          names={d.topicNames}
          mode="task"
        />
      )}
    </>
  )
}
async function copy(text: string) {
  await navigator.clipboard.writeText(text)
}
type Patch = { mission: string; revision: number; candidate: string; digest: string; diff: string }
async function selectedPatch(m: Mission) {
  const v = await api<Patch>('/v1/missions/' + m.id + '/patch')
  if (v.mission !== m.id || v.revision !== m.revision || v.candidate !== m.candidate || !v.diff)
    throw new Error('The selected patch has changed.')
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(v.diff))
  const hex = Array.from(new Uint8Array(digest), (x) => x.toString(16).padStart(2, '0')).join('')
  if (hex !== v.digest) throw new Error('The downloaded patch did not match its receipt.')
  return v
}
function DownloadPatch({ m }: { m: Mission }) {
  const [busy, wait] = useState(false)
  const [error, setError] = useState('')
  async function download() {
    wait(true)
    setError('')
    try {
      const data = await selectedPatch(m)
      const link = document.createElement('a')
      const url = URL.createObjectURL(new Blob([data.diff], { type: 'text/x-patch;charset=utf-8' }))
      link.href = url
      link.download = 'ensemble-' + data.candidate.slice(-12) + '.patch'
      link.click()
      setTimeout(() => URL.revokeObjectURL(url), 15000)
    } catch (e) {
      setError(errorText(e))
    } finally {
      wait(false)
    }
  }
  return (
    <div>
      <button className="plain link" disabled={busy} onClick={download}>
        <Download size={15} />
        {busy ? 'Checking…' : 'Download patch'}
      </button>
      {error && <p role="alert">{error}</p>}
    </div>
  )
}
function MeasuredRates({ data: b }: { data: Baseline }) {
  return (
    <section className="measured" aria-label={b.name}>
      <div className="rateFormula">
        {b.successes} / {b.trials} by {b.group}
      </div>
      <small>
        {b.filter && (
          <>
            {b.filter.column} = {b.filter.equals} ·{' '}
          </>
        )}
        {b.selected} of {b.rows} records · pooled counts
      </small>
      <table aria-label={b.name}>
        <thead>
          <tr>
            <th>Rank</th>
            <th>Group</th>
            <th>Counts</th>
            <th>Rate</th>
          </tr>
        </thead>
        <tbody>
          {b.rates.map((r) => (
            <tr key={r.group}>
              <td>{r.rank}</td>
              <th scope="row">{r.group}</th>
              <td>
                {r.successes.toLocaleString()} / {r.trials.toLocaleString()}
              </td>
              <td>{r.percent}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <small>Input CSV · SHA-256</small>
      <code>{b.digest}</code>
    </section>
  )
}
function ArtifactView({ a, d, sources = true }: { a: Artifact; d: Detail; sources?: boolean }) {
  const mission = d.mission
  const [copied, done] = useState(false)
  const [problem, warn] = useState('')
  const selected = mission?.state === 'delivered' && mission.candidate === a.id
  async function copyBody() {
    try {
      warn('')
      const value = selected && mission ? (await selectedPatch(mission)).diff : a.body
      await copy(value)
      done(true)
    } catch (e) {
      warn(errorText(e))
    }
  }
  return (
    <details
      className="artifact"
      open={a.kind === 'verdict' || a.kind === 'patch' || !!a.tool || !!a.baseline}
    >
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
        {a.kind === 'verdict' ? (
          <Mark state={a.passed ? 'passed' : 'failed'} />
        ) : selected ? (
          <Mark state="selected" />
        ) : (
          <small>{human(a.kind)}</small>
        )}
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
      ) : a.tool ? (
        <ToolCounts proof={a.tool} />
      ) : a.baseline ? (
        <MeasuredRates data={a.baseline} />
      ) : (
        <p>{a.body}</p>
      )}
      {sources && a.kind === 'patch' && !!a.parts?.length && <ChangeSources patch={a} d={d} />}
      <div className="artifactMeta">
        <code title={a.hash}>{short(a.hash)}</code>
        <button className="plain" onClick={copyBody}>
          <Clipboard size={13} />
          {copied ? 'Copied' : 'Copy'}
        </button>
      </div>
      {problem && <p role="alert">{problem}</p>}
    </details>
  )
}
function OwnerChecks({ d }: { d: Detail }) {
  if (!d.mission.requireHoldout) return null
  const branch = d.effects.find((step) => step.target === '1-branch')
  const h = branch?.holdout
  const state = d.mission.repairing
    ? 'A correction needs a fresh check.'
    : h
      ? h.passed
        ? 'Passed before publication'
        : 'Rejected before GitHub contact'
      : branch?.state === 'checking'
        ? 'Checking the selected patch…'
        : branch?.state === 'failed'
          ? 'Unavailable. A new review is required.'
          : 'Required before publication'
  return (
    <section className="corrections" aria-label="Extra owner checks">
      <div className="row spread">
        <b>Extra owner checks</b>
        {h && !d.mission.repairing && <small>{time(h.at)}</small>}
      </div>
      <p>{state}</p>
      {d.mission.requireEachFile && (
        <p>Each changed file must make a difference to at least one approved test.</p>
      )}
      {h && !d.mission.repairing && (
        <small>
          Receipt <code>{h.checked.slice(0, 12)}</code> · Only this patch and verdict
        </small>
      )}
    </section>
  )
}

function CorrectionHistory({ d }: { d: Detail }) {
  const m = d.mission
  const history = m.repairs || []
  const [expanded, expand] = useState<number>()
  if (!m.repairLimit) return null
  const last = d.effects.find((e) => e.target === '3-checks')
  const active = m.repairing && !finished(m)
  return (
    <section className="corrections" aria-label="CI corrections">
      <div className="row spread">
        <b>CI corrections</b>
        <span>
          {history.length} of {m.repairLimit} started
        </span>
      </div>
      {active && (
        <p>
          {m.state === 'paused' ? 'Work is paused.' : 'The team is checking a new solution.'} The
          previous commit stays in place until a different patch passes independent verification.
        </p>
      )}
      {history.map(({ at, branch, pull, check }, i) => (
        <div className="correction" key={at}>
          <div className="row spread">
            <b>Correction {i + 1}</b>
            <small>{time(at)}</small>
          </div>
          <p>
            {check.failedChecks?.map((c) => c.name).join(', ')} failed on{' '}
            <code>{branch.head?.slice(0, 10)}</code>. <SafeLink href={check.reference} />
          </p>
          <button
            className="plain link"
            aria-expanded={expanded === i}
            onClick={() => expand(expanded === i ? undefined : i)}
          >
            {expanded === i ? <ChevronDown size={14} /> : <ChevronRight size={14} />}{' '}
            {expanded === i ? 'Hide prior evidence' : 'Review prior evidence'}
          </button>
          {expanded === i && (
            <>
              {branch.holdout?.passed && (
                <p>Owner checks passed on the earlier patch at {time(branch.holdout.at)}.</p>
              )}
              <p>
                Original pull request <SafeLink href={pull.reference} />
              </p>
              <code>{branch.head}</code>
              {check.failedChecks?.map((c) => (
                <p key={c.name}>
                  {c.name} · App {c.app} · Run {c.run}
                </p>
              ))}
              {(m.withheldThrough ?? 0) < m.revision && (
                <>
                  <Citation d={d} id={branch.artifact} />
                  <Citation d={d} id={branch.verdict} />
                </>
              )}
            </>
          )}
        </div>
      ))}
      {!m.repairing && last?.state === 'failed' && !!last.failedChecks?.length && (
        <p>
          {last.failedChecks.map((f) => f.name).join(', ')} failed on{' '}
          <code>{last.head?.slice(0, 10)}</code>. No further correction was started.
        </p>
      )}
    </section>
  )
}

function Evidence({ d, o }: { d: Detail; o: Overview }) {
  const inspect = ['admin', 'security'].includes(o.actor.role)
  const link =
    d.effects.find((e) => e.target === '2-pull-request' && e.state === 'confirmed')?.reference ??
    d.effects.find((e) => e.state === 'confirmed')?.reference
  const page = useRecords(d, 'artifacts', [...d.artifacts].reverse())
  const artifacts = page.items
  return (
    <div>
      <div className="row spread">
        <h3>Evidence</h3>
        {d.mission.candidate &&
          d.mission.state === 'delivered' &&
          (d.mission.withheldThrough ?? 0) < d.mission.revision && <DownloadPatch m={d.mission} />}
      </div>
      <CheckedSummary d={d} evidence={CheckedPair} />
      <DeliveryChecks m={d.mission} checks={d.deliveryChecks} />
      <CorpusEvidence m={d.mission} />
      <ForumUse
        key={d.mission.id + '-' + d.mission.revision}
        mission={d.mission}
        inspect={inspect}
      />
      <ToolUsage mission={d.mission} inspect={inspect} />
      {d.mission.checks && (d.mission.withheldThrough ?? 0) < d.mission.revision && (
        <section className="publication functionChecks" aria-label="Protected function checks">
          <h4>Protected function checks</h4>
          <p>
            {d.mission.checks.count} examples for <code>{d.mission.checks.function}</code> in{' '}
            <code>{d.mission.checks.path}</code>.
          </p>
          {!!d.mission.helpers?.length && (
            <p>
              The suite also runs{' '}
              {d.mission.helpers.map((f, i) => (
                <span key={f.path}>
                  {i > 0 ? ' and ' : ''}
                  <code>{f.function}</code> from <code>{f.path}</code>
                </span>
              ))}
              . Each builder can edit one assigned file.
            </p>
          )}
          <details>
            <summary>Check suite ID</summary>
            <code>{d.mission.checks.digest}</code>
            <p>
              The team sees the brief and test counts. Only the checker gets the example inputs and
              expected results.
            </p>
          </details>
        </section>
      )}
      {d.effects.length > 0 && (
        <section className="publication">
          <h4>
            <GitPullRequest size={16} />
            {d.mission.mode === 'local' ? 'Local publication simulation' : 'GitHub publication'}
          </h4>
          <OwnerChecks d={d} />
          <CorrectionHistory d={d} />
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
          {inspect && link && (d.mission.withheldThrough ?? 0) < d.mission.revision && (
            <DeliveryLookup key={d.mission.updated} o={o} link={link} mission={d.mission.id} />
          )}
        </section>
      )}
      {page.controls}
      {artifacts.map((a) => (
        <ArtifactView key={a.id} a={a} d={d} />
      ))}
      {!artifacts.length && !page.loading && !page.error && (
        <p className="empty">Findings, diffs and verification results will appear here.</p>
      )}
    </div>
  )
}
function nextBand(m: Mission, o: Overview) {
  if (m.repeatPost) return m.slots
  return Math.min(
    o.workspace.maxWorkers,
    o.workspace.allowLarge ? 35000 : 1000,
    [16, 100, 1000, 5000, 10000, 25000, 35000].find((n) => n > m.slots) ?? m.slots,
  )
}
function Limits({ m, run, o }: { m: Mission; run: (v: object) => void; o: Overview }) {
  const next = nextBand(m, o)
  const amount = Math.min(o.workspace.budget, m.budget * 2) / 1e6
  const [type, toggle] = useState(next > m.slots ? 'scale' : 'budget')
  const [value, setValue] = useState(next > m.slots ? next : amount)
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
            setValue(e.target.value === 'scale' ? next : amount)
          }}
        >
          {next > m.slots && <option value="scale">Worker slots</option>}
          {!m.corpus && o.workspace.budget > m.budget && (
            <option value="budget">Mission budget in USD</option>
          )}
        </select>
      </label>
      <label>
        Proposed maximum
        <input
          type="number"
          step={type === 'scale' ? 1 : 0.000001}
          min={type === 'scale' ? m.slots + 1 : (m.budget + 1) / 1e6}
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
type LeadDraft = {
  scope: string
  changing: boolean
  text: string
  since?: Pick<Detail['messages'][number], 'id' | 'at'>
}

export function MissionPage({ id, o, refresh }: { id: string; o: Overview; refresh: () => void }) {
  const [d, show] = useState<Detail>()
  const [error, setError] = useState('')
  const [tab, select] = useState('team')
  const [modal, open] = useState('')
  const [draft, setDraft] = useState<LeadDraft>()
  const editor = useRef<HTMLTextAreaElement>(null)
  const [busy, work] = useState(false)
  useEffect(() => {
    let active = true
    api<Detail>('/v1/missions/' + encodeURIComponent(id))
      .then((d) => {
        if (active) show(d)
      })
      .catch((e) => {
        if (active) {
          show(undefined)
          setError(errorText(e))
        }
      })
    return () => {
      active = false
    }
  }, [id, o.cursor])
  if (!d) return <main className="page">{error || 'Loading mission…'}</main>
  const m = d.mission
  const active = d.counts.leased
  const scope = [m.id, m.revision, m.withheldThrough].join('/')
  const unknown = d.expenses.filter((e) => e.state === 'unknown')
  const ownerRejected = m.requireHoldout && d.effects.some((e) => e.holdout?.passed === false)
  const canEdit = o.actor.id === m.owner || o.actor.role === 'admin'
  const canChangeGoal =
    canEdit &&
    !m.repeatPost &&
    !(m.requireCheck && m.crossCheck) &&
    !m.corpus &&
    !m.evaluationChoice &&
    !finished(m) &&
    !o.workspace.frozen &&
    d.effects.length === 0
  const canRevise = canChangeGoal && !m.waitForOwner
  const canAsk = canEdit && (m.withheldThrough ?? 0) < m.revision && o.actor.role !== 'service'
  const investigate = canAsk && !unknown.length && canInvestigate(m, o)
  const investigation = [
    'investigate',
    o.tenant,
    o.workspace.id,
    o.actor.id,
    scope,
    m.generation,
  ].join('/')
  const clarification = 'clarify/' + scope + '/' + m.generation
  const canClarify =
    canAsk &&
    canChangeGoal &&
    o.actor.id === m.owner &&
    (m.state === 'blocked' ||
      (m.state === 'paused' && m.waitForOwner && m.blocker?.role === 'owner')) &&
    m.blocker?.category === 'missing_input' &&
    !m.repairing &&
    !unknown.length &&
    (m.baseBudget ?? 0) > m.spent + m.held &&
    Date.parse(m.expires) > Date.parse(o.now) &&
    (!m.localModel || (m.deviceTurns ?? 0) < 96)
  // A source hold, changed revision or delivery must never turn a
  // question into an instruction (or an instruction into a question).
  const current: LeadDraft =
    draft?.scope === scope && (draft.changing ? canRevise : canAsk)
      ? draft
      : { scope, changing: !canAsk, text: '' }
  const { changing, text, since } = current
  const suggestions = ['questions', o.tenant, o.workspace.id, o.actor.id, scope, m.generation].join(
    '/',
  )
  const canSuggest = canAsk && !changing && !busy && !text && !since
  const voicePause = canAsk && !changing && !busy && running(m)
  function compare(entry: Detail['messages'][number]) {
    if (
      !canAsk ||
      changing ||
      busy ||
      entry.revision !== m.revision ||
      entry.askedBy !== o.actor.id
    )
      return
    setDraft({ ...current, since: { id: entry.id, at: entry.at } })
    editor.current?.focus()
  }
  async function send(path: string, payload: object) {
    work(true)
    setError('')
    try {
      const receipt = await post(path, payload)
      if (
        'acceptMaximum' in payload &&
        (!('digest' in payload) || receipt.id !== payload.digest || receipt.state !== 'settled')
      ) {
        throw new Error('Missing ledger confirmation.')
      }
      if ('currentOnly' in payload && (receipt.id !== m.id || receipt.state !== 'paused')) {
        throw new Error('Missing pause confirmation.')
      }
      // Controls and approvals have their own input. Leave a concurrent
      // question or draft alone, including text typed during the request.
      if (path.endsWith('/questions') || ('action' in payload && payload.action === 'steer')) {
        setDraft((value) => (value === draft ? undefined : value))
      }
      open('')
      refresh()
    } catch (e) {
      if ('currentOnly' in payload) {
        setError(
          'Couldn’t confirm the spoken pause. Check the mission status and use Pause if needed.',
        )
        refresh()
      } else if (e instanceof NeedsRenewal) return
      else if ('acceptMaximum' in payload) {
        setError(
          'Couldn’t confirm the group. Reopen the ledger and check the recorded charges before trying again.',
        )
        refresh()
      } else setError(errorText(e))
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
            <span>
              {m.evaluationChoice
                ? m.evaluationChoice.readers
                  ? 'Hosted selection'
                  : 'On-device evaluation'
                : m.corpus
                  ? 'Protected evaluation'
                  : m.localModel
                    ? 'On-device · Qwen3 4B'
                    : m.mode === 'local'
                      ? 'Practice run'
                      : 'Connected run'}
            </span>
          </div>
          <h1>{m.goal}</h1>
        </div>
        <div className="row actions">
          {canEdit &&
            !finished(m) &&
            !m.waitForOwner &&
            !m.localModel &&
            (!m.evaluationChoice || !!m.corpus) &&
            !o.workspace.frozen &&
            (nextBand(m, o) > m.slots || (!m.corpus && m.budget < o.workspace.budget)) && (
              <button
                className="icon"
                title="Adjust limits"
                aria-label="Adjust limits"
                onClick={() => open('limits')}
              >
                <SlidersHorizontal size={17} /> <span>Limits</span>
              </button>
            )}
          {!finished(m) && (canEdit || o.actor.role === 'security') && (
            <>
              {running(m) ? (
                <button onClick={() => command({ action: 'pause' })} disabled={busy}>
                  <Pause size={14} />
                  Pause
                </button>
              ) : canEdit &&
                !ownerRejected &&
                !(m.evaluationChoice?.attempt && !m.evaluationChoice.selected) &&
                !(
                  m.evaluationChoice?.readers &&
                  !m.corpus &&
                  (m.evaluationChoice.allocated ?? 0) !== (m.evaluationChoice.first ? 1 : 0)
                ) &&
                !m.waitForOwner &&
                m.crossCheck?.state !== 'different' ? (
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
            <ListIcon /> <span>Details</span>
          </button>
        </div>
      </div>
      <div className="stats">
        <div>
          <CheckedSummary d={d} active={active} evidence={CheckedPair} />
        </div>
        <div>
          <span>Tasks completed</span>
          <strong>
            {d.counts.accepted.toLocaleString()}{' '}
            <small>/ {d.counts.total.toLocaleString()} tasks</small>
          </strong>
          {d.counts.total > 0 && (
            <progress
              className="taskProgress"
              aria-label="Tasks completed"
              value={d.counts.accepted}
              max={d.counts.total}
            />
          )}
        </div>
        <div>
          <span>
            {m.corpus
              ? 'Jobs graded'
              : m.evaluationChoice
                ? m.evaluationChoice.readers
                  ? 'Readings reserved'
                  : 'Lead calls'
                : m.localModel
                  ? 'Model calls'
                  : 'Spent'}
          </span>
          <strong>
            {m.corpus ? (
              <>
                {(m.tally?.jobs ?? 0).toLocaleString()}{' '}
                <small>/ {m.corpus.jobs.toLocaleString()}</small>
              </>
            ) : m.evaluationChoice ? (
              m.evaluationChoice.readers ? (
                (m.evaluationChoice.allocated ?? 0)
              ) : (
                (m.deviceTurns ?? 0)
              )
            ) : m.localModel ? (
              <>
                {m.deviceTurns ?? 0} <small>/ 96 calls</small>
              </>
            ) : (
              <>
                {money(m.spent)} <small>/ {money(m.budget)}</small>
              </>
            )}
          </strong>
        </div>
        <div>
          <span>
            {m.corpus
              ? 'Mismatches'
              : m.evaluationChoice
                ? 'Checks offered'
                : m.localModel
                  ? 'Requested'
                  : 'Reserved'}
          </span>
          <strong>
            {m.corpus ? (
              <>
                {((m.tally?.cases ?? 0) - (m.tally?.passed ?? 0)).toLocaleString()}{' '}
                <small>examples</small>
              </>
            ) : m.evaluationChoice ? (
              m.evaluationChoice.options.length
            ) : m.localModel ? (
              <small>{m.deliverable === 'change' ? 'Code change' : 'Research report'}</small>
            ) : (
              money(m.held)
            )}
          </strong>
        </div>
      </div>
      <ChoiceReceipt m={m} />
      {!!m.lastRecall && (canEdit || o.actor.role === 'security') && (
        <StopReceipt key={scope + '/recall/' + m.lastRecall} id={m.id} last={m.lastRecall} />
      )}
      {m.corpus?.matrix && m.state === 'running' && m.partial && (
        <section className="pendingChecks" role="status" aria-label="Provisional progress">
          <div className="row spread">
            <strong>Cases checked</strong>
            <span>
              {((m.tally?.cases ?? 0) + m.partial.cases).toLocaleString()} of{' '}
              {m.corpus.cases.toLocaleString()}
            </span>
          </div>
          <progress
            aria-label="Cases checked"
            max={m.corpus.cases}
            value={(m.tally?.cases ?? 0) + m.partial.cases}
          />
          <p>
            At {new Date(m.partial.at).toLocaleTimeString()}, {m.partial.cases.toLocaleString()} of
            these cases were in {m.partial.jobs.toLocaleString()} unfinished{' '}
            {m.partial.jobs === 1 ? 'job' : 'jobs'}. They count toward grades and activity only
            after completion.
          </p>
        </section>
      )}
      {m.corpus?.matrix &&
        m.state === 'running' &&
        (canEdit || o.actor.role === 'security') &&
        (m.withheldThrough ?? 0) < m.revision && (
          <MatrixPace
            key={[scope, m.generation, m.measurement?.id, o.actor.id, o.actor.role].join('/')}
            m={m}
            canAudit={['admin', 'security'].includes(o.actor.role)}
          />
        )}
      {error && <p role="alert">{error}</p>}
      {m.scaleReview && o.actor.id === m.owner && (
        <div className="row spread reviewBanner">
          <small>
            {m.scaleReview.pending && !pending.some((a) => a.id === m.scaleReview?.pending)
              ? 'The last request expired. Automatic suggestions have stopped.'
              : 'Worker limit suggestions up to ' +
                m.scaleReview.through.toLocaleString() +
                ' · Each increase needs approval'}
          </small>
          <button
            type="button"
            className="plain"
            disabled={busy || o.workspace.frozen}
            onClick={() => command({ action: 'end_scale_reviews' })}
          >
            End suggestions
          </button>
        </div>
      )}
      {pending.map((a) => (
        <section className="approval" key={a.id}>
          <h4>
            {a.kind === 'scale'
              ? 'Increase worker limit to ' + a.proposed
              : 'Increase the budget to ' + money(a.proposed)}
          </h4>
          <p>{a.rationale}</p>
          {!!a.reviewThrough && (
            <p>
              This suggestion changes only the worker limit if approved. Decline to end suggestions
              for this run.
            </p>
          )}
          {a.forecast && <CapacityPreview f={a.forecast} proposed />}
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
      {unknown.length > 0 && (
        <section className="approval">
          {unknown.length === 1
            ? 'Unresolved charge up to ' + money(unknown[0].reserved) + ' · ' + unknown[0].provider
            : unknown.length +
              (d.next.expenses && unknown.length === d.expenses.length ? '+' : '') +
              ' unresolved charges'}
          <button onClick={() => open('ledger')}>
            Review {unknown.length === 1 ? 'hold' : 'holds'}
          </button>
        </section>
      )}
      {d.effects
        .filter((e) => e.state === 'unknown' && (m.state === 'partial' || m.state === 'paused'))
        .map((e) => (
          <section className="approval" key={e.id}>
            Unconfirmed publication · {e.target}
            {canEdit && !o.workspace.frozen && (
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
            {m.investigationOf && (
              <a
                className="link"
                style={{ marginLeft: 'auto' }}
                href={'#mission/' + m.investigationOf.id}
              >
                Original mission <ArrowUpRight size={13} />
              </a>
            )}
            {m.topic && (
              <a className="link" style={{ marginLeft: 'auto' }} href={'#forum/' + m.topic}>
                Team thread <ArrowUpRight size={13} />
              </a>
            )}
          </div>
          <Conversation
            key={scope}
            d={d}
            o={o}
            select={select}
            compare={canAsk && !changing && !busy ? compare : undefined}
            clarify={canClarify && !busy ? () => open(clarification) : undefined}
          />
          {m.state === 'delivered' && (
            <div className="delivered">
              <CheckCircle2 size={16} />{' '}
              {m.corpus
                ? 'Evaluation complete'
                : m.localModel
                  ? 'On-device run complete'
                  : m.mode === 'local'
                    ? 'Practice run complete'
                    : 'Delivery confirmed'}
              {investigate && (
                <button
                  type="button"
                  className="plain link"
                  disabled={busy}
                  onClick={() => open(investigation)}
                >
                  New investigation <ArrowUpRight size={13} />
                </button>
              )}
            </div>
          )}
          {(canAsk || canRevise) && (
            <form
              className="steer"
              onSubmit={(e) => {
                e.preventDefault()
                if ((!text.trim() && !since) || busy) return
                if (changing) void command({ action: 'steer', text })
                else
                  void send('/v1/missions/' + m.id + '/questions', {
                    revision: m.revision,
                    text: text.trim() || 'Catch me up',
                    since: since?.id,
                  })
              }}
            >
              {since && (
                <div className="row compareAnchor">
                  <History size={14} />
                  <span>Since your answer · {date(since.at)}</span>
                  <button
                    className="plain link"
                    type="button"
                    disabled={busy}
                    onClick={() => setDraft({ ...current, since: undefined })}
                    aria-label="Clear comparison"
                  >
                    Clear
                  </button>
                </div>
              )}
              <textarea
                ref={editor}
                rows={2}
                placeholder={
                  changing
                    ? 'Revise the objective…'
                    : since
                      ? 'Send for an update, or ask a follow-up…'
                      : running(m)
                        ? 'How much work is left?'
                        : 'Ask about progress, decisions, checks or cost…'
                }
                aria-label={changing ? 'Revised objective' : 'Question for the lead'}
                maxLength={changing ? 4000 : 2000}
                value={text}
                onChange={(e) => setDraft({ ...current, text: e.target.value })}
                onKeyDown={(e) => {
                  if (!changing && e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
                    e.preventDefault()
                    e.currentTarget.form?.requestSubmit()
                  }
                }}
              />
              {changing && <small>New revision · restores starting limits</small>}
              <div className="row spread questionTools">
                {canRevise && canAsk ? (
                  <button
                    disabled={busy}
                    type="button"
                    className="plain toggleIntent"
                    onClick={() => {
                      setDraft({ scope, changing: !changing, text: '' })
                    }}
                  >
                    {changing ? 'Ask a question' : 'Change objective'}
                  </button>
                ) : (
                  <small>Read-only · mission records</small>
                )}
                <span className="row questionActions">
                  {canSuggest && (
                    <button
                      className="icon"
                      type="button"
                      aria-label="Suggested questions"
                      title="Suggested questions"
                      aria-haspopup="dialog"
                      onClick={() => open(suggestions)}
                    >
                      <MessageCircleQuestion size={16} />
                    </button>
                  )}
                  <Dictation
                    key={[investigation, changing, voicePause].join('/')}
                    pauseCurrent={
                      voicePause
                        ? () => void command({ action: 'pause', currentOnly: true })
                        : undefined
                    }
                    enabled={!!o.voice}
                    accept={(s) => setDraft({ ...current, text: [text, s].join(' ').trim() })}
                  />
                  <button
                    type="submit"
                    className="primary send"
                    aria-label={changing ? 'Update objective' : 'Ask lead'}
                    disabled={busy || (!text.trim() && !since)}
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
                  <small>
                    {d.artifacts.length}
                    {d.next.artifacts ? '+' : ''}
                  </small>
                )}
              </button>
            ))}
          </div>
          <div className="inspectorContent">
            {tab === 'team' ? (
              <Teams key={scope} d={d} inspect={['admin', 'security'].includes(o.actor.role)} />
            ) : tab === 'events' ? (
              <>
                {(m.withheldThrough ?? 0) < m.revision && <Observations key={scope} m={m} />}
                {(m.withheldThrough ?? 0) < m.revision &&
                  ['admin', 'security'].includes(o.actor.role) && (
                    <Executors key={scope + '/processes'} m={m} />
                  )}
                <Events events={d.events} />
              </>
            ) : (
              <Evidence key={scope} d={d} o={o} />
            )}
          </div>
        </section>
      </div>
      {canSuggest && modal === suggestions && (
        <LeadQuestions
          key={suggestions}
          mission={m}
          close={() => open('')}
          choose={(prompt) => {
            const field = editor.current
            open('')
            setDraft({ ...current, text: prompt })
            requestAnimationFrame(() => {
              if (field && field === editor.current && field.value === prompt) field.focus()
            })
          }}
        />
      )}
      {investigate && modal === investigation && (
        <Investigation
          key={investigation}
          mission={m}
          o={o}
          initial={text}
          close={() => open('')}
          refresh={refresh}
        />
      )}
      {canClarify && modal === clarification && (
        <Clarification
          key={clarification}
          mission={m}
          voice={!!o.voice}
          close={() => open('')}
          refresh={refresh}
        />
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
      {modal === 'ledger' && (
        <Dialog close={() => open('')} title="Mission ledger">
          <Ledger
            canAudit={['admin', 'security'].includes(o.actor.role)}
            key={scope}
            inspect={
              (canEdit || o.actor.role === 'security') && (m.withheldThrough ?? 0) < m.revision
            }
            d={d}
            admin={o.actor.role === 'admin'}
            busy={busy}
            approveGroup={(payload) => send('/v1/missions/' + m.id + '/expense-review', payload)}
            submit={(id) =>
              send('/v1/expenses/' + id + '/reconcile', {
                reason: 'Administrator confirmed maximum charge',
              })
            }
          />
        </Dialog>
      )}
      {modal === 'info' && (
        <Dialog close={() => open('')} title="Mission information">
          <div className="kv">
            {m.localModel && (
              <>
                <span>Local model</span>
                <code>{m.localModel}</code>
                <span>Model calls</span>
                <span>{m.deviceTurns ?? 0} of 96</span>
              </>
            )}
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
            <span>
              {!m.forum
                ? 'Off'
                : m.repeatPost
                  ? 'One reviewed request'
                  : m.teamOnly
                    ? 'Team thread only'
                    : m.follow?.length
                      ? 'Team and selected topics'
                      : 'Team and recent posts'}
            </span>
            {m.follow?.map((thread, i) => (
              <div className="followedTopic" key={thread}>
                <span>Topic {i + 1}</span>
                <div>
                  <a className="link" title={thread} href={'#forum/' + thread}>
                    {d.topicNames?.[thread] || thread}
                  </a>
                  {m.fullTopics?.includes(thread) && (
                    <small>Four posts included. New posts will stay on the board.</small>
                  )}
                </div>
              </div>
            ))}
            <span>External writes</span>
            <span>{m.publish ? 'Approved GitHub target' : 'Disabled'}</span>
            {m.publish && (
              <>
                <span>CI corrections</span>
                <span>
                  {m.repairLimit
                    ? (m.repairs?.length ?? 0) + ' of ' + m.repairLimit + ' started'
                    : 'Stop on failure'}
                </span>
              </>
            )}
          </div>
          <button type="button" className="outline" onClick={() => open('ledger')}>
            View ledger
          </button>
          <Notice>
            A leased slot reserves capacity for one assignment. Active model and tool time is
            measured separately.
          </Notice>
        </Dialog>
      )}
    </main>
  )
}
function ListIcon() {
  return <Workflow size={17} />
}

// Only shrink an unambiguous diff. Each file in a multi-file edit must
// have its exact, server-recorded path and its own complete hunks.
function summaryLines(patch: Artifact) {
  const paths = patch.paths
  const lines = patch.body.split('\n')
  const groups: { path: string; lines: string[] }[] = []
  let count = 0
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]
    if (
      line.startsWith('--- a/') &&
      lines[i + 1] === '+++ b/' + line.slice(6) &&
      lines[i + 2]?.startsWith('@@ ')
    ) {
      const path = line.slice(6)
      if (!path || (paths && paths[groups.length] !== path)) return
      groups.push({ path, lines: [] })
      i++
    } else if (/^[+-]/.test(line)) {
      if (!groups.length || line.length > 200 || ++count > 8) return
      groups[groups.length - 1].lines.push(line)
    }
  }
  if (!count || groups.length !== (paths?.length ?? 1) || groups.some((g) => !g.lines.length))
    return
  return groups
}

function SelectedChange({ d, demo }: { d: Detail; demo: boolean }) {
  const m = d.mission
  if (!m.candidate || m.state !== 'delivered' || (m.withheldThrough ?? 0) >= m.revision) return null
  const patch = d.artifacts.find(
    (a) =>
      a.kind === 'patch' && a.id === m.candidate && a.revision === m.revision && a.mission === m.id,
  )
  if (!patch) return null
  const verdict = d.artifacts.find(
    (a) =>
      a.kind === 'verdict' &&
      a.passed &&
      a.verifies === patch.id &&
      a.hash === patch.hash &&
      a.base === patch.base &&
      a.mission === m.id &&
      a.revision === m.revision,
  )
  if (!verdict) return null
  const groups = summaryLines(patch)
  if (!groups) return null
  return (
    <>
      {demo && <InvitationResult mission={m} verdict={verdict} />}
      <figure className="selectedChange" aria-label="Verified edit">
        <figcaption>
          <ShieldCheck size={14} />
          {groups.length === 1 ? 'Verified edit' : `Verified edits in ${groups.length} files`}
        </figcaption>
        {groups.map((g) => (
          <div key={g.path}>
            {groups.length > 1 && <code className="editPath">{g.path}</code>}
            <pre>
              {g.lines.map((line, i) => (
                <span key={i} className={line.startsWith('-') ? 'minus' : 'plus'}>
                  {line}
                  {'\n'}
                </span>
              ))}
            </pre>
          </div>
        ))}
      </figure>
    </>
  )
}

function ConversationText({ d, entry }: { d: Detail; entry: Detail['messages'][number] }) {
  const check =
    entry.kind === 'result' &&
    d.artifacts.find(
      (a) => a.kind === 'report' && a.revision === entry.revision && a.body === entry.text,
    )?.proposedCheck
  if (!check || check.basis !== entry.evidence?.[0]) return <p>{entry.text}</p>
  // Preserve the text fallback for historical records. Only the server's
  // typed report may present a suggestion as an authored check definition.
  const recommendation = 'Lead recommendation · ' + check.title + '\n\n'
  const proposal =
    '\n\nProposed check · not run\nEligible group · ' +
    check.population +
    '\nSuccess · ' +
    check.success +
    '\nComparison · ' +
    check.comparison +
    '\nStill unknown · ' +
    check.uncertainty
  if (!entry.text.startsWith(recommendation) || !entry.text.endsWith(proposal))
    return <p>{entry.text}</p>
  const [basis, ...facts] = entry.text.slice(recommendation.length, -proposal.length).split('\n')
  return (
    <section className="recommendation" aria-label="Lead recommendation">
      <h4>{check.title}</h4>
      <b>{basis}</b>
      <p>{facts.join('\n')}</p>
      <b>Proposed check · not run</b>
      <dl>
        <dt>Eligible group</dt>
        <dd>{check.population}</dd>
        <dt>Success</dt>
        <dd>{check.success}</dd>
        <dt>Comparison</dt>
        <dd>{check.comparison}</dd>
        <dt>Still unknown</dt>
        <dd>{check.uncertainty}</dd>
      </dl>
    </section>
  )
}

function AssumptionRecord({ id, d, revision }: { id: string; d: Detail; revision: number }) {
  const a = useArtifact(id, d)
  if (a === undefined) return <p>Loading observation…</p>
  if (!a || a.kind !== 'baseline' || a.revision !== revision || a.mission !== d.mission.id)
    return <Notice>This observation is unavailable.</Notice>
  return (
    <article>
      <h4>{a.title}</h4>
      {a.baseline ? <MeasuredRates data={a.baseline} /> : <p>{a.body}</p>}
      <code title={a.id}>{short(a.id)}</code>
    </article>
  )
}

function AssumptionSources({ d, entry }: { d: Detail; entry: Detail['messages'][number] }) {
  const [expanded, show] = useState(false)
  const ids = entry.evidence
  if (!ids?.length || !entry.observationNote) return null
  return (
    <section className="assumptionSources" aria-label="What the records show">
      <h4>What the records show</h4>
      <p>{entry.observationNote}</p>
      <button
        className="plain link"
        type="button"
        aria-expanded={expanded}
        onClick={() => show(!expanded)}
      >
        {expanded ? 'Hide' : 'Compare'} {ids.length}{' '}
        {ids.length === 1 ? 'observation' : 'observations'}
        <ChevronDown size={14} />
      </button>
      {expanded && (
        <>
          <p className="note">
            These records were included in the lead’s approved request. The lead may interpret them
            incorrectly.
          </p>
          {ids.map((id) => (
            <AssumptionRecord key={id} id={id} d={d} revision={entry.revision} />
          ))}
        </>
      )}
    </section>
  )
}

function LeadAssumption({
  d,
  entry,
  canAudit,
  reviewEvidence,
  current,
}: {
  d: Detail
  entry: Detail['messages'][number]
  canAudit: boolean
  current?: boolean
  reviewEvidence?: () => void
}) {
  const [active, open] = useState(false)
  const m = d.mission
  const note = entry.assumption
  if (
    !note ||
    entry.author !== 'lead' ||
    (m.withheldThrough ?? 0) >= entry.revision ||
    !entry.task ||
    !entry.attempt
  )
    return null
  if (current && (entry.id !== m.assumptionId || entry.revision !== m.revision)) return null
  const proof = d.planOutcome
  const outcome =
    current &&
    m.state === 'delivered' &&
    !m.repairing &&
    m.candidate &&
    proof?.mission === m.id &&
    proof.revision === m.revision &&
    proof.assumption === entry.id &&
    proof.patch === m.candidate &&
    proof.verdict &&
    proof.paths?.length
      ? proof
      : undefined
  const scores = outcome?.scores
  const label = outcome ? 'Plan and outcome' : current ? 'Working assumption' : 'Earlier assumption'
  const changed = outcome ? 'Changed ' + outcome.paths.join(', ') : ''
  const evidence = scores
    ? scores.baseline + ' → ' + scores.candidate + ' of ' + scores.total + ' checks'
    : 'Passed independent review'
  return (
    <>
      {current ? (
        <button
          type="button"
          className="currentAssumption"
          onClick={() => open(true)}
          aria-label={outcome ? 'Review assumption and outcome' : 'Review working assumption'}
        >
          <strong>{label}</strong>
          <span>{outcome ? evidence + ' · ' + changed : note.premise}</span>
          <ChevronRight size={14} />
        </button>
      ) : (
        <button type="button" className="plain priorAssumption" onClick={() => open(true)}>
          Review earlier assumption <ChevronRight size={13} />
        </button>
      )}
      {active && (
        <Dialog close={() => open(false)} title={label}>
          <div className="assumptionReview">
            <small>
              Lead · Revision {entry.revision} · {date(entry.at)}
            </small>
            <section>
              <h4>What the lead assumed</h4>
              <p>{note.premise}</p>
            </section>
            {outcome && (
              <section className="planResult">
                <h4>What the team delivered</h4>
                <p>
                  {changed}
                  {outcome.testedFunction && (
                    <>
                      <br />
                      Tested <strong>{outcome.testedFunction}</strong>
                    </>
                  )}
                </p>
                <p>
                  {scores ? (
                    <>
                      Passing checks went from <strong>{scores.baseline}</strong> to{' '}
                      <strong>{scores.candidate}</strong> out of {scores.total}.
                    </>
                  ) : (
                    'The independent checker accepted this patch.'
                  )}
                </p>
                <p className="note">
                  These checks cover the change. They cannot establish why users struggled or
                  whether the change helped them.
                </p>
                {reviewEvidence && (
                  <button
                    className="plain link"
                    type="button"
                    onClick={() => {
                      open(false)
                      reviewEvidence()
                    }}
                  >
                    Review evidence <ArrowUpRight size={14} />
                  </button>
                )}
              </section>
            )}
            <AssumptionSources d={d} entry={entry} />
            <section>
              <h4>Alternative considered</h4>
              <p>{note.alternative}</p>
            </section>
            <section>
              <h4>Proposed check</h4>
              <p>{note.check}</p>
            </section>
            <section>
              <h4>Plan at that point</h4>
              <p>{entry.text}</p>
            </section>
            {!outcome && (
              <p className="note">
                This records the lead’s proposal. See the evidence for completed checks.
              </p>
            )}
            <div className="row spread">
              <code title={entry.attempt}>{short(entry.attempt)}</code>
              {canAudit && (
                <AttemptInputs
                  attempt={entry.attempt}
                  task={entry.task}
                  mission={m.id}
                  names={d.topicNames}
                  mode="ledger"
                />
              )}
            </div>
          </div>
        </Dialog>
      )}
    </>
  )
}

function Conversation({
  d,
  o,
  select,
  compare,
  clarify,
}: {
  clarify?: () => void
  d: Detail
  o: Overview
  select: (tab: string) => void
  compare?: (entry: Detail['messages'][number]) => void
}) {
  const [modal, open] = useState('')
  const m = d.mission
  const active = d.counts.leased
  const feed = useRef<HTMLDivElement>(null)
  const tail = useRef<HTMLElement>(null)
  const page = useRecords(d, 'messages', [...d.messages].reverse())
  const entries = [...page.items].reverse().filter((entry, i, all) => {
    const next = all[i + 1]
    return !(
      entry.kind === 'plan' &&
      next?.kind === 'plan' &&
      !entry.assumption &&
      !next.assumption &&
      entry.author === next.author &&
      entry.text === next.text
    )
  })
  const latest = entries.at(-1)?.id
  // Only the latest stop on this revision describes a live decision.
  // An old page can contain the very same text from a previous retry.
  const currentStop =
    !page.after && m.state === 'blocked' && m.blocker
      ? [...entries]
          .reverse()
          .find(
            (entry) =>
              entry.revision === m.revision &&
              entry.kind === 'blocked' &&
              entry.blocker?.category === m.blocker?.category &&
              entry.text === m.result,
          )?.id
      : undefined
  const cited = entries.find(
    (v) => v.id === modal && (v.kind === 'answer' || v.kind === 'result'),
  )?.evidence
  useLayoutEffect(() => {
    const box = feed.current
    const message = tail.current
    if (!box || !message) return
    // Keep short replies at the bottom, but a long answer should open at
    // the first line. Scroll the chat alone and leave the page in place.
    const top =
      message.getBoundingClientRect().top - box.getBoundingClientRect().top + box.scrollTop
    box.scrollTop = Math.min(box.scrollHeight, Math.max(0, top - 16))
  }, [latest, page.after])
  return (
    <>
      {d.workingAssumption && (
        <LeadAssumption
          key={d.workingAssumption.id}
          d={d}
          entry={d.workingAssumption}
          reviewEvidence={() => select('evidence')}
          current
          canAudit={['admin', 'security'].includes(o.actor.role)}
        />
      )}
      {page.controls}
      <div className="chat" ref={feed}>
        {m.withheldThrough && (
          <Notice>
            Evidence through revision {m.withheldThrough} was withheld following a source review.
          </Notice>
        )}
        {entries.map((entry) => (
          <article
            key={entry.id}
            ref={entry.id === latest ? tail : undefined}
            className={'bubble ' + (entry.author === 'lead' ? 'lead' : 'human')}
          >
            <div className="row">
              <span className="chatAvatar">
                {entry.author === 'lead' ? <BrandMark size={21} /> : entry.author[0].toUpperCase()}
              </span>
              <strong>
                {entry.author === 'lead'
                  ? 'Mission lead'
                  : entry.blocker?.role === 'owner'
                    ? 'Mission controls'
                    : (o.members.find((a) => a.id === entry.author)?.name ?? entry.author)}
              </strong>
              <time>{time(entry.at)}</time>
              {entry.kind === 'plan' && <small className="proposal">Proposed plan</small>}
              {entry.kind === 'answer' && <small>From mission records</small>}
              {entry.kind === 'clarification' && (
                <small>Owner clarification · Rev {entry.revision}</small>
              )}
              {entry.kind === 'blocked' && entry.blocker && (
                <small className="proposal">
                  {entry.blocker.role === 'owner'
                    ? 'Owner instruction'
                    : entry.blocker.role === 'verifier'
                      ? 'Verifier reported'
                      : 'Lead reported'}{' '}
                  · {entry.blocker.label}
                </small>
              )}
            </div>
            <ConversationText d={d} entry={entry} />
            {entry.assumption && entry.id !== m.assumptionId && (
              <LeadAssumption
                d={d}
                entry={entry}
                canAudit={['admin', 'security'].includes(o.actor.role)}
              />
            )}
            {entry.kind === 'investigation' && entry.investigation && (
              <a className="link" href={'#mission/' + entry.investigation}>
                Open investigation <ArrowUpRight size={14} />
              </a>
            )}
            {entry.kind === 'result' && entry.revision === m.revision && (
              <SelectedChange d={d} demo={canTry(o)} />
            )}
            {entry.id === currentStop && m.blocker && (
              <aside className="blockGuide" aria-label="Review this decision">
                <strong>Before continuing</strong>
                <p>{m.blocker.guidance}</p>
                {clarify && (
                  <button className="plain link" type="button" onClick={clarify}>
                    Add missing detail <ArrowUpRight size={14} />
                  </button>
                )}
                <button className="plain link" type="button" onClick={() => select('evidence')}>
                  Review evidence <ArrowUpRight size={14} />
                </button>
              </aside>
            )}
            {entry.kind === 'answer' && (
              <div className="row">
                {compare && entry.askedBy === o.actor.id && entry.revision === m.revision && (
                  <button
                    type="button"
                    className="plain link"
                    onClick={() => compare(entry)}
                    title="Compare this answer with the current mission records"
                  >
                    <History size={14} />
                    Update since here
                  </button>
                )}
                {entry.evidence?.length ? (
                  <button className="plain link" onClick={() => open(entry.id)}>
                    {entry.evidence.length} linked{' '}
                    {entry.evidence.length === 1 ? 'record' : 'records'} <ArrowUpRight size={14} />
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
                {!!entry.evidence?.length && (
                  <button className="plain link" onClick={() => open(entry.id)}>
                    {entry.evidence.length === 1
                      ? 'View source'
                      : 'View ' + entry.evidence.length + ' sources'}{' '}
                    <ArrowUpRight size={14} />
                  </button>
                )}
                <Speak text={entry.text} />
              </div>
            )}
          </article>
        ))}
        {!page.after && running(m) && (
          <div className="activityPulse">
            <i className="dot" />{' '}
            {active === 1
              ? '1 agent working'
              : active
                ? active.toLocaleString() + ' agents working'
                : m.state === 'publishing'
                  ? 'Confirming publication'
                  : 'Preparing next step'}
          </div>
        )}
        {!running(m) && m.state !== 'delivered' && !currentStop && m.result && (
          <>
            <Notice>{m.result}</Notice>
            {!page.after && m.state === 'blocked' && m.blocker?.role === 'runtime' && (
              <aside className="blockGuide" aria-label="Stopped by Ensemble">
                <strong>Stopped by Ensemble · {m.blocker.label}</strong>
                <p>{m.blocker.guidance}</p>
                <button className="plain link" type="button" onClick={() => select('events')}>
                  Review activity <ArrowUpRight size={14} />
                </button>
              </aside>
            )}
            {!page.after && clarify && m.blocker && (
              <aside className="blockGuide" aria-label="Review this decision">
                <strong>Before continuing</strong>
                <p>{m.blocker.guidance}</p>
                <button className="plain link" type="button" onClick={clarify}>
                  Add missing detail <ArrowUpRight size={14} />
                </button>
              </aside>
            )}
          </>
        )}
      </div>

      {cited && (
        <Dialog close={() => open('')} title="Linked records">
          {cited.map((id) => (
            <Citation key={id} id={id} d={d} />
          ))}
        </Dialog>
      )}
    </>
  )
}

function useArtifact(id: string, d: Detail) {
  const found = d.artifacts.find((a) => a.id === id)
  const [record, update] = useState<Artifact | null>()
  useEffect(() => {
    if (found) return
    const handle = new AbortController()
    api<Artifact>('/v1/missions/' + d.mission.id + '/artifacts/' + encodeURIComponent(id), {
      signal: handle.signal,
    })
      .then((a) => {
        if (!handle.signal.aborted) update(a)
      })
      .catch(() => {
        if (!handle.signal.aborted) update(null)
      })
    return () => handle.abort()
  }, [d.mission.id, id, found])
  const item = found ?? record
  if (
    item &&
    (item.id !== id ||
      item.mission !== d.mission.id ||
      item.revision <= (d.mission.withheldThrough ?? 0))
  )
    return null
  return item
}
function CheckedPair({
  d,
  record,
  comparison,
}: {
  d: Detail
  record: CheckedPatch
  comparison: CheckComparison
}) {
  const patch = useArtifact(record.patch, d)
  const verdict = useArtifact(record.verdict, d)
  if (patch === undefined || verdict === undefined) return <p>Loading patch and verdict…</p>
  const scores = verdict?.scores
  if (
    !patch ||
    !verdict ||
    !scores ||
    patch.kind !== 'patch' ||
    verdict.kind !== 'verdict' ||
    patch.revision !== d.mission.revision ||
    verdict.revision !== patch.revision ||
    patch.base !== comparison.base ||
    verdict.base !== comparison.base ||
    !patch.hash ||
    verdict.hash !== patch.hash ||
    patch.author === verdict.author ||
    verdict.verifies !== patch.id ||
    Boolean(verdict.passed) !== record.passed ||
    scores.baseline !== comparison.baseline ||
    scores.total !== comparison.total ||
    scores.candidate !== record.candidate
  ) {
    return <Notice>The patch and verdict could not be matched to these results.</Notice>
  }
  return (
    <>
      <ArtifactView d={d} a={verdict} />
      <ArtifactView d={d} a={patch} />
    </>
  )
}

function Citation({ id, d }: { id: string; d: Detail }) {
  const item = useArtifact(id, d)
  return item ? (
    <ArtifactView a={item} d={d} />
  ) : item === null ? (
    <Notice>This record is no longer available.</Notice>
  ) : (
    <p>Loading record…</p>
  )
}

function ChangeSources({ patch, d }: { patch: Artifact; d: Detail }) {
  const [open, show] = useState(false)
  const [current, select] = useState(0)
  const parts = patch.parts
  if (!parts || parts.length < 2 || parts.length > 12 || !parts[current]) return null
  const pair = parts[current]
  return (
    <section className="changeSources" aria-label="Source changes">
      <button className="plain" aria-expanded={open} onClick={() => show(!open)}>
        {open ? <ChevronDown size={16} /> : <ChevronRight size={16} />}
        {parts.length} source patches
      </button>
      {open && (
        <>
          <p>Each check below covers one earlier proposal. The combined patch has its own check.</p>
          <div className="partSelector">
            {parts.map((p, i) => (
              <button
                type="button"
                className="plain"
                key={p.patch}
                aria-pressed={i === current}
                onClick={() => select(i)}
              >
                Patch {i + 1}
              </button>
            ))}
          </div>
          <SourcePair key={pair.patch} patch={patch} pair={pair} d={d} />
        </>
      )}
    </section>
  )
}

function SourcePair({
  patch,
  pair,
  d,
}: {
  patch: Artifact
  pair: { patch: string; verdict: string }
  d: Detail
}) {
  const a = useArtifact(pair.patch, d),
    v = useArtifact(pair.verdict, d)
  if (a === undefined || v === undefined) return <p>Loading source records…</p>
  if (
    !a ||
    !v ||
    a.kind !== 'patch' ||
    v.kind !== 'verdict' ||
    a.id === patch.id ||
    a.hash === patch.hash ||
    a.revision !== patch.revision ||
    v.revision !== a.revision ||
    a.base !== patch.base ||
    v.base !== a.base ||
    v.hash !== a.hash ||
    v.verifies !== a.id ||
    a.author === v.author
  )
    return <Notice>These source records could not be matched.</Notice>
  return (
    <div className="sourcePair">
      <ArtifactView a={a} d={d} sources={false} />
      <ArtifactView a={v} d={d} sources={false} />
    </div>
  )
}

function Ledger({
  canAudit,
  d,
  inspect,
  admin,
  busy,
  submit,
  approveGroup,
}: {
  approveGroup: (payload: object) => void
  canAudit: boolean
  d: Detail
  admin: boolean
  inspect: boolean
  busy: boolean
  submit: (id: string) => void
}) {
  const page = useRecords(d, 'expenses', d.expenses)
  const [selected, open] = useState('')
  const [group, reviewGroup] = useState(false)
  if (admin && group)
    return (
      <ChargeReview
        m={d.mission}
        busy={busy}
        submit={approveGroup}
        cancel={() => reviewGroup(false)}
      />
    )
  const charge = page.items.find((e) => e.id === selected && e.state === 'unknown')
  if (charge && admin)
    return (
      <>
        <p>
          Accept the full {money(charge.reserved)} as spent. This conservative charge cannot be
          undone.
        </p>
        <div className="kv">
          <span>Attempt</span>
          <code>{charge.id}</code>
          <span>Route</span>
          <code>{charge.provider}</code>
        </div>
        <div className="row end">
          <button onClick={() => open('')}>Cancel</button>
          <button className="primary" disabled={busy} onClick={() => submit(charge.id)}>
            Charge reserved maximum
          </button>
        </div>
      </>
    )
  return (
    <>
      <div className="kv">
        <span>Spent</span>
        <strong>{money(d.mission.spent)}</strong>
        <span>Reserved</span>
        <strong>{money(d.mission.held)}</strong>
      </div>
      {admin && (d.mission.mode === 'connected' || d.mission.evaluationChoice?.readers?.length) ? (
        <AccountUsage
          key={[
            d.mission.id,
            d.mission.revision,
            d.mission.generation,
            d.mission.state,
            d.mission.held,
            d.mission.spent,
          ].join('/')}
          m={d.mission}
        />
      ) : null}
      {admin && d.expenses.filter((e) => e.state === 'unknown').length > 1 && (
        <button disabled={busy} onClick={() => reviewGroup(true)}>
          Review unresolved calls together
        </button>
      )}
      {inspect && <CapacityCheck m={d.mission} />}
      {page.controls}
      {!page.loading && !page.error && !page.items.length && (
        <p className="empty">No work has been reserved.</p>
      )}
      {page.items.map((e) => (
        <section className="ledgerRow" key={e.id}>
          <div className="row spread">
            <strong>{e.provider}</strong>
            <Mark state={e.state} />
          </div>
          <code>{e.id}</code>
          <div className="row spread">
            <span>
              {e.state === 'settled'
                ? money(e.charged) + ' charged'
                : money(e.reserved) + ' reserved'}
            </span>
            {canAudit && (
              <AttemptInputs
                key={e.attempt + '-' + (d.mission.withheldThrough ?? 0)}
                attempt={e.attempt}
                task={e.task}
                mission={d.mission.id}
                names={d.topicNames}
                mode="ledger"
              />
            )}
            {admin && e.state === 'unknown' && (
              <button onClick={() => open(e.id)}>Reconcile</button>
            )}
          </div>
        </section>
      ))}
    </>
  )
}
