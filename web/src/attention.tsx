import { useEffect, useState } from 'react'
import {
  ArrowUpRight,
  ChevronLeft,
  ChevronRight,
  CircleCheck,
  CirclePause,
  FileClock,
  GitPullRequest,
  OctagonAlert,
  ReceiptText,
} from 'lucide-react'
import { api, ApiError, date, errorText, human, money } from './api'
import type { Overview } from './api'

type Entry = {
  mission: string
  revision: number
  goal: string
  state: string
  kind: 'receipt' | 'approval' | 'blocked' | 'paused'
  opened: string
  due?: string
  charges: number
  reserved: number
  writes: number
  withheld: boolean
}
type Page = { items: Entry[]; next?: string; now: string }

function reasons(r: Entry) {
  const result: string[] = []
  if (r.charges)
    result.push(
      r.charges +
        (r.charges === 1 ? ' unsettled charge' : ' unsettled charges') +
        ' · ' +
        money(r.reserved) +
        ' held',
    )
  if (r.writes)
    result.push(
      r.writes + (r.writes === 1 ? ' unconfirmed GitHub step' : ' unconfirmed GitHub steps'),
    )
  if (r.due) result.push('Limit review · final request expires ' + date(r.due))
  if (r.state === 'partial') result.push('Publication incomplete')
  if (r.state === 'blocked') result.push('Lead needs a decision')
  if (r.state === 'failed') result.push('Mission failed')
  if (r.kind === 'paused') result.push('Review before resuming')
  return result
}
function ReviewItem({ r }: { r: Entry }) {
  const Icon = r.charges
    ? ReceiptText
    : r.writes || r.state === 'partial'
      ? GitPullRequest
      : r.kind === 'approval'
        ? FileClock
        : r.kind === 'paused'
          ? CirclePause
          : OctagonAlert
  return (
    <a className={'reviewItem ' + r.kind} href={'#mission/' + r.mission}>
      <Icon size={18} />
      <div>
        <strong>{r.withheld ? 'Withheld mission' : r.goal}</strong>
        {reasons(r).map((text) => (
          <p key={text}>{text}</p>
        ))}
        <small>
          {human(r.state)} · Rev {r.revision} · Started {date(r.opened)} · {r.mission.slice(-7)}
        </small>
      </div>
      <ArrowUpRight size={16} aria-hidden />
    </a>
  )
}

export function ReviewQueue({ o }: { o: Overview }) {
  const [paused, choose] = useState(false)
  const [trail, move] = useState<string[]>([])
  const [notice, explain] = useState('')
  const [retry, refresh] = useState(0)
  const [loaded, show] = useState<{ key: string; page?: Page; error?: string }>()
  const after = trail.at(-1) || ''
  const key = (paused ? 'paused' : 'required') + '&after=' + encodeURIComponent(after)
  useEffect(() => {
    const req = new AbortController()
    let timer: ReturnType<typeof setTimeout> | undefined
    api<Page>('/v1/attention?kind=' + key, { signal: req.signal })
      .then((page) => {
        if (req.signal.aborted) return
        show({ key, page })
        const due = Math.min(...page.items.map((r) => (r.due ? Date.parse(r.due) : Infinity)))
        if (Number.isFinite(due))
          timer = setTimeout(
            () => refresh((n) => n + 1),
            Math.max(500, due - Date.parse(page.now) + 50),
          )
      })
      .catch((e) => {
        if (req.signal.aborted) return
        if (e instanceof ApiError && e.status === 404 && after) {
          move([])
          explain('An earlier item changed. Showing the first page again.')
        } else show({ key, error: errorText(e) })
      })
    return () => {
      req.abort()
      clearTimeout(timer)
    }
  }, [o.now, key, after, retry])
  const state = loaded?.key === key ? loaded : undefined
  const page = state?.page
  function switchView(value: boolean) {
    choose(value)
    move([])
    explain('')
  }
  const Empty = paused ? CirclePause : CircleCheck
  return (
    <main className="page narrow reviewQueue">
      <div className="pageTitle">
        <h1>Review queue</h1>
        <p>Decisions and unfinished work across all your missions in {o.workspace.name}.</p>
      </div>
      <div className="reviewViews" role="group" aria-label="Queue view">
        <button className="plain" aria-pressed={!paused} onClick={() => switchView(false)}>
          Needs attention
        </button>
        <button className="plain" aria-pressed={paused} onClick={() => switchView(true)}>
          Paused
        </button>
      </div>
      {notice && <p role="status">{notice}</p>}
      {state?.error ? (
        <div role="alert">
          {state.error} <button onClick={() => refresh((n) => n + 1)}>Retry</button>
        </div>
      ) : !page ? (
        <p role="status">Checking missions…</p>
      ) : (
        <>
          {!page.items.length ? (
            <div className="reviewEmpty" role="status">
              <Empty size={26} />
              <h2>{paused ? 'No other paused missions' : 'Nothing needs your attention'}</h2>
              <p>
                {paused
                  ? 'Pauses with unsettled calls or pending decisions appear under Needs attention.'
                  : 'Unsettled calls, limit requests and blocked missions will appear here.'}
              </p>
            </div>
          ) : (
            <section aria-label={paused ? 'Paused missions' : 'Missions for review'}>
              {page.items.map((r) => (
                <ReviewItem r={r} key={r.mission} />
              ))}
            </section>
          )}
          {(after || page.next) && (
            <div className="row spread reviewPages">
              <button disabled={!after} onClick={() => move(trail.slice(0, -1))}>
                <ChevronLeft size={14} />
                Previous
              </button>
              <span>Page {trail.length + 1}</span>
              <button
                disabled={!page.next}
                onClick={() => {
                  if (page.next) move([...trail, page.next])
                }}
              >
                Next
                <ChevronRight size={14} />
              </button>
            </div>
          )}
        </>
      )}
    </main>
  )
}
