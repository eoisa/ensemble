import { type ReactNode, useState } from 'react'
import { money, type Corpus, type Mission, type Overview } from './api'
import type { Reviews } from './scale-reviews'
import './evaluation-choice.css'

export const chooseSource = '/lead-selection'
type Offer = { source: string; digest: string; description: string }
type Available = Overview['sources'][number] & { corpus: Corpus }
type Selected = Available & { offer: Offer }

function fits(c: Corpus) {
  return !c.matrix || !!c.jobSeconds
}
function key(c: Available) {
  return c.id + '/' + c.corpus.digest
}
export function useEvaluationMenu(o: Overview, goal: string, reviews: Reviews | undefined) {
  const available = o.sources.filter(
    (s): s is Available =>
      !!s.corpus && fits(s.corpus) && (s.corpus.engine || '') === (o.evaluationEngine || ''),
  )
  const hosted = !!(!o.demo && o.accountReadings && o.routes?.lead && o.routes?.reviewer)
  const enabled = !!(
    ((o.demo && o.device) || hosted) &&
    o.evaluator &&
    o.actor.role === 'admin' &&
    available.length >= 2
  )
  const [values, set] = useState<Offer[]>([])
  const [approval, approve] = useState('')
  const entries: Selected[] = values.flatMap((offer) => {
    const found = available.find((s) => s.id === offer.source && s.corpus.digest === offer.digest)
    return found ? [{ ...found, offer }] : []
  })
  const signature = JSON.stringify([
    o.tenant,
    o.workspace.id,
    o.actor.id,
    o.deviceBinding,
    hosted && [o.routes.lead, o.routes.reviewer],
    goal,
    reviews,
    values,
  ])
  const stale = !enabled || entries.length !== values.length
  const names = new Set(entries.map((s) => s.name.trim().toLowerCase()))
  const invalid = stale
    ? 'The available checks changed. Clear the list and review it again.'
    : values.length < 2
      ? 'Select at least two checks.'
      : names.size !== values.length
        ? 'Each check needs a different name.'
        : values.some((s) => new TextEncoder().encode(s.description.trim()).length > 384)
          ? 'Shorten the descriptions to 384 bytes each.'
          : !goal.trim()
            ? 'Enter a goal before approving the checks.'
            : ''
  function change(v: Offer[]) {
    set(v)
    approve('')
  }
  return {
    enabled,
    hosted,
    available,
    entries,
    invalid,
    stale,
    authorized: !invalid && approval === signature,
    max: entries.reduce((n, x) => Math.min(n, x.corpus.jobs), 35000),
    offers: values.map((v) => ({ ...v, description: v.description.trim() || undefined })),
    toggle: (c: Available, on: boolean) =>
      change(
        on
          ? [...values, { source: c.id, digest: c.corpus.digest, description: '' }]
          : values.filter((v) => v.source !== c.id),
      ),
    describe: (s: Available, label: string) =>
      change(values.map((v) => (v.source === s.id ? { ...v, description: label } : v))),
    accept: (on: boolean) => approve(on && !invalid ? signature : ''),
    reset: () => change([]),
  }
}

function Details({ c }: { c: Corpus }) {
  return (
    <>
      <span>
        {c.jobs.toLocaleString()} jobs · {c.cases.toLocaleString()} cases ·{' '}
        <code>{c.function}</code>
      </span>
      {c.matrix && c.jobSeconds && (
        <strong>
          Up to {((c.jobs + (c.retries ?? 0)) * c.jobSeconds).toLocaleString()} worker seconds,
          including {c.retries ?? 0} retries
        </strong>
      )}
      <details>
        <summary>Check identity</summary>
        <p>{c.provenance}</p>
        <p>
          Source <code>{c.path}</code>
        </p>
        <p>
          Program <code>{c.program}</code>
        </p>
        <p>
          Manifest <code>{c.digest}</code>
        </p>
        {c.matrix && (
          <p>
            Matrix <code>{c.matrix}</code> · {c.jobSeconds} seconds per job
          </p>
        )}
      </details>
    </>
  )
}
export function EvaluationMenu({
  menu,
  children,
}: {
  menu: ReturnType<typeof useEvaluationMenu>
  children: ReactNode
}) {
  const { available, entries } = menu
  return (
    <section className="evaluationMenu corpusChoice" aria-label="Offer checks to the lead">
      <b>Let the lead choose one check</b>
      <div>
        {menu.hosted
          ? 'The lead and reviewer use the workspace’s model accounts. Check both rates before starting.'
          : 'Qwen3 4B runs here.'}{' '}
        They receive your goal plus names, functions, counts and descriptions. Keep examples and
        answers private. Both readings must agree before a check starts.
      </div>
      <div className="row spread">
        <strong>{entries.length} of 6 selected</strong>
        {(!!entries.length || menu.stale) && (
          <button type="button" className="plain link" onClick={menu.reset}>
            Clear checks
          </button>
        )}
      </div>
      <div className="evaluationCatalog">
        {available.map((s) => {
          const order = entries.findIndex((x) => x.id === s.id)
          const chosen = entries[order]
          return (
            <article key={key(s)}>
              <label className="check">
                <input
                  type="checkbox"
                  checked={!!chosen}
                  disabled={menu.stale || (!chosen && entries.length >= 6)}
                  onChange={(e) => menu.toggle(s, e.target.checked)}
                />
                <span>
                  {chosen && <strong>Option {order + 1} · </strong>}
                  {s.name} <small>{s.id.slice(-6)}</small>
                </span>
              </label>
              <Details c={s.corpus} />
              {chosen && (
                <label>
                  Describe {s.name}
                  <textarea
                    rows={2}
                    maxLength={384}
                    value={chosen.offer.description}
                    onChange={(e) => menu.describe(s, e.target.value.replace(/[\r\n\t]+/g, ' '))}
                    placeholder="Which rule does it check? (optional)"
                  />
                </label>
              )}
            </article>
          )
        })}
      </div>
      {children}
      {menu.invalid ? (
        <div role="status">{menu.invalid}</div>
      ) : (
        <label className="check">
          <input
            type="checkbox"
            checked={menu.authorized}
            onChange={(e) => menu.accept(e.target.checked)}
          />
          <span>
            I authorize any one of these {entries.length} checks to run in full.
            <small>
              The lead can choose incorrectly or decline. No file edits, GitHub writes or forum
              access.
              {menu.hosted &&
                ' Up to two model calls can incur charges, including for a declined check.'}
            </small>
          </span>
        </label>
      )}
    </section>
  )
}

