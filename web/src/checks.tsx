import { useState, type ComponentType } from 'react'
import { createPortal } from 'react-dom'
import { ChevronRight, ShieldCheck } from 'lucide-react'
import type { CheckComparison, CheckedPatch, Detail } from './api'
import { Dialog, Mark } from './shared'

type EvidenceProps = { d: Detail; record: CheckedPatch; comparison: CheckComparison }

function Score({ n, total }: { n: number; total: number }) {
  return (
    <span className="checkCount">
      {n.toLocaleString()} <span>/ {total.toLocaleString()}</span>
    </span>
  )
}

function Passed({ n, total, tone }: { n: number; total: number; tone: string }) {
  return <progress className={'checkMeter ' + tone} aria-hidden="true" max={total} value={n} />
}

// The detail response contains the compact, current comparison even
// when the underlying artifacts have rolled off the first page.
export function CheckedSummary({
  d,
  active,
  evidence: Sources,
}: {
  d: Detail
  active?: number
  evidence: ComponentType<EvidenceProps>
}) {
  const [show, open] = useState(false)
  const [inspected, select] = useState('')
  const m = d.mission
  const c = (m.withheldThrough ?? 0) < m.revision ? d.checkComparison : undefined
  const final =
    m.state === 'delivered' &&
    !m.repairing &&
    c?.rows.find((r) => r.patch === m.candidate && r.passed)
  const header = active !== undefined
  if (!c || !c.rows.length || (header && !final)) {
    if (!header) return null
    return (
      <>
        <span>Agents working</span>
        <strong>
          {active.toLocaleString()} <small>/ {m.slots.toLocaleString()} slots</small>
        </strong>
      </>
    )
  }
  const selected = c.rows.find((r) => r.verdict === inspected)
  return (
    <>
      {header && final ? (
        <button
          className="plain scoreStat"
          type="button"
          aria-label="Review selected patch checks"
          onClick={() => open(true)}
        >
          <span>Selected patch</span>
          <strong>
            {final.candidate.toLocaleString()} <small>/ {c.total.toLocaleString()} checks</small>
            <ChevronRight size={15} />
          </strong>
        </button>
      ) : (
        <button type="button" className="compareChecks" onClick={() => open(true)}>
          <ShieldCheck size={15} />
          {c.rows.length > 1 ? 'Compare patches' : 'Review checks'}
          <ChevronRight size={14} />
        </button>
      )}
      {show &&
        createPortal(
          <Dialog
            title="Independent checks"
            close={() => {
              open(false)
              select('')
            }}
          >
            <section className="checkReview" aria-label="Recent check results">
              <p>
                Revision {m.revision} · Up to four recent results, oldest first. Each patch was
                tested against the same original.
              </p>
              <div className="checkOriginal">
                <div className="row spread">
                  <b>Original</b>
                  <Score n={c.baseline} total={c.total} />
                </div>
                <Passed n={c.baseline} total={c.total} tone="original" />
              </div>
              {c.rows.map((r, i) => {
                const status = m.repairs?.some((a) => a.branch.artifact === r.patch)
                  ? 'CI failed'
                  : r.patch === m.candidate && r.passed && !m.repairing
                    ? 'selected'
                    : r.passed
                      ? 'passed'
                      : 'failed'
                const diff = r.candidate - c.baseline
                const text =
                  diff === 0
                    ? 'Same count'
                    : Math.abs(diff).toLocaleString() + (diff > 0 ? ' more' : ' fewer') + ' passed'
                return (
                  <button
                    key={r.verdict}
                    type="button"
                    className="checkRow"
                    aria-pressed={selected === r}
                    onClick={() => select(selected === r ? '' : r.verdict)}
                  >
                    <span className="row spread">
                      <span className="row">
                        <b>Patch {String.fromCharCode(65 + i)}</b>
                        <Mark state={status} />
                      </span>
                      <Score n={r.candidate} total={c.total} />
                    </span>
                    <Passed
                      n={r.candidate}
                      total={c.total}
                      tone={r.passed ? 'success' : diff < 0 ? 'regressed' : 'partial'}
                    />
                    <span className="row spread">
                      <span>{text}</span>
                      <span className="patchReviewLink">
                        {selected === r ? 'Hide evidence' : 'Inspect patch'}
                        <ChevronRight size={12} />
                      </span>
                    </span>
                  </button>
                )
              })}
              <p>
                Completed tasks include rejected changes. These counts describe the protected tests.
                They do not measure live product impact.
              </p>
              {selected && (
                <section aria-label="Patch evidence" className="checkSource">
                  <h3>Patch {String.fromCharCode(65 + c.rows.indexOf(selected))} evidence</h3>
                  <Sources key={selected.verdict} d={d} record={selected} comparison={c} />
                </section>
              )}
            </section>
          </Dialog>,
          document.body,
        )}
    </>
  )
}
