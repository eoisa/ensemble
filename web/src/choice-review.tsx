import type { Choice } from './survey'
import './choice.css'

const decisions = {
  selected: 'Selected',
  lower_priority: 'Smaller opportunity',
  no_recorded_gap: 'No recorded gap',
  already_passing: 'All checks passed',
}

export function ChoiceReview({ choice }: { choice: Choice }) {
  return (
    <section className="choiceReview" aria-label="Portfolio comparison">
      <header>
        <small>Local comparison · {choice.areas.length} areas</small>
        <h3 dir="auto">{choice.label}</h3>
      </header>
      <div className="choiceTable">
        <div aria-hidden="true">
          <span>Area</span>
          <span>Not completed</span>
          <span>Tests passed</span>
        </div>
        {choice.areas.map((a) => (
          <div key={a.group} className={a.decision === 'selected' ? 'chosen' : ''}>
            <span>
              <bdi>{a.group}</bdi>
              <small>{decisions[a.decision]}</small>
            </span>
            <span>
              {a.nonCompletions.toLocaleString()} of {a.trials.toLocaleString()}
            </span>
            <span>
              {a.passed} of {a.checks.count}
            </span>
          </div>
        ))}
      </div>
      <p>
        <bdi>{choice.selected}</bdi> has the most non-completions among areas with a reproduced
        failure. Ties favor a lower completion rate, then group name. The counts alone cannot
        explain why people stopped.
      </p>
      <details>
        <summary>Selected brief and checker</summary>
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
