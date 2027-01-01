import { canTry, FirstRun, sampleGoal } from './first-run'
import { chooseSource, EvaluationMenu, useEvaluationMenu } from './evaluation-choice'
import { LaunchReview, checkTerms, type LaunchPreview } from './launch'
import { TopicInputs } from './topic-inputs'
import type { Feed } from './topic-inputs'
import { createRoot } from 'react-dom/client'
import { lazy, Suspense, useEffect, useCallback, useState, useRef, useLayoutEffect } from 'react'
import {
  Activity,
  ArrowRight,
  ArrowUp,
  ChartColumnIncreasing,
  ChevronDown,
  ChevronRight,
  Cpu,
  CircleDot,
  CircleCheck,
  CirclePause,
  CircleAlert,
  CircleX,
  FolderKanban,
  Inbox,
  Layers,
  LogOut,
  Menu,
  MessageSquareText,
  Plus,
  Settings2,
  ShieldCheck,
  X,
  Zap,
} from 'lucide-react'
import '@fontsource-variable/inter'
import '@fontsource-variable/jetbrains-mono'
import './styles.css'
import './panels.css'
import { Renewal, ConfirmedTab } from './renewal'
import {
  api,
  ApiError,
  bindView,
  viewFor,
  date,
  errorText,
  human,
  money,
  post,
  running,
  requestConfirmation,
} from './api'
import type { Overview, Options, Mission } from './api'
import { Dialog, Logo, Notice, SignInFrame } from './shared'
import { ProjectList, historySource, modeLabel } from './history'
import { Forum, Workspace } from './workspace'
import { Outcomes } from './outcomes'
import { ReviewQueue } from './attention'
import { MissionPage } from './mission'
import { Dictation } from './voice'
import { ScaleReviewFields, type Reviews } from './scale-reviews'
import { MeasurementFields, validWindow } from './observations'
import type { ActivityRequest } from './api'

import { PairTerminal, terminalRequest } from './terminal'

import './dashboard.css'
import { ToolPicker } from './analysis-tools'

