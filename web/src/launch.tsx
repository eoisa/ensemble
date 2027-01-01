import { CheckCircle2, ChevronRight, Clock3 } from 'lucide-react'
import { money, time } from './api'
import type { ActivityRequest, Forecast, Overview } from './api'
import { AccountLimits } from './forecast'
import { Dialog } from './shared'

const leadState = {
  fits: 'The first lead call fits the current limits.',
  mission_budget: 'The mission limit cannot cover the first lead call.',
  workspace_budget: 'The workspace has too little budget left for the first lead call.',
  account_review: 'An administrator needs to review the lead account in Workspace.',
  account_wait: 'The lead account is waiting for its provider.',
  account_limit: 'The lead account is at a request, token or concurrency limit.',
  no_slot: 'There is no free assignment slot right now.',
  no_checkin: 'No worker process has checked in recently.',
  owner_input: 'The lead will wait for your answer before taking an assignment.',
  unpriced: 'The lead has no available price for its first call.',
}

type ReadingLabel = {
  name: string
  description?: string
  function: string
  jobs: number
  examples: number
}
type ExpectedReadings = { lead: string; reviewer: string; entries: ReadingLabel[] }
type PilotLaunch = {
  singlePilot?: boolean
  previewId: string
  at: string
  scope: { tenant: string; space: string }
  snapshot: string
  binding: string
  sourceReview: string
  budget: number
  ownerChecksRequired: boolean
  requireEachFile?: boolean
}

