import { useState } from 'react'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import './activity-timeline.css'

export type ShortfallLimits = {
  tooFewJobsNs: number
  tooFewGrantsNs: number
  tooLittleProgressNs: number
}

type Data = {
  shortfallLimits?: ShortfallLimits
  coverage?: { complete: boolean; assigned: number; finished: { jobs: number } }
  window: { durationNs: number; target: number; plan?: unknown; corpus?: { jobs: number } }
  perSecondMinima?: number[]
  perSecondPeaks?: number[]
  perSecondBelowTargetNs?: number[]
  minimumActive: number
  peakActive: number
  belowTargetNs: number
  firstDipNs?: number
  meetsOverlap: boolean
}

const second = 1_000_000_000

// Preserve even a one-nanosecond miss. All supported durations fit exactly
// as integer nanoseconds in the browser.
export function elapsed(ns: number) {
  if (ns === 0) return '0 s'
  if (ns < 1000) return ns.toLocaleString() + ' ns'
  if (ns < 1e6) return (ns / 1000).toLocaleString() + ' μs'
  if (ns < second) return (ns / 1e6).toLocaleString(undefined, { maximumFractionDigits: 6 }) + ' ms'
  return label(ns)
}

const label = (ns: number) =>
  (ns / second).toLocaleString(undefined, { maximumFractionDigits: 9 }) + ' s'

// One bar covers a contiguous range of seconds. Coarsening retains even a
// one-nanosecond shortfall. No resampling or interpolation of worker counts.
export function groupSeconds(data: Data) {
  const { perSecondMinima: min, perSecondPeaks: max, perSecondBelowTargetNs: below } = data
  const { durationNs, target } = data.window
  if (
    !Number.isSafeInteger(durationNs) ||
    durationNs <= 0 ||
    durationNs > 86400 * second ||
    !Number.isSafeInteger(target) ||
    target < 1 ||
    !Array.isArray(min) ||
    !Array.isArray(max) ||
    !Array.isArray(below) ||
    min.length !== Math.ceil(durationNs / second) ||
    min.length !== max.length ||
    min.length !== below.length
  )
    return
  const step = Math.ceil(min.length / 60)
  let sum = 0
  const bars = []
  for (let start = 0; start < min.length; start += step) {
    let low = Infinity,
      high = 0,
      short = false
    const end = Math.min(start + step, min.length)
    for (let i = start; i < end; i++) {
      const length = Math.min(second, durationNs - i * second)
      if (
        !Number.isSafeInteger(min[i]) ||
        !Number.isSafeInteger(max[i]) ||
        min[i] < 0 ||
        max[i] < min[i] ||
        !Number.isSafeInteger(below[i]) ||
        below[i] < 0 ||
        below[i] > length ||
        min[i] < target !== below[i] > 0 ||
        max[i] < target !== (below[i] === length)
      )
        return
      low = Math.min(low, min[i])
      high = Math.max(high, max[i])
      short ||= below[i] > 0
      sum += below[i]
    }
    bars.push({ low, high, short, start, end })
  }
  if (
    Math.max(...bars.map((b) => b.high)) !== data.peakActive ||
    Math.min(...bars.map((b) => b.low)) !== data.minimumActive ||
    sum !== data.belowTargetNs
  )
    return
  const firstDip = below.findIndex((n) => n > 0)
  const first = data.firstDipNs
  if (data.meetsOverlap !== (sum === 0)) return
  if (firstDip < 0) {
    if (first !== undefined) return
  } else if (
    first === undefined ||
    !Number.isSafeInteger(first) ||
    first < 0 ||
    Math.floor(first / second) !== firstDip ||
    first + below[firstDip] > Math.min((firstDip + 1) * second, durationNs)
  )
    return
  const limits = data.shortfallLimits
  if (limits !== undefined) {
    const coverage = data.coverage
    const jobs = data.window.corpus?.jobs
    if (
      !limits ||
      !sum ||
      coverage?.complete !== true ||
      !jobs ||
      !Number.isSafeInteger(jobs) ||
      jobs < 1 ||
      coverage.assigned !== jobs ||
      coverage.finished?.jobs !== jobs
    )
      return
    const parts = [limits.tooFewJobsNs, limits.tooFewGrantsNs, limits.tooLittleProgressNs]
    if (
      parts.some((n) => !Number.isSafeInteger(n) || n < 0 || n > sum) ||
      parts.reduce((a, b) => a + b, 0) !== sum
    )
      return
  }
  return { bars, min, max, below, step, firstDip }
}