export function ChoiceReceipt({ m }: { m: Mission }) {
  const choice = m.evaluationChoice
  if (!choice) return null
  const selected = choice.selected ? choice.options[choice.selected - 1] : undefined
  const first = choice.first ? choice.options[choice.first.option - 1] : undefined
  const alternate = choice.disagreement ? choice.options[choice.disagreement - 1] : undefined
  const title = selected
    ? 'Selected ' + selected.name
    : choice.attempt
      ? 'No check selected'
      : m.state === 'running'
        ? first
          ? 'Confirming the match'
          : 'Choosing a check'
        : 'No decision recorded'
  return (
    <section className="choiceReceipt corpusChoice" aria-label="Lead selection">
      {choice.readers ? (
        <>
          <span>
            Workspace model accounts · {money(m.spent)} spent · {money(m.held)} reserved
          </span>
          {choice.readers.map((r) => (
            <div key={r.role}>
              <strong>{r.role === 'lead' ? 'Lead' : 'Reviewer'}</strong> · {r.provider} · Up to{' '}
              {money(r.price)}
            </div>
          ))}
          {!selected &&
            !choice.attempt &&
            m.state !== 'running' &&
            (choice.allocated ?? 0) !== (first ? 1 : 0) && (
              <div>
                A reading was interrupted. Review the charges and start a new mission to try again.
              </div>
            )}
        </>
      ) : (
        <span>On-device lead · Qwen3 4B</span>
      )}
      <b>{title}</b>
      {first && (
        <small>
          {!choice.attempt
            ? 'First reading · ' + first.name
            : selected
              ? 'Both readings chose the same check.'
              : alternate
                ? 'Readings disagreed · ' + first.name + ' and ' + alternate.name
                : 'The second reading declined ' + first.name + '.'}
        </small>
      )}
      {selected?.description && (
        <div>
          <strong>Approved rule</strong> · {selected.description}
        </div>
      )}
      {choice.plans?.length ? (
        <div>
          <strong>Window fixed at launch</strong> · {choice.plans[0].target.toLocaleString()} active{' '}
          {choice.plans[0].target === 1 ? 'worker' : 'workers'} for{' '}
          {choice.plans[0].durationSeconds.toLocaleString()} s, starting{' '}
          {choice.plans[0].afterSeconds.toLocaleString()} s after submission.
        </div>
      ) : null}
      {choice.reason && (
        <div>
          <strong>{alternate ? 'Second reading' : 'Model explanation'}</strong> · {choice.reason}
        </div>
      )}
      {!selected && choice.attempt && (
        <div>No jobs were launched. Start a new mission to change the goal or list.</div>
      )}
      <details>
        <summary>Review {choice.options.length} approved checks</summary>
        <p>
          Approval <code>{choice.digest}</code>
        </p>
        {choice.first && (
          <>
            <p>
              First reading <code>{choice.first.attempt}</code>
            </p>
            <p>{choice.first.reason}</p>
          </>
        )}
        {choice.attempt && (
          <p>
            Decision <code>{choice.attempt}</code>
          </p>
        )}
        {choice.options.map((v, i) => (
          <article key={v.source}>
            <strong>
              {i + 1}. {v.name}
              {i + 1 === choice.selected ? ' · selected' : ''}
            </strong>
            {v.description && <div>{v.description}</div>}
            <Details c={v.profile} />
            <small>
              Checker <code>{v.profile.checker}</code>
            </small>
            {choice.plans?.[i] && (
              <small>
                {i + 1 === choice.selected ? 'Selected plan' : 'Offered plan'}{' '}
                <code>{choice.plans[i].id}</code>
              </small>
            )}
          </article>
        ))}
      </details>
    </section>
  )
}