// Keep investigation views off the initial path. An open tab may point
// to assets from an earlier deployment, so offer a fresh load on failure.
const Oversight = lazy(() =>
  import('./oversight')
    .then(({ Oversight }) => ({ default: Oversight }))
    .catch(() => ({
      default: function ReviewUnavailable() {
        return (
          <main className="page narrow">
            <h1>Oversight unavailable</h1>
            <p role="alert">The review tools could not load. Reload Ensemble to try again.</p>
            <button onClick={() => location.reload()}>Reload Ensemble</button>
          </main>
        )
      },
    })),
)
function SignIn({ reload }: { reload: () => void }) {
  const [opts, setOpts] = useState<Options>()
  const [error, setError] = useState('')
  const [choice, choose] = useState(0)
  const request = terminalRequest(location.hash.slice(1))
  const [tenant, setTenant] = useState(request?.tenant ?? '')
  const [space, setSpace] = useState(request?.space ?? '')
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    api<Options>('/auth/options')
      .then(setOpts)
      .catch((e) => setError(errorText(e)))
  }, [])
  async function login() {
    setBusy(true)
    setError('')
    const who = opts?.accounts?.[choice]
    try {
      const r = await post<{ location?: string }>(
        '/auth/login',
        who
          ? { tenant: who.tenant, space: who.space, user: who.user }
          : {
              tenant,
              space,
              terminal: request,
              mission: /^#mission\/(mission_[a-z0-9_]{1,80})$/.exec(location.hash)?.[1],
            },
      )
      if (r.location) location.assign(r.location)
      else reload()
    } catch (e) {
      setError(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <SignInFrame>
      <h1>Open your workspace</h1>
      <p>
        {opts?.demo
          ? 'Give your team a goal, follow their progress and review the result.'
          : 'Use your organization’s identity to continue.'}
      </p>
      <form
        onSubmit={(e) => {
          e.preventDefault()
          void login()
        }}
      >
        {opts?.demo ? (
          <label>
            Demo identity
            <select value={choice} onChange={(e) => choose(Number(e.target.value))}>
              {opts.accounts?.map((a, i) => (
                <option key={i} value={i}>
                  {a.workspace} · {a.name} · {a.role}
                </option>
              ))}
            </select>
          </label>
        ) : opts?.oidc ? (
          <>
            <label>
              Organization
              <input value={tenant} required onChange={(e) => setTenant(e.target.value)} />
            </label>
            <label>
              Workspace
              <input value={space} required onChange={(e) => setSpace(e.target.value)} />
            </label>
          </>
        ) : null}
        <button className="primary big" disabled={busy || !opts || (!opts.demo && !opts.oidc)}>
          Continue <ArrowRight size={17} />
        </button>
        {error && <p role="alert">{error}</p>}
      </form>
      {opts?.demo && <Notice>Local demo. No provider keys, paid calls or external writes.</Notice>}
    </SignInFrame>
  )
}
function Composer({
  o,
  refresh,
  close,
  guided = false,
}: {
  o: Overview
  refresh: () => void
  close?: () => void
  guided?: boolean
}) {
  const [text, set] = useState(guided ? sampleGoal : '')
  const singlePilot = !!o.workspace.singlePilot
  const [opts, toggle] = useState(singlePilot)
  const [mode, select] = useState(singlePilot ? 'connected' : 'local')
  const [source, pick] = useState(
    guided ? 'studio-demo' : singlePilot ? (o.destination?.snapshot ?? '') : o.sources[0].id,
  )
  const [delivery, setDelivery] = useState('change')
  const [measurement, measure] = useState<ActivityRequest>()
  const [release, setRelease] = useState<{ destination: string; limit: number }>()
  const selectedSource = o.sources.find((s) => s.id === source)
  const corpus = selectedSource?.corpus
  const choosing = source === chooseSource
  const evaluating = choosing || !!corpus
  const [approval, approve] = useState('')
  const matrix = corpus?.matrix && !!corpus.jobSeconds ? source + '/' + corpus.digest : ''
  const needsMatrix = !!corpus?.matrix && (!matrix || approval !== matrix)
  const onDevice = mode === 'device'
  const connected = mode === 'connected'
  const [pickedTools, setTools] = useState<string[]>([])
  const tools =
    (onDevice || connected) && !corpus && o.actor.role === 'admin'
      ? (o.tools ?? []).filter(
          (tool) =>
            tool.snapshot === source && (!connected || tool.roles.some((role) => !!o.routes[role])),
        )
      : []
  const approvedTools = tools.filter((tool) => pickedTools.includes(tool.id))
  const staleTools = approvedTools.length !== pickedTools.length
  const sourceDetails = o.sources.find((s) => s.id === source)
  const protectedCases = sourceDetails?.protectedCases
  const canChange = onDevice
    ? source === 'studio-demo' || !!protectedCases
    : connected && !!o.verifiable?.includes(source)
  const outcome = onDevice || connected ? (canChange ? delivery : 'report') : ''
  const paired = connected && outcome === 'change' && source === o.pairedSource
  const target =
    connected && outcome === 'change' && source === o.destination?.snapshot
      ? o.destination
      : undefined
  const [budget, amount] = useState(Math.min(5, o.workspace.budget / 1e6))
  const micros = Math.round(budget * 1e6)
  const hostedChoice = choosing && !o.demo && !!o.accountReadings
  const invalidBudget =
    (!evaluating || hostedChoice) &&
    !onDevice &&
    (!Number.isSafeInteger(micros) ||
      micros < 1 ||
      micros > o.workspace.budget ||
      micros / 1e6 !== budget)
  const [waitForOwner, waitForAnswer] = useState(false)
  const [reviews, setReviews] = useState<Reviews>()
  const menu = useEvaluationMenu(o, text, reviews)
  const needsConsent = choosing && !menu.authorized
  const maxReview =
    o.actor.role === 'admin' && !onDevice
      ? Math.min(
          o.workspace.allowLarge ? 35000 : 1000,
          o.workspace.maxWorkers,
          choosing ? menu.max : (corpus?.jobs ?? 35000),
        )
      : 0
  const reviewProblem =
    reviews &&
    (!Number.isInteger(reviews.slots) || reviews.slots < 17 || reviews.slots > maxReview
      ? 'Choose a whole number from 17 through ' + maxReview.toLocaleString() + '.'
      : reviews.slots > 1000 && !reviews.large
        ? 'Confirm requests above 1,000 slots.'
        : '')
  const [forum, opt] = useState(guided)
  const [feed, setFeed] = useState<Feed>(
    guided ? { kind: 'team', selected: [] } : { kind: 'recent', selected: [] },
  )
  const [requireCheck, requireDraft] = useState(false)
  const canRequire =
    forum &&
    feed.kind === 'team' &&
    outcome === 'report' &&
    !staleTools &&
    approvedTools.length === 1 &&
    approvedTools[0].roles.includes('lead')
  const teamPreset = o.demo && o.device && source === 'studio-demo' && mode === 'local'
  const needsTopic = forum && !corpus && feed.kind === 'follow' && feed.selected.length === 0
  const destination = target
    ? JSON.stringify([
        target.repository,
        target.base,
        target.issue,
        target.snapshot,
        target.repairLimit,
        paired,
      ])
    : ''
  const publish = !!destination && release?.destination === destination
  function releases(enabled: boolean, limit = 0) {
    setRelease(enabled && destination ? { destination, limit } : undefined)
    request.current = crypto.randomUUID()
  }
  function changeFeed(next: Feed) {
    requireDraft(false)
    setFeed(next)
    releases(false)
    request.current = crypto.randomUUID()
  }
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const field = useRef<HTMLTextAreaElement>(null)
  const request = useRef(crypto.randomUUID())
  const update = (s: string) => {
    releases(false)
    if (reviews?.large) setReviews({ ...reviews, large: false })
    set(s)
  }
  const suggest = (s: string) => {
    requireDraft(false)
    update(s)
    field.current?.focus()
  }
  const draft = {
    goal: text.trim(),
    waitForOwner: waitForOwner || undefined,
    budget: (evaluating && !hostedChoice) || onDevice ? undefined : micros,
    accountReadings: hostedChoice || undefined,
    snapshot: choosing ? '' : source,
    evaluationOffers: choosing ? menu.offers : undefined,
    tools: pickedTools.length ? pickedTools : undefined,
    requireCheck: (canRequire && requireCheck) || undefined,
    matrixId: matrix && approval === matrix ? corpus?.digest : undefined,
    mode: onDevice ? 'local' : mode,
    localModel: onDevice ? 'ensemble-qwen3-4b' : undefined,
    deliverable: outcome,
    measurement,
    reviewSlots: reviews?.slots,
    reviewLarge: reviews?.large || undefined,
    forum: evaluating ? false : forum,
    teamOnly: (!corpus && forum && feed.kind === 'team') || undefined,
    follow: !corpus && forum && feed.kind === 'follow' ? feed.selected.map((t) => t.id) : undefined,
    publish,
    repairLimit: publish && release?.limit ? release.limit : undefined,
  }
  const signature = JSON.stringify([viewFor(o), draft])
  const disabled =
    !text.trim() ||
    busy ||
    o.workspace.frozen ||
    needsTopic ||
    needsMatrix ||
    needsConsent ||
    invalidBudget ||
    !!reviewProblem

  const [checked, saveCheck] = useState<{ signature: string; value: LaunchPreview }>()
  const [checking, showReview] = useState(false)
  const [pending, setPending] = useState<{
    signature: string
    key: ReturnType<typeof crypto.randomUUID>
    previewId?: string
  }>()
  const retry = pending?.signature === signature ? pending : undefined
  const reviewed = checked?.signature === signature ? checked.value : undefined
  const expectedReadings = hostedChoice
    ? {
        lead: o.routes.lead,
        reviewer: o.routes.reviewer,
        entries: menu.entries.map(({ name, corpus, offer }) => ({
          name,
          description: offer.description.trim() || undefined,
          function: corpus.function,
          jobs: corpus.jobs,
          examples: corpus.cases,
        })),
      }
    : undefined
  const canCheck = (connected || onDevice || hostedChoice) && !corpus && o.actor.role === 'admin'
  const feedDescription =
    feed.kind === 'team'
      ? 'Team thread only'
      : feed.kind === 'follow'
        ? 'Team thread and ' + feed.selected.length + ' selected topics'
        : 'Team thread and recent workspace posts'
  async function start(intent: 'direct' | 'check' | 'apply' = 'direct') {
    if (!text.trim() || busy || o.workspace.frozen) return
    if (
      guided &&
      (!canTry(o) ||
        text !== sampleGoal ||
        source !== 'studio-demo' ||
        connected ||
        publish ||
        !forum ||
        feed.kind !== 'team' ||
        (onDevice && (!o.device || o.actor.role !== 'admin')))
    )
      return
    if (singlePilot && !publish) {
      toggle(true)
      setError(
        'Review the repository and issue, then select the pull request option to check this draft.',
      )
      return
    }
    if (needsConsent) {
      toggle(true)
      setError(menu.invalid || 'Confirm that the lead may run one of these checks.')
      return
    }
    if (waitForOwner && (evaluating || reviews || measurement)) {
      toggle(true)
      setError(
        'Resolve your choice before requesting measurements, evaluation or automatic scale proposals.',
      )
      return
    }
    if (staleTools) {
      toggle(true)
      setError('The analysis tools changed. Clear the selection and review the current tools.')
      return
    }
    if (invalidBudget || reviewProblem) {
      toggle(true)
      return
    }
    if (needsMatrix) {
      toggle(true)
      setError('Review the number of cases and confirm the time limit.')
      return
    }
    if (needsTopic) {
      toggle(true)
      setError('Select a public discussion or change the forum setting.')
      return
    }
    if (measurement && !validWindow(measurement)) {
      toggle(true)
      setError('Enter whole numbers within the measurement limits.')
      return
    }
    setBusy(true)
    setError('')
    try {
      const root = '/v1/workspaces/' + o.workspace.id + '/'
      // A transport failure can mean the service already committed. Replay
      // the identical body and key across both submit buttons in this draft.
      if (intent !== 'apply' && retry?.previewId && reviewed) {
        showReview(true)
        return
      }
      if (intent === 'check' || (intent === 'direct' && (hostedChoice || singlePilot))) {
        if (!canCheck || retry) return
        const value = await post<LaunchPreview>(root + 'mission-preview', draft)
        checkTerms(value, draft, target, o, expectedReadings)
        saveCheck({ signature, value })
        showReview(true)
        return
      }
      if (intent === 'apply' && (!reviewed || !canCheck)) return
      if (intent === 'apply' && reviewed) checkTerms(reviewed, draft, target, o, expectedReadings)
      const attempt = retry ?? {
        signature,
        key: request.current,
        previewId: intent === 'apply' ? reviewed?.id : undefined,
      }
      let result
      try {
        result = await post(
          root + 'missions',
          { ...draft, previewId: attempt.previewId },
          attempt.key,
        )
        if (!result.id) throw new Error('Missing mission receipt.')
      } catch (e) {
        if (!(e instanceof ApiError) || e.status >= 500 || retry) {
          setPending(attempt)
          if (!(e instanceof ApiError) || e.status >= 500)
            throw new Error(
              'Submission could not be confirmed. Retry this draft to recover the same mission.',
            )
        }
        throw e
      }
      saveCheck(undefined)
      showReview(false)
      setPending(undefined)
      menu.reset()
      setTools([])
      requireDraft(false)
      waitForAnswer(false)
      update('')
      location.hash = 'mission/' + result.id
      refresh()
      close?.()
    } catch (e) {
      setError(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  if (guided && canTry(o))
    return (
      <FirstRun
        o={o}
        device={onDevice}
        choose={(local) => {
          if (busy || retry) return
          select(local ? 'device' : 'local')
          setError('')
          request.current = crypto.randomUUID()
        }}
        start={() => void start()}
        busy={busy}
        disabled={disabled}
        error={error}
        retry={!!retry}
      />
    )
  if (singlePilot && o.missions.length && !retry) {
    const original = o.missions[0]
    return (
      <Notice>
        This workspace has used its one pilot launch.{' '}
        <a href={'#mission/' + original.id} onClick={close}>
          Open the original mission
        </a>
      </Notice>
    )
  }
  if (singlePilot && o.actor.role !== 'admin')
    return <Notice>An administrator can start this workspace’s one pilot mission.</Notice>
  if (singlePilot && !target)
    return (
      <Notice>
        Import the approved GitHub snapshot in Workspace before starting the pilot. Check that the
        source and verifier match the configured destination.
      </Notice>
    )
  return (
    <>
      <div className="composer">
        {singlePilot && (
          <Notice>
            One pilot mission is available. Write the goal, confirm the repository and issue, then
            check limits. A preview uses no model calls.
          </Notice>
        )}
        <textarea
          ref={field}
          rows={3}
          value={text}
          placeholder="What should the team accomplish?"
          aria-label="Mission goal"
          maxLength={4000}
          onChange={(e) => update(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault()
              void start()
            }
          }}
        />
        {!opts &&
          (reviews ||
            waitForOwner ||
            (mode === 'local' && !evaluating && !!text.trim()) ||
            (!corpus && (onDevice || connected || forum || source !== o.sources[0].id))) && (
            <section className="launchSummary" aria-label="Mission settings">
              <strong>
                {choosing
                  ? 'Lead selection · ' + menu.entries.length + ' checks'
                  : selectedSource?.name}
              </strong>
              {waitForOwner && <span>Waiting for your answer before assigning a lead</span>}
              {outcome && (
                <span>
                  {outcome === 'change' ? 'Verified change' : 'Research report'}
                  {canRequire && requireCheck ? ' · Repeat request required' : ''}
                </span>
              )}
              {approvedTools.length > 0 && (
                <span>Tools allowed · {approvedTools.map((t) => t.key).join(', ')}</span>
              )}
              {mode === 'local' && !evaluating && <span>Scripted team · No model calls</span>}
              {onDevice && <span>Qwen3 4B on this computer · Up to 96 calls</span>}
              {(connected || hostedChoice) && (
                <span>External providers · Limit {invalidBudget ? 'required' : money(micros)}</span>
              )}
              {paired && <span>Two checked statements may be combined in one file</span>}
              {forum && (
                <span>
                  {feedDescription}
                  {' · Workspace members can read the thread'}
                </span>
              )}
              {reviews && (
                <span>
                  Suggest up to {reviews.slots.toLocaleString()} slots · Each increase needs
                  approval
                </span>
              )}
              {publish && target && (
                <strong className="launchWrite">
                  Open a pull request in {target.repository} against {target.base} and update #
                  {target.issue}
                  {release?.limit ? ' · CI correction limit ' + release.limit : ''}
                </strong>
              )}
            </section>
          )}
        {canCheck && (
          <div className="checkLaunch">
            <button
              type="button"
              className="plain"
              disabled={disabled || (singlePilot && !publish) || (!!retry && !retry.previewId)}
              onClick={() => void start('check')}
            >
              {retry?.previewId
                ? 'Review submission'
                : hostedChoice
                  ? 'Review both calls'
                  : 'Check limits'}
            </button>
            <small>{retry ? 'Retry with the same request' : 'Preview only · No model calls'}</small>
          </div>
        )}
        <div className="row spread tools">
          <button className="plain" aria-expanded={opts} onClick={() => toggle(!opts)}>
            <Settings2 size={16} />
            {choosing
              ? 'Lead selection'
              : corpus
                ? 'Protected evaluation'
                : onDevice
                  ? 'On-device model'
                  : mode === 'local'
                    ? 'Practice run'
                    : 'Connected run'}
            <ChevronDown size={13} />
          </button>
          {mode === 'local' && !evaluating && !text.trim() && !opts && (
            <small className="modeHint">Scripted team · No model calls</small>
          )}
          <div className="row">
            <Dictation enabled={!!o.voice} accept={(s) => update([text, s].join(' ').trim())} />
            <button
              className="primary send launchMission"
              disabled={disabled}
              onClick={() => void start()}
              aria-label={
                singlePilot
                  ? 'Review pilot launch'
                  : hostedChoice
                    ? 'Review model charges'
                    : waitForOwner
                      ? 'Save and wait for input'
                      : 'Start mission'
              }
            >
              <span>
                {singlePilot || hostedChoice ? 'Review' : waitForOwner ? 'Save' : 'Start mission'}
              </span>
              <ArrowUp size={17} />
            </button>
          </div>
        </div>
        {opts && (
          <div
            className="opts"
            onChange={() => {
              request.current = crypto.randomUUID()
            }}
          >
            <label>
              Product source
              <select
                disabled={singlePilot}
                value={source}
                onChange={(e) => {
                  const chosen = o.sources.find((s) => s.id === e.target.value)
                  const isMenu = e.target.value === chooseSource && menu.enabled
                  if (!chosen && !isMenu) return
                  menu.reset()
                  setError('')
                  const autoTitle = corpus && text === 'Evaluate ' + selectedSource?.name
                  if (isMenu) {
                    select('evaluation')
                    opt(false)
                    changeFeed({ kind: 'recent', selected: [] })
                    waitForAnswer(false)
                    measure(undefined)
                    if (autoTitle) update('')
                  } else if (chosen?.corpus) {
                    select('evaluation')
                    opt(false)
                    changeFeed({ kind: 'recent', selected: [] })
                    if (!text.trim() || autoTitle) update('Evaluate ' + chosen.name)
                  } else if (evaluating) {
                    select('local')
                    if (autoTitle) update('')
                  }
                  approve('')
                  pick(e.target.value)
                  setTools([])
                  requireDraft(false)
                  setReviews(undefined)
                  releases(false)
                }}
              >
                {(menu.enabled || choosing) && (
                  <option value={chooseSource}>Let the lead choose a check</option>
                )}
                {o.sources
                  .filter(
                    (s) =>
                      !s.corpus ||
                      (o.evaluator && (s.corpus.engine || '') === (o.evaluationEngine || '')),
                  )
                  .map((s) => (
                    <option key={s.id} value={s.id}>
                      {s.name}
                      {s.corpus
                        ? ' · ' + s.corpus.jobs.toLocaleString() + ' jobs · ' + s.id.slice(-6)
                        : ''}
                      {s.measurements ? ' · ' + s.measurements + ' measured' : ''}
                    </option>
                  ))}
              </select>
            </label>
            {choosing ? (
              <EvaluationMenu menu={menu}>
                <MeasurementFields
                  value={measurement}
                  update={(next) => {
                    menu.accept(false)
                    measure(next)
                    releases(false)
                  }}
                />
                {measurement && (
                  <small>
                    Every option gets a plan now. Time spent deciding is part of the same clock. If
                    the lead declines, no plan is selected.
                  </small>
                )}
              </EvaluationMenu>
            ) : corpus ? (
              <div className="corpusChoice">
                <b>Protected evaluation</b>
                <span>
                  {corpus.jobs.toLocaleString()} jobs · {corpus.cases.toLocaleString()} examples
                  {corpus.helperCount
                    ? ' · ' +
                      corpus.helperCount +
                      ' helper ' +
                      (corpus.helperCount === 1 ? 'file' : 'files')
                    : null}
                </span>
                <small>
                  The title labels this run. Every job uses the registered function and fixed
                  examples. No model calls, forum posts or GitHub writes.
                </small>
                {matrix && corpus.jobSeconds && (
                  <>
                    <details>
                      <summary>Review the input matrix</summary>
                      <p>{corpus.provenance}</p>
                      <p>
                        Function <code>{corpus.function}</code> in <code>{corpus.path}</code>
                      </p>
                      <p>
                        Manifest <code>{corpus.digest}</code>
                      </p>
                      <p>
                        Program <code>{corpus.program}</code>
                      </p>
                    </details>
                    <small>
                      Each job can run for {corpus.jobSeconds.toLocaleString()} seconds.{' '}
                      {corpus.retries
                        ? 'The whole run has ' +
                          corpus.retries.toLocaleString() +
                          (corpus.retries === 1 ? ' retry.' : ' retries.')
                        : 'No retries are allowed.'}{' '}
                      Resuming interrupted work uses a retry.
                    </small>
                    <label className="check">
                      <input
                        type="checkbox"
                        checked={!needsMatrix}
                        onChange={(e) => {
                          approve(e.target.checked ? matrix : '')
                          setError('')
                        }}
                      />
                      <span>
                        Run all {corpus.cases.toLocaleString()} cases with a combined limit of{' '}
                        {(
                          (corpus.jobs + (corpus.retries ?? 0)) *
                          corpus.jobSeconds
                        ).toLocaleString()}{' '}
                        worker-seconds.
                      </span>
                    </label>
                  </>
                )}
              </div>
            ) : (
              <div className="cols">
                <label>
                  Execution
                  <select
                    disabled={singlePilot}
                    value={mode}
                    onChange={(e) => {
                      select(e.target.value)
                      setTools([])
                      requireDraft(false)
                      setReviews(undefined)
                      releases(false)
                    }}
                  >
                    <option value="local">Practice (scripted)</option>
                    {o.device && <option value="device">On-device model</option>}
                    {o.actor.role === 'admin' && Object.keys(o.routes).length > 0 && (
                      <option value="connected">Connected</option>
                    )}
                  </select>
                </label>
                {onDevice || connected ? (
                  <label>
                    Deliverable
                    <select
                      disabled={singlePilot}
                      value={outcome}
                      onChange={(e) => {
                        setDelivery(e.target.value)
                        requireDraft(false)
                        releases(false)
                      }}
                    >
                      {canChange && <option value="change">Verified change</option>}
                      <option value="report">Research report</option>
                    </select>
                  </label>
                ) : (
                  <label>
                    Limit in USD
                    <input
                      type="number"
                      step=".000001"
                      min=".000001"
                      max={o.workspace.budget / 1e6}
                      value={budget}
                      onChange={(e) => amount(Number(e.target.value))}
                    />
                  </label>
                )}
              </div>
            )}
            {(connected || hostedChoice) && (
              <label>
                Limit in USD
                <input
                  type="number"
                  step=".000001"
                  min=".000001"
                  max={o.workspace.budget / 1e6}
                  value={budget}
                  onChange={(e) => {
                    amount(Number(e.target.value))
                    if (hostedChoice) menu.accept(false)
                    releases(false)
                  }}
                />
              </label>
            )}
            {onDevice && (
              <Notice>
                Qwen3 4B runs on this computer. Up to 96 model calls. No cloud requests or GitHub
                writes.{!canChange && ' This source has no protected checks. Reports only.'}
                {!!protectedCases && outcome === 'change' && (
                  <>
                    {' '}
                    {protectedCases} protected function checks. A successful run returns a patch for
                    local review.
                    {sourceDetails?.pairStatements &&
                      ' The lead can combine two separately checked statements in one file. The result must pass a new check.'}
                  </>
                )}
              </Notice>
            )}
            {paired && (
              <Notice>
                Each builder can change one statement. The lead can combine two independently
                checked statements in this file. The result must pass a new check.
              </Notice>
            )}
            {(tools.length > 0 || staleTools) && (
              <ToolPicker
                tools={tools}
                selected={pickedTools}
                stale={staleTools}
                change={(next) => {
                  setError('')
                  setTools(next)
                  requireDraft(false)
                  releases(false)
                }}
              />
            )}
            {!evaluating && (
              <label className="check">
                <input
                  type="checkbox"
                  checked={forum}
                  onChange={(e) => {
                    opt(e.target.checked)
                    changeFeed({ kind: 'recent', selected: [] })
                  }}
                />
                Open a team thread and include posts cleared for agents
              </label>
            )}
            {!evaluating && forum && (
              <TopicInputs space={o.workspace.id} value={feed} update={changeFeed} />
            )}
            {canRequire && (
              <label className="check">
                <input
                  type="checkbox"
                  checked={requireCheck}
                  onChange={(e) => {
                    requireDraft(e.target.checked)
                    releases(false)
                  }}
                />
                <span>
                  Require a repeat request with this report
                  <small>
                    The lead must use {approvedTools[0].key} and draft a request for another team.
                    An administrator chooses whether to share it after delivery.
                  </small>
                </span>
              </label>
            )}
            {!singlePilot && o.actor.role !== 'service' && (!evaluating || waitForOwner) && (
              <label className="check">
                <input
                  type="checkbox"
                  checked={waitForOwner}
                  onChange={(e) => {
                    waitForAnswer(e.target.checked)
                    releases(false)
                  }}
                />
                <span>
                  Wait for my answer
                  <small>
                    Save this goal without assigning a lead. Add your choice in the mission to start
                    work.
                  </small>
                </span>
              </label>
            )}
            <ScaleReviewFields
              maximum={maxReview}
              value={reviews}
              update={(v) => {
                setReviews(v)
                releases(false)
              }}
            />
            {o.actor.role !== 'service' && !choosing && (
              <MeasurementFields
                value={measurement}
                update={(next) => {
                  measure(next)
                  releases(false)
                }}
              />
            )}
            {target && (
              <label className="check">
                <input
                  type="checkbox"
                  checked={publish}
                  onChange={(e) => releases(e.target.checked)}
                />
                Open a pull request against {target.repository} ({target.base}) and comment on issue
                #{target.issue}
              </label>
            )}
            {target && publish && !!target.repairLimit && (
              <label>
                Follow-up commits after failed checks
                <select
                  value={release?.limit ?? 0}
                  onChange={(e) => releases(true, Number(e.target.value))}
                >
                  <option value="0">Stop on failure</option>
                  <option value="1">Allow one correction</option>
                  {target.repairLimit >= 2 && <option value="2">Allow two corrections</option>}
                </select>
                {!!release?.limit && (
                  <small>
                    The team may push a newly verified change to this same pull request after
                    required CI fails. The original spending limit still applies.
                  </small>
                )}
              </label>
            )}
            {mode === 'connected' && (
              <Notice>
                This sends selected material to the workspace’s model providers and may incur costs.
                {!canChange &&
                  ' This source has no approved builder and checker pairing. Only research reports are available.'}
                {target && publish && ' The team can open a pull request but cannot merge it.'}
              </Notice>
            )}
          </div>
        )}
      </div>
      {reviewProblem && <p role="alert">{reviewProblem}</p>}
      {invalidBudget && (
        <p role="alert">
          Enter a positive limit up to {money(o.workspace.budget)} with at most six decimal places.
        </p>
      )}
      {checking && reviewed && canCheck && !o.workspace.frozen ? (
        <LaunchReview
          value={reviewed}
          goal={draft.goal}
          feed={feedDescription}
          measurement={draft.measurement}
          reviewSlots={draft.reviewSlots}
          requireCheck={draft.requireCheck}
          tools={approvedTools.map((t) => t.key)}
          busy={busy}
          retry={!!retry}
          error={error}
          close={() => {
            if (!busy) {
              showReview(false)
              if (!retry) setError('')
            }
          }}
          submit={() => void start('apply')}
        />
      ) : (
        error && <p role="alert">{error}</p>
      )}
      {!singlePilot && !evaluating && (
        <div className="row examples">
          {teamPreset && (
            <button
              onClick={() => {
                select('device')
                setTools([])
                setDelivery('change')
                opt(true)
                changeFeed({ kind: 'team', selected: [] })
                setError('')
                toggle(false)
                suggest(text.trim() ? text : 'Make onboarding better.')
                setReviews(undefined)
              }}
            >
              <Cpu size={14} />
              Try a Qwen team
            </button>
          )}
          <button
            onClick={() => {
              setDelivery('change')
              suggest('Make onboarding better.')
            }}
          >
            <Zap size={14} />
            Make onboarding better
          </button>
          <button
            onClick={() => {
              setDelivery('report')
              releases(false)
              suggest('Inventory the source files.')
            }}
          >
            <Layers size={14} />
            Inventory files
          </button>
          {o.sources.some((s) => s.id === source && s.measurements) && (
            <button
              onClick={() => {
                setDelivery('report')
                releases(false)
                suggest('Compare rates across the measured groups.')
              }}
            >
              <Layers size={14} />
              Compare rates
            </button>
          )}
        </div>
      )}
    </>
  )
}
function RecentMission({
  m,
  active,
  close,
  source,
}: {
  m: Mission
  active: boolean
  close: () => void
  source: string
}) {
  const goal = (m.withheldThrough ?? 0) >= m.revision ? 'Withheld mission' : m.goal
  const Icon = running(m)
    ? CircleDot
    : m.state === 'delivered'
      ? CircleCheck
      : m.state === 'paused'
        ? CirclePause
        : ['cancelled', 'archived', 'failed'].includes(m.state)
          ? CircleX
          : CircleAlert
  const updated = new Date(m.updated)
  const compact =
    updated.toDateString() === new Date().toDateString()
      ? updated.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
      : updated.toLocaleDateString([], { month: 'short', day: 'numeric' })
  const stamp = updated.toLocaleString([], {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
  })
  const label = human(m.state) + ' · ' + modeLabel(m) + ' · ' + date(m.updated)
  return (
    <a
      href={'#mission/' + m.id}
      onClick={close}
      className={active ? 'selected' : ''}
      aria-current={active ? 'page' : undefined}
      aria-label={[goal, source, label, m.id.slice(-6)].filter(Boolean).join(' · ')}
      title={[goal, source, label, m.id].filter(Boolean).join('\n')}
    >
      <Icon aria-hidden size={14} className={running(m) ? 'runningIcon' : ''} />
      <span>
        {goal}
        <small className={source ? 'recentSource' : undefined}>
          {source ? (
            <>
              <span>
                {modeLabel(m)} · <bdi>{source}</bdi>
              </span>
              <time dateTime={m.updated}>{compact}</time>
            </>
          ) : (
            <>
              {modeLabel(m)} · {stamp}
            </>
          )}
        </small>
      </span>
    </a>
  )
}
function Home({ o, refresh }: { o: Overview; refresh: () => void }) {
  return (
    <main className="home dashboard">
      <div className="start">
        <div className="missionIntro">
          <h1>
            {o.workspace.singlePilot
              ? o.missions.length
                ? 'Your pilot mission'
                : 'Plan your pilot mission'
              : 'What’s the mission?'}
          </h1>
          <p>Describe the goal. Your lead will divide the work and keep you updated.</p>
        </div>
        <Composer o={o} refresh={refresh} />
        {canTry(o) && (
          <a href="#alpha" className="tryLink">
            New here? Try a guided mission <ArrowRight size={14} />
          </a>
        )}
      </div>
      <ProjectList o={o} />
    </main>
  )
}
const destinations = [
  { id: 'home', name: 'Missions', Icon: FolderKanban },
  { id: 'attention', name: 'Review queue', Icon: Inbox },
  { id: 'outcomes', name: 'Change outcomes', Icon: ChartColumnIncreasing },
  { id: 'forum', name: 'Forum', Icon: MessageSquareText },
  { id: 'oversight', name: 'Oversight', Icon: ShieldCheck },
  { id: 'workspace', name: 'Workspace', Icon: Settings2 },
]

function visibleDestinations(o: Overview) {
  return destinations.filter(({ id }) => {
    if (id === 'attention' || id === 'outcomes') return o.actor.role !== 'service'
    if (id === 'oversight') return ['admin', 'security'].includes(o.actor.role)
    return true
  })
}

// Keep mission goals, workspace names and terminal challenges out of tab history.
function sectionName(o: Overview, route: string) {
  const [page, id] = route.split('/')
  if (page === 'mission' && id) return 'Mission'
  if (page === 'terminal') return 'Connect terminal'
  if (route === 'alpha' && canTry(o)) return 'Guided mission'
  return visibleDestinations(o).find((d) => d.id === page)?.name ?? 'Missions'
}

function Side({
  o,
  page,
  selected,
  start,
  logout,
  close,
}: {
  o: Overview
  page: string
  selected?: string
  start: () => void
  logout: () => void
  close: () => void
}) {
  const alerts = o.openIncidents
  return (
    <aside className="side" id="workspace-menu">
      <div className="row spread sideTitle">
        <a href="#home" onClick={close} aria-label="Ensemble home">
          <Logo />
        </a>
        <button onClick={close} className="icon mobile" aria-label="Close menu">
          <X size={18} />
        </button>
      </div>
      <button
        className="newMission"
        onClick={() => {
          close()
          start()
        }}
      >
        <Plus size={16} />
        {o.workspace.singlePilot ? 'Pilot mission' : 'New mission'}
        <kbd>⌘ K</kbd>
      </button>
      <nav aria-label="Workspace">
        {visibleDestinations(o).map(({ id, name, Icon }) => (
          <a
            href={'#' + id}
            key={id}
            onClick={close}
            aria-current={page === id || (page === 'mission' && id === 'home') ? 'page' : undefined}
          >
            <Icon size={17} />
            {name}
            {id === 'attention' && o.attention && (
              <span className="reviewDot" role="img" aria-label="Review needed" />
            )}
            {id === 'oversight' && alerts > 0 && <span className="alertCount">{alerts}</span>}
          </a>
        ))}
      </nav>
      {o.missions.length > 0 && (
        <div className="recentLinks">
          <div className="label">Recent</div>
          {o.missions.slice(0, 12).map((m) => (
            <RecentMission
              key={m.id}
              m={m}
              active={m.id === selected}
              close={close}
              source={historySource(o, m)}
            />
          ))}
        </div>
      )}
      <div className="userBlock">
        <a href="#workspace" className="workspaceMini" onClick={close}>
          <div className="row spread">
            <span className="row">
              <Activity size={14} />
              Workspace use
            </span>
            <strong>{money(o.workspace.spent + o.workspace.held)}</strong>
          </div>
          <progress max={o.workspace.budget} value={o.workspace.spent + o.workspace.held} />
          <small>
            {o.demo ? 'Local demo' : 'Account limits'} · {money(o.workspace.budget)} limit
          </small>
        </a>
        <div className="row">
          <span className="avatar">
            {o.actor.name
              .split(' ')
              .map((w) => w[0])
              .join('')
              .slice(0, 2)}
          </span>
          <div className="accountName">
            <b>{o.actor.name}</b>
            <small>{o.actor.role}</small>
          </div>
          <button
            className="icon"
            title="Confirm identity"
            aria-label="Confirm identity"
            onClick={() => {
              close()
              requestConfirmation()
            }}
          >
            <ShieldCheck size={16} />
          </button>
          <button className="icon" title="Sign out" aria-label="Sign out" onClick={logout}>
            <LogOut size={16} />
          </button>
        </div>
      </div>
    </aside>
  )
}
function App() {
  const [o, set] = useState<Overview | null>()
  const [error, setError] = useState('')
  const [route, go] = useState(location.hash.slice(1) || 'home')
  const [page, id] = route.split('/')
  const section = o ? sectionName(o, route) : ''
  useEffect(() => {
    document.title = section ? section + ' · Ensemble' : 'Ensemble'
  }, [section])
  const [modal, open] = useState(false)
  const [mobile, slide] = useState(false)
  const menuButton = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    if (!mobile) return
    const button = menuButton.current
    document.querySelector<HTMLAnchorElement>('#workspace-menu a')?.focus()
    const smallScreen = window.matchMedia('(max-width: 800px)')
    const close = () => slide(false)
    smallScreen.addEventListener('change', close)
    return () => {
      smallScreen.removeEventListener('change', close)
      button?.focus({ preventScroll: true })
    }
  }, [mobile])
  const [online, connect] = useState(false)
  const [sessionVersion, rotate] = useState(0)
  const [expires, expire] = useState(0)
  const [stale, hidePrivate] = useState(false)
  const serial = useRef(0)
  const refresh = useCallback(async () => {
    const n = ++serial.current
    const started = Date.now()
    try {
      const data = await api<Overview>('/v1/overview')
      if (n === serial.current) {
        const earliest = data.reviews[0]
        const deadline = earliest
          ? started + (Date.parse(earliest.expires) - Date.parse(data.now))
          : 0
        set(data)
        expire(deadline)
        hidePrivate(!!deadline && !(Date.now() < deadline))
        setError('')
      }
    } catch (e) {
      if (n !== serial.current) return
      if (e instanceof ApiError && [401, 403].includes(e.status)) set(null)
      else setError(errorText(e))
    }
  }, [])
  useEffect(() => {
    const hash = () => {
      go(location.hash.slice(1) || 'home')
      open(false)
      slide(false)
    }
    window.addEventListener('hashchange', hash)
    void refresh()
    return () => window.removeEventListener('hashchange', hash)
  }, [refresh])
  const rotated = useCallback(() => {
    rotate((n) => n + 1)
    void refresh()
  }, [refresh])
  const scope = o ? viewFor(o) : ''
  useLayoutEffect(() => bindView(scope), [scope])
  useEffect(() => {
    const changed = () => {
      serial.current++
      set(undefined)
      slide(false)
      location.hash = 'home'
      void refresh()
    }
    window.addEventListener('ensemble:view-changed', changed)
    return () => window.removeEventListener('ensemble:view-changed', changed)
  }, [refresh])
  useEffect(() => {
    if (!o) return
    const stream = new EventSource('/v1/events?after=' + o.cursor)
    stream.onopen = () => connect(true)
    stream.onerror = () => {
      connect(false)
      void refresh()
    }
    stream.addEventListener('change', refresh)
    const keys = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key === 'k') {
        e.preventDefault()
        slide(false)
        open(true)
      }
      if (e.key === 'Escape') slide(false)
    }
    window.addEventListener('keydown', keys)
    const focus = () => {
      void refresh()
    }
    window.addEventListener('focus', focus)
    return () => {
      stream.close()
      window.removeEventListener('keydown', keys)
      window.removeEventListener('focus', focus)
    }
  }, [scope, refresh, sessionVersion])
  useEffect(() => {
    if (!expires || !o) return
    const retire = () => {
      // Hide temporary views even if the network is down. The server
      // enforces each actual read against the database clock.
      hidePrivate(true)
      void refresh()
    }
    const check = () => {
      if (Date.now() >= expires) retire()
    }
    const timer = setTimeout(retire, Math.max(100, expires - Date.now()))
    document.addEventListener('visibilitychange', check)
    return () => {
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', check)
    }
  }, [expires, refresh, o])
  // Proposals can expire without a workspace event. Refresh the indicator
  // while lit, even if the owner is looking at a different mission.
  useEffect(() => {
    if (!o?.attention) return
    const timer = setInterval(() => {
      if (!document.hidden) void refresh()
    }, 30000)
    return () => clearInterval(timer)
  }, [scope, o?.attention, refresh])
  async function logout() {
    try {
      await post('/auth/logout')
    } catch (e) {
      if (!(e instanceof ApiError && e.status === 409)) setError(errorText(e))
      return
    }
    serial.current++
    set(null)
    location.hash = ''
    slide(false)
    open(false)
  }
  if (o === null) return <SignIn reload={refresh} />
  if (!o)
    return (
      <div className="loading">
        <Logo />
        {error ? (
          <>
            <p role="alert">{error}</p>
            <button onClick={refresh}>Retry</button>
          </>
        ) : (
          <span role="status">Opening workspace…</span>
        )}
      </div>
    )
  const m: Mission | undefined = o.missions.find((v) => v.id === id)
  return (
    <div key={scope} className={'shell ' + (mobile ? 'drawer' : '')}>
      <Renewal o={o} rotated={rotated} />
      {mobile && (
        <button className="scrim" aria-label="Dismiss menu" onClick={() => slide(false)} />
      )}
      <Side
        o={o}
        page={page}
        selected={id}
        close={() => slide(false)}
        start={() => open(true)}
        logout={logout}
      />
      <div className="content" inert={mobile}>
        <header className="top">
          <div className="row">
            <button
              ref={menuButton}
              className="icon mobile"
              aria-label="Menu"
              aria-controls="workspace-menu"
              aria-expanded={mobile}
              onClick={() => slide(true)}
            >
              <Menu size={19} />
            </button>
            <a href="#home" className="workspaceHome">
              <Logo />
              <span className="workspaceSymbol" aria-hidden="true">
                {o.workspace.name[0]}
              </span>
              <span className="workspaceName">{o.workspace.name}</span>
            </a>
            <ChevronRight size={14} />
            <span className="crumb">{page === 'mission' && m ? m.goal : section}</span>
          </div>
          <span className="live">
            <i className={'dot ' + (online ? '' : 'offline')} />
            {online ? 'Live' : 'Connecting'}
          </span>
        </header>
        {o.workspace.frozen && (
          <div className="freezeBanner" role="status">
            Workspace paused. New assignments and publication are on hold.{' '}
            <a href="#workspace">View controls</a>
          </div>
        )}
        {error && <p role="alert">{error}</p>}
        {page === 'terminal' ? (
          <PairTerminal o={o} route={route} key={route} />
        ) : route === 'alpha' && canTry(o) ? (
          <Composer key={'alpha/' + viewFor(o)} o={o} refresh={refresh} guided />
        ) : page === 'mission' && id ? (
          <MissionPage key={id} id={id} o={o} refresh={refresh} />
        ) : stale && (page === 'forum' || page === 'oversight') ? (
          <main className="page narrow">
            <h1>Review access has changed</h1>
            <p>Reconnect to check which discussions are still available.</p>
            <button onClick={() => void refresh()}>Check access</button>
          </main>
        ) : page === 'attention' && o.actor.role !== 'service' ? (
          <ReviewQueue o={o} />
        ) : page === 'outcomes' && o.actor.role !== 'service' ? (
          <Outcomes o={o} />
        ) : page === 'forum' ? (
          <Forum key={route} o={o} refresh={refresh} />
        ) : page === 'workspace' ? (
          <Workspace o={o} refresh={refresh} />
        ) : page === 'oversight' && ['admin', 'security'].includes(o.actor.role) ? (
          <Suspense
            fallback={
              <main className="page narrow" role="status">
                Loading oversight…
              </main>
            }
          >
            <Oversight o={o} refresh={refresh} />
          </Suspense>
        ) : (
          <Home o={o} refresh={refresh} />
        )}
      </div>
      {modal && (
        <Dialog
          close={() => open(false)}
          title={o.workspace.singlePilot ? 'Pilot mission' : 'New mission'}
        >
          <Composer o={o} refresh={refresh} close={() => open(false)} />
        </Dialog>
      )}
    </div>
  )
}
createRoot(document.getElementById('root')!).render(
  location.hash === '#confirmed' ? <ConfirmedTab /> : <App />,
)