export function ActivityTimeline({
  data,
  series,
}: {
  data: Data
  series: NonNullable<ReturnType<typeof groupSeconds>>
}) {
  const [picked, select] = useState<number>()
  const { bars, min, max, below, step, firstDip } = series
  const { durationNs, target, plan } = data.window
  const planned = !!plan
  const last = min.length - 1
  const index = Math.min(
    last,
    picked ?? (planned && firstDip >= 0 ? firstDip : max.indexOf(data.peakActive)),
  )
  const ceiling = Math.max(1, data.peakActive, planned ? target : 0)
  const scale = (value: number) => (68 * value) / ceiling
  const end = Math.min(durationNs, (index + 1) * second)
  const cursor = (((index * second + end) / 2) * 360) / durationNs
  const next = planned ? below.findIndex((ns, i) => i > index && ns > 0) : -1
  const short = below[index]
  return (
    <details className="timingDetail" open>
      <summary>Second-by-second activity</summary>
      <div className="timingKey">
        <span>Minimum</span>
        <span>Peak</span>
        {planned && <span>Below target</span>}
      </div>
      <svg viewBox="0 0 360 86" preserveAspectRatio="none" aria-hidden="true">
        {bars.map(({ start, end, low, high, short }) => {
          const x = ((start * second) / durationNs) * 360
          const width = (360 * (Math.min(end * second, durationNs) - start * second)) / durationNs
          const gap = Math.min(width / 5, 2)
          return (
            <g key={start}>
              <rect
                x={x}
                y={0}
                width={width}
                height={86}
                fill={index >= start && index < end ? 'var(--tint)' : 'transparent'}
              />
              <rect
                x={x + gap / 2}
                y={75 - scale(high)}
                width={width - gap}
                height={scale(high)}
                fill="var(--timing-idle)"
              />
              <rect
                x={x + gap / 2}
                y={75 - scale(low)}
                width={width - gap}
                height={scale(low)}
                fill="var(--timing-active)"
              />
              {planned && short && (
                <rect
                  x={x + gap / 2}
                  y={80}
                  width={width - gap}
                  height={4}
                  fill="var(--timing-short)"
                />
              )}
            </g>
          )
        })}
        <path d="M0 75H360" stroke="#938f87" strokeWidth="0.7" />
        {planned && (
          <line
            x1={0}
            x2={360}
            y1={75 - scale(target)}
            y2={75 - scale(target)}
            stroke="var(--yellow)"
            strokeWidth="1.2"
            strokeDasharray="4 3"
          />
        )}
        <line x1={cursor} x2={cursor} y1={1} y2={78} stroke="var(--dark)" strokeWidth="1.4" />
      </svg>
      <div className="timingAxis">
        <span>0 s</span>
        <span>{step === 1 ? '1 s per bar' : 'Up to ' + step.toLocaleString() + ' s per bar'}</span>
        <span>{label(durationNs)}</span>
      </div>
      {last > 0 && (
        <div className="timingControls">
          <button
            type="button"
            aria-label="Previous second"
            disabled={index === 0}
            onClick={() => select(index - 1)}
          >
            <ChevronLeft size={15} />
          </button>
          <input
            type="range"
            min={0}
            max={last}
            step={1}
            value={index}
            aria-label="Inspect second"
            aria-valuetext={label(index * second) + ' to ' + label(end)}
            onChange={(e) => select(e.currentTarget.valueAsNumber)}
          />
          <button
            type="button"
            aria-label="Next second"
            disabled={index === last}
            onClick={() => select(index + 1)}
          >
            <ChevronRight size={15} />
          </button>
        </div>
      )}
      <div aria-live="polite" className="timingReadout">
        <strong>
          {label(index * second)} to {label(end)}
        </strong>
        <span>
          Minimum {min[index].toLocaleString()} · Peak {max[index].toLocaleString()}
        </span>
        {planned && (
          <span className={short > 0 ? 'short' : ''}>
            {short > 0 ? elapsed(short) + ' below target' : 'Target met for the full second'}
          </span>
        )}
      </div>
      {planned && firstDip >= 0 && index !== firstDip && (
        <button className="timeJump" type="button" onClick={() => select(firstDip)}>
          First shortfall
        </button>
      )}
      {planned && next >= 0 && (
        <button className="timeJump" type="button" onClick={() => select(next)}>
          Next second below target
        </button>
      )}
      {planned && data.shortfallLimits && (
        <section className="timingLimits" aria-label="Time below target across the planned window">
          <strong>What limited the count?</strong>
          <dl>
            <div>
              <dt>Too few jobs left</dt>
              <dd>{elapsed(data.shortfallLimits.tooFewJobsNs)}</dd>
            </div>
            <div>
              <dt>Enough jobs, too few active assignments</dt>
              <dd>{elapsed(data.shortfallLimits.tooFewGrantsNs)}</dd>
            </div>
            <div>
              <dt>Enough assignments, too little verified progress</dt>
              <dd>{elapsed(data.shortfallLimits.tooLittleProgressNs)}</dd>
            </div>
          </dl>
          <p>
            These times cover the full planned window. Only the final accepted assignment for each
            job counts. The records can’t tell us why progress stopped.
          </p>
        </section>
      )}
      <p>
        Bars show the lowest and highest counts over each interval.
        {planned && (
          <>
            {' '}
            The dashed line marks the target of {target.toLocaleString()}. A shortfall of any length
            marks the interval.
          </>
        )}{' '}
        {last > 0 && 'Select a second for its exact counts.'}
      </p>
    </details>
  )
}