// Export only these receipt fields. Draft contents, actor information,
// routes and live capacity do not belong in the review bundle.
function savePilot(p: PilotLaunch) {
  const copy: PilotLaunch = {
    previewId: p.previewId,
    at: p.at,
    scope: { tenant: p.scope.tenant, space: p.scope.space },
    snapshot: p.snapshot,
    binding: p.binding,
    sourceReview: p.sourceReview,
    budget: p.budget,
    ownerChecksRequired: p.ownerChecksRequired,
    ...(p.singlePilot ? { singlePilot: true } : {}),
    ...(p.requireEachFile ? { requireEachFile: true } : {}),
  }
  const link = document.createElement('a')
  const url = URL.createObjectURL(
    new Blob([JSON.stringify(copy, null, 2) + '\n'], { type: 'application/json' }),
  )
  link.download = 'launch.json'
  link.href = url
  link.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export type LaunchPreview = {
  singlePilot?: boolean
  pilot?: PilotLaunch
  readings?: ReadingLabel[]
  readingReserve?: number
  id: string
  at: string
  mode: 'connected' | 'local' | 'evaluation'
  snapshot: string
  source: string
  base: string
  files: number
  deliverable: 'change' | 'report' | ''
  budget: number
  workspaceRemaining: number
  slots: number
  availableSlots: number
  recentProcesses: number
  checkinSeconds: number
  leadStatus: keyof typeof leadState
  leadReserve: number
  localCalls?: number
  routes: Forecast['routes'] | null
  requireHoldout?: boolean
  requireEachFile?: boolean
  assignFiles?: boolean
  publish: boolean
  forum: boolean
  waitForOwner: boolean
  destination?: {
    repository: string
    base: string
    issue: number
    repairLimit: number
    files: string[]
  }
}

// Refuse incomplete responses and changes to a publication target that
// the owner already selected in the console. The service rechecks the ID.
export function checkTerms(
  v: LaunchPreview,
  draft: {
    mode: string
    deliverable: string
    snapshot: string
    forum: boolean
    publish: boolean
    budget?: number
    repairLimit?: number
  },
  target: Overview['destination'],
  workspace: Pick<Overview, 'tenant' | 'workspace'>,
  menu?: ExpectedReadings,
) {
  if (
    !v ||
    !!v.singlePilot !== !!workspace.workspace.singlePilot ||
    (v.singlePilot && !v.pilot) ||
    typeof v.id !== 'string' ||
    !/^[a-f0-9]{64}$/.test(v.id) ||
    !Object.hasOwn(leadState, v.leadStatus) ||
    !v.source ||
    (!menu && (!v.base || v.files < 1 || v.readings || v.readingReserve)) ||
    !!menu !== (v.mode === 'evaluation') ||
    !Number.isInteger(v.files) ||
    !Number.isFinite(Date.parse(v.at)) ||
    v.mode !== draft.mode ||
    v.snapshot !== draft.snapshot ||
    v.deliverable !== draft.deliverable ||
    v.publish !== draft.publish ||
    v.forum !== draft.forum ||
    (!v.publish && (v.destination || v.assignFiles || v.requireHoldout)) ||
    (v.requireEachFile !== undefined && typeof v.requireEachFile !== 'boolean') ||
    (v.requireEachFile && v.requireHoldout !== true) ||
    (v.assignFiles && (v.mode !== 'connected' || (v.destination?.files?.length ?? 0) < 2)) ||
    (v.mode !== 'local' ? v.budget !== draft.budget : v.localCalls !== 96)
  ) {
    throw new Error('The service returned different mission terms. Refresh and check again.')
  }
  if (v.pilot !== undefined) {
    const p = v.pilot
    const digest = (x: unknown) => typeof x === 'string' && /^[a-f0-9]{64}$/.test(x)
    if (
      !p ||
      v.mode !== 'connected' ||
      !v.publish ||
      v.waitForOwner ||
      v.deliverable !== 'change' ||
      p.scope?.tenant !== workspace.tenant ||
      p.scope?.space !== workspace.workspace.id ||
      p.previewId !== v.id ||
      p.snapshot !== v.snapshot ||
      !digest(p.binding) ||
      !digest(p.sourceReview) ||
      !Number.isSafeInteger(p.budget) ||
      p.budget < 1 ||
      p.budget !== v.budget ||
      typeof p.at !== 'string' ||
      Date.parse(p.at) !== Date.parse(v.at) ||
      (p.singlePilot !== undefined && typeof p.singlePilot !== 'boolean') ||
      !!p.singlePilot !== !!v.singlePilot ||
      p.ownerChecksRequired !== !!v.requireHoldout ||
      p.requireEachFile !== v.requireEachFile
    ) {
      throw new Error('The launch receipt differs from this draft. Refresh and check again.')
    }
  }
  if (menu) {
    const routes = v.routes
    if (
      v.publish ||
      v.forum ||
      v.waitForOwner ||
      v.snapshot ||
      v.files ||
      v.deliverable ||
      !Array.isArray(v.readings) ||
      v.readings.length !== menu.entries.length ||
      menu.entries.length < 2 ||
      menu.entries.length > 6 ||
      !v.readings.every((item, i) => {
        const expected = menu.entries[i]
        return (
          item &&
          item.name === expected.name &&
          item.description === expected.description &&
          item.function === expected.function &&
          item.jobs === expected.jobs &&
          item.examples === expected.examples
        )
      }) ||
      !Array.isArray(routes) ||
      routes.length !== 2 ||
      routes[0].role !== 'lead' ||
      routes[1].role !== 'reviewer' ||
      routes[0].provider !== menu.lead ||
      routes[1].provider !== menu.reviewer ||
      !routes.every(
        (r) =>
          Number.isSafeInteger(r.price) &&
          r.price > 0 &&
          Number.isSafeInteger(r.tokens) &&
          r.tokens > 0,
      ) ||
      routes[0].price !== v.leadReserve ||
      v.readingReserve !== routes[0].price + routes[1].price ||
      v.readingReserve > v.budget
    ) {
      throw new Error(
        'The reader routes, prices or checks changed. Refresh and review the list again.',
      )
    }
  }
  const d = v.destination
  if (
    v.publish &&
    (!target ||
      !d ||
      d.repository !== target.repository ||
      d.base !== target.base ||
      d.issue !== target.issue ||
      d.repairLimit !== (draft.repairLimit ?? 0) ||
      !Array.isArray(d.files) ||
      !d.files.length)
  ) {
    throw new Error('The GitHub destination changed. Refresh and review it again.')
  }
}

export function LaunchReview({
  value: v,
  goal,
  feed,
  tools,
  reviewSlots,
  measurement,
  requireCheck,
  busy,
  error,
  retry,
  close,
  submit,
}: {
  value: LaunchPreview
  goal: string
  feed: string
  tools: string[]
  reviewSlots?: number
  measurement?: ActivityRequest
  requireCheck?: boolean
  busy: boolean
  error: string
  retry: boolean
  close: () => void
  submit: () => void
}) {
  const local = v.mode === 'local'
  const d = v.destination
  const fits = v.leadStatus === 'fits'
  const Icon = fits ? CheckCircle2 : Clock3
  return (
    <Dialog title="Mission check" close={close}>
      <div className="launchReview">
        {v.singlePilot && (
          <p>
            <strong>One pilot mission.</strong> Starting uses this workspace’s only launch, even if
            the change is cancelled or fails. You can reopen the same mission.
          </p>
        )}
        <div className={fits ? 'leadFit' : 'leadWait'}>
          <Icon size={18} />
          <div>
            <strong>{leadState[v.leadStatus]}</strong>
            <p>
              Checked at {time(v.at)}. No budget or slots reserved. Limits are checked again at
              dispatch.
            </p>
          </div>
        </div>
        <div className="launchMetrics">
          <div>
            <small>{local ? 'Local model' : 'Mission limit'}</small>
            <strong>{local ? v.localCalls + ' calls' : money(v.budget)}</strong>
          </div>
          <div>
            <small>{v.readings ? 'Both calls, up to' : 'First call, up to'}</small>
            <strong>
              {v.leadStatus === 'unpriced'
                ? 'Unavailable'
                : money(v.readingReserve ?? v.leadReserve)}
            </strong>
          </div>
          <div>
            <small>Free slots</small>
            <strong>
              {v.availableSlots} of {v.slots}
            </strong>
          </div>
        </div>
        <div>
          <p>
            {local
              ? 'Qwen3 4B runs on this computer.'
              : money(v.workspaceRemaining) + ' left in the workspace after charges and holds.'}
          </p>
          <p>
            {v.recentProcesses.toLocaleString()} worker{' '}
            {v.recentProcesses === 1 ? 'process' : 'processes'} checked in within {v.checkinSeconds}{' '}
            seconds. Activity can change.
          </p>
        </div>
        {v.readings && (
          <section aria-label="Reader limits" className="launchScope">
            <strong>Up to two calls on workspace accounts</strong>
            {v.routes?.map((r) => (
              <p key={r.role}>
                <b>{r.role === 'lead' ? 'Lead' : 'Reviewer'}</b> · {r.provider} · Up to{' '}
                {money(r.price)}
              </p>
            ))}
            <p>
              The reviewer gets a separate request only if the lead selects a check. Either call may
              incur charges. If they disagree, no checker starts.
            </p>
            {v.readingReserve && v.workspaceRemaining < v.readingReserve ? (
              <p role="alert">The remaining workspace budget cannot cover both calls.</p>
            ) : null}
          </section>
        )}
        <div className="capacity">
          <details>
            <summary className="row">
              <ChevronRight size={14} />
              Models and account limits
            </summary>
            <AccountLimits routes={v.routes ?? undefined} />
            {!v.routes?.length && <p>No routes available.</p>}
          </details>
        </div>
        <div className="launchScope">
          {v.readings ? (
            <>
              <strong>What the readers receive</strong>
              <p>{goal}</p>
              {v.readings.map((row) => (
                <div key={row.name}>
                  <b>{row.name}</b> · <code>{row.function}</code> · {row.jobs.toLocaleString()} jobs
                  · {row.examples.toLocaleString()} examples
                  {row.description && <p>{row.description}</p>}
                </div>
              ))}
              <p>
                Each model may decline. Examples, expected answers and source files stay with the
                checker.
              </p>
            </>
          ) : (
            <>
              <strong>
                {v.deliverable === 'change' ? 'Verified change' : 'Research report'} · {v.source}
              </strong>
              <p>
                {v.files.toLocaleString()} {v.files === 1 ? 'file' : 'files'} · Base{' '}
                <code>{v.base}</code>
              </p>
            </>
          )}
          {reviewSlots && (
            <p>
              Request up to {reviewSlots.toLocaleString()} slots. Each increase requires approval.
            </p>
          )}
          {measurement && (
            <p>
              Measure {measurement.target.toLocaleString()} active workers for{' '}
              {measurement.durationSeconds.toLocaleString()} seconds starting{' '}
              {measurement.afterSeconds.toLocaleString()} seconds after submission.
            </p>
          )}
          {requireCheck && <p>Request an independent check before reporting.</p>}
          {tools.length > 0 && <p>Tools allowed · {tools.join(', ')}</p>}
          <p>
            {v.forum ? feed + ' · Workspace members can read the thread.' : 'Forum access off.'}
          </p>
          {d ? (
            <div className="launchWrite">
              <strong>
                Open one pull request in {d.repository} against {d.base} and comment on issue #
                {d.issue}.
              </strong>
              <p>Allowed paths · {d.files.join(', ')}</p>
              {v.assignFiles && (
                <p>
                  Each builder can read and edit one assigned source file. The team still shares the
                  brief, messages and approved discussion.
                </p>
              )}
              {v.requireHoldout && (
                <p>
                  Extra owner checks must pass before GitHub receives each change, including any CI
                  correction.
                </p>
              )}
              {v.requireEachFile && (
                <p>
                  Before publication, the checker leaves out one changed file at a time. If all
                  tests still pass without any one file, the change is withheld.
                </p>
              )}
              <p>CI corrections allowed · {d.repairLimit}. No merge or deployment.</p>
              {v.pilot && !retry && (
                <div>
                  <button type="button" disabled={busy} onClick={() => savePilot(v.pilot!)}>
                    Save launch receipt
                  </button>
                  <p>
                    Keep this file private for pilot review. Saving leaves the mission in draft.
                  </p>
                </div>
              )}
            </div>
          ) : (
            <p>No GitHub writes.</p>
          )}
          {!v.readings && (
            <>
              {!local && <p>Selected material can go to your model providers and incur charges.</p>}
              <details>
                <summary className="row">
                  <ChevronRight size={14} />
                  Mission goal
                </summary>
                <p>{goal}</p>
              </details>
            </>
          )}
        </div>
        {error && <p role="alert">{error}</p>}
        <div className="row spread">
          <button disabled={busy} onClick={close}>
            Back to draft
          </button>
          <button
            className="primary"
            disabled={
              busy || (!retry && !!v.readingReserve && v.workspaceRemaining < v.readingReserve)
            }
            onClick={submit}
          >
            {retry
              ? 'Retry submission'
              : v.readings
                ? 'Approve calls and start'
                : v.waitForOwner
                  ? 'Save and wait for input'
                  : 'Start checked mission'}
          </button>
        </div>
      </div>
    </Dialog>
  )
}
