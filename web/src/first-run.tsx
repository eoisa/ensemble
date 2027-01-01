import { ArrowRight, BadgeCheck, CircleCheck, Cpu, Play, RotateCw } from 'lucide-react'
import type { Artifact, Mission, Overview } from './api'
import './first-run.css'

export function canTry(o: Overview) {
  return (
    o.demo &&
    !o.workspace.singlePilot &&
    !o.actor.suspended &&
    ['admin', 'member'].includes(o.actor.role) &&
    o.sources.some((s) => s.id === 'studio-demo' && s.base === 'fixture-v1' && !s.corpus)
  )
}

export const sampleGoal = 'Make onboarding better.'

export function FirstRun({
  o,
  device,
  choose,
  start,
  busy,
  disabled,
  error,
  retry,
}: {
  o: Overview
  device: boolean
  choose: (local: boolean) => void
  start: () => void
  busy: boolean
  disabled: boolean
  error: string
  retry: boolean
}) {
  const canModel = o.device && o.actor.role === 'admin'
  return (
    <main className="home firstRun">
      <div className="start">
        <div className="eyebrow">
          <span className="dot" />
          Guided alpha · Orbit
        </div>
        <h1>Give the team its first goal</h1>
        <p className="trySummary">
          Invited users are less likely to open their first project in Orbit. Ask the team to find a
          cause and test a fix.
        </p>
      </div>
      <section className="tryChart" aria-label="Sample activation rates">
        <h2>Opened a project within 24 hours</h2>
        <div>
          <span>Direct signup</span>
          <span className="rateBar">
            <span style={{ width: '65%' }} />
          </span>
          <strong>65%</strong>
          <span>390 of 600</span>
        </div>
        <div>
          <span>By invitation</span>
          <span className="rateBar">
            <span style={{ width: '35%' }} />
          </span>
          <strong>35%</strong>
          <span>140 of 400</span>
        </div>
        <p>Sample data. The cause is still unknown.</p>
      </section>
      <section className="tryLaunch" aria-label="Start the guided mission">
        <div className="tryGoal">
          <small>Your request</small>
          <strong>“{sampleGoal}”</strong>
        </div>
        {canModel ? (
          <fieldset disabled={busy || retry}>
            <legend>Choose a team</legend>
            <label>
              <input
                type="radio"
                name="try-team"
                checked={!device}
                onChange={() => choose(false)}
              />
              <span>
                <strong>
                  <Play size={15} />
                  Practice run
                </strong>
                Scripted steps with real checks. Start here.
              </span>
            </label>
            <label>
              <input type="radio" name="try-team" checked={device} onChange={() => choose(true)} />
              <span>
                <strong>
                  <Cpu size={15} />
                  On-device team
                </strong>
                Local Qwen3 4B, up to 96 calls. It may stop without a fix.
              </span>
            </label>
          </fieldset>
        ) : (
          <p className="tryLocal">
            The practice team follows a script and runs real checks. No model is needed.
          </p>
        )}
        <p>
          No charges or GitHub writes. Everyone in this demo workspace can read the new team thread.
          Use sample information only.
        </p>
        <div className="tryActions">
          <button
            className="primary big"
            disabled={disabled || (device && !canModel)}
            onClick={start}
          >
            {busy
              ? 'Starting…'
              : retry
                ? 'Retry submission'
                : device
                  ? 'Start on-device mission'
                  : 'Start practice run'}
            {retry ? <RotateCw size={17} /> : <ArrowRight size={17} />}
          </button>
          <a href="#home">Back to missions</a>
        </div>
        {error && <p role="alert">{error}</p>}
        {o.workspace.frozen && (
          <p role="alert">
            This workspace is paused. Ask the person running the session to check it.
          </p>
        )}
        {device && !canModel && (
          <p role="alert">
            The on-device team is unavailable. Return to missions to check the status before trying
            again.
          </p>
        )}
      </section>
      <p className="tryTip">
        <CircleCheck size={17} />
        <span>
          Once the team starts, open <b>Suggested questions</b> beside the conversation. Try “What
          did you assume and why?” Then check the result in <b>Evidence</b>.
        </span>
      </p>
    </main>
  )
}

// Explain only the two known reports from the embedded invitation demo.
// This never evaluates a generated patch or treats the cohort gap as fixed.
export function InvitationResult({
  mission: m,
  verdict: v,
}: {
  mission: Mission
  verdict: Artifact
}) {
  if (
    m.mode !== 'local' ||
    m.snapshot !== 'studio-demo' ||
    m.state !== 'delivered' ||
    !m.candidate ||
    m.publish ||
    (m.withheldThrough ?? 0) >= m.revision ||
    v.kind !== 'verdict' ||
    !v.passed ||
    v.mission !== m.id ||
    v.revision !== m.revision ||
    v.verifies !== m.candidate
  )
    return null
  const s = v.scores
  if (!s || s.total !== s.candidate || s.total - s.baseline !== 6) return null
  const practice =
    !m.localModel &&
    s.total === 28 &&
    v.body ===
      'Valid invitations improved from 6 to 12 of 12 · 8/8 denied correctly · 8/8 unaffected journeys'
  const device =
    m.localModel === 'ensemble-qwen3-4b' &&
    s.total === 84 &&
    /^Baseline 78\/84 · Candidate 84\/84 · direct invitations 6\/6 · after sign-in 6\/6 · denials 60\/60 · unaffected 12\/12 · checker [0-9a-f]{64}$/.test(
      v.body,
    )
  if (!practice && !device) return null
  return (
    <section className="tryResult" aria-label="Invitation check results">
      <h3>
        <BadgeCheck size={17} />
        Where people land after signing in
      </h3>
      <p>
        The six returning invitees used to land in their default workspace. With this fix, all six
        reached the workspace they were invited to.
      </p>
      <div className="tryScore">
        <span>
          Before{' '}
          <b>
            {s.baseline}/{s.total}
          </b>
        </span>
        <ArrowRight size={15} />
        <span>
          Proposed fix{' '}
          <b>
            {s.candidate}/{s.total}
          </b>
        </span>
      </div>
      <p>
        All {practice ? 8 : 60} invalid invitations were denied. The other {practice ? 8 : 12}{' '}
        visits still worked.
      </p>
      <p>
        <b>No release yet.</b> We still need to measure how many people open a project after the
        change goes live.
      </p>
      <a href="#alpha">
        Try another guided run <ArrowRight size={14} />
      </a>
    </section>
  )
}
