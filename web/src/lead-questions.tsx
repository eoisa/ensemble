import {
  ArrowUpLeft,
  BadgeDollarSign,
  ChartNoAxesColumn,
  Clock3,
  FileCheck2,
  GitPullRequest,
  ListChecks,
  Repeat2,
  ScanSearch,
  ShieldCheck,
  UserRoundCheck,
  UsersRound,
  type LucideIcon,
} from 'lucide-react'
import { finished, type Mission } from './api'
import { Dialog } from './shared'
import './lead-questions.css'

// Use the same questions as the record lookup. No product text, forum posts,
// private thread names or responses from earlier turns become suggestions.
function choices(m: Mission) {
  const items: [LucideIcon, string][] = []
  if (!finished(m)) {
    items.push([Clock3, 'How much work is left?'])
    if (m.blocker || m.state === 'blocked' || m.waitForOwner)
      items.push([UserRoundCheck, 'What do you need from me?'])
  }
  if (m.corpus) {
    if (m.measurement) items.push([ListChecks, 'Did we meet the target in the planned window?'])
    items.push([ChartNoAxesColumn, 'How many workers were active at once?'])
    if (!finished(m)) items.push([FileCheck2, 'How many cases are in progress?'])
    else items.push([FileCheck2, 'Which jobs failed?'])
  } else if (!m.evaluationChoice) {
    if (m.deliverable === 'change')
      items.push([FileCheck2, 'What changed and which checks passed?'])
    items.push([ScanSearch, 'What did you assume and why?'])
    if (m.deliverable === 'change' && m.helpers?.length)
      items.push([Repeat2, 'Are builders repeating themselves?'])
    if (m.publish)
      items.push([GitPullRequest, 'Which CI checks failed? Has the issue been updated?'])
  }
  if (!finished(m)) {
    items.push([ShieldCheck, 'What decisions need my approval?'])
    items.push([UsersRound, 'Can we afford more workers? What limits capacity?'])
  }
  items.push([BadgeDollarSign, 'How much have we spent and reserved?'])
  return items
}

export function LeadQuestions({
  mission,
  choose,
  close,
}: {
  mission: Mission
  choose: (q: string) => void
  close: () => void
}) {
  return (
    <Dialog title="Suggested questions" close={close}>
      <p className="questionIntro">
        Choose a draft to edit. When you send it, the question and answer appear in the workspace
        conversation. Answers come from mission records.
      </p>
      <div className="questionChoices">
        {choices(mission).map(([Icon, q]) => (
          <button key={q} type="button" className="plain" onClick={() => choose(q)}>
            <Icon size={16} aria-hidden="true" />
            <span>{q}</span>
            <ArrowUpLeft size={14} aria-hidden="true" />
          </button>
        ))}
      </div>
    </Dialog>
  )
}
