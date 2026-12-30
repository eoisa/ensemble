import { useEffect, useRef } from 'react'
import { ChevronDown } from 'lucide-react'
import type { Choice } from './survey'
import './choice.css'

const decisions = {
  selected: 'Selected',
  lower_priority: 'Smaller opportunity',
  no_recorded_gap: 'No recorded gap',
  already_passing: 'All checks passed',
}

export function ChoiceReview({ choice, remove }: { choice: Choice; remove?: () => void }) {
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => {
    heading.current?.focus({ preventScroll: true })
    heading.current?.scrollIntoView({ block: 'start' })
  }, [])
  return (
    <section className="choiceReview" aria-label="Portfolio comparison">
      <header>
        <div className="row spread">
          <small>Local comparison · {choice.areas.length} areas</small>
          {remove && (
            <button type="button" className="choiceRemove" onClick={remove}>
              Remove survey
            </button>
          )}
        </div>
        <h3 ref={heading} tabIndex={-1} dir="auto">
          {choice.label}
        </h3>
      </header>
      <div className="choiceTable">
        <table aria-label="Candidate areas">
          <thead>
            <tr>
              <th scope="col">Area</th>
              <th scope="col">Not completed</th>
              <th scope="col">Tests passed</th>
            </tr>
          </thead>
          <tbody>
            {choice.areas.map((a) => (
              <tr key={a.group} className={a.decision === 'selected' ? 'chosen' : ''}>
                <th scope="row">
                  <bdi>{a.group}</bdi>
                  <small>{decisions[a.decision]}</small>
                </th>
                <td>
                  {a.nonCompletions.toLocaleString()} of {a.trials.toLocaleString()}
                </td>
                <td>
                  {a.passed} of {a.checks.count}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p>
        <bdi>{choice.selected}</bdi> has the most non-completions among areas with a reproduced
        failure. Ties favor a lower completion rate, then group name. The counts alone cannot
        explain why people stopped.
      </p>
      <details>
        <summary>
          Selected brief and checker <ChevronDown size={16} aria-hidden="true" />
        </summary>
        <p dir="auto">{choice.brief}</p>
        <code>{choice.checker}</code>
      </details>
      <small>
        The comparison stays in this tab. The browser checked the file hashes and ranking from your
        survey. It cannot verify who prepared the counts or ran the tests.
      </small>
    </section>
  )
}
