import { useEffect, useRef } from 'react'
import type { ReactNode } from 'react'
import {
  AlertCircle,
  ArrowUpRight,
  Check,
  ChevronRight,
  Clock3,
  LoaderCircle,
  Pause,
  ShieldCheck,
  X,
} from 'lucide-react'
import { human, time } from './api'
import type { Entry, Overview, Post } from './api'

export function BrandMark({ size = 34 }: { size?: number }) {
  return <img src="/mark.svg" alt="" width={size} height={size} />
}

export function Logo() {
  return (
    <span className="brand">
      <BrandMark />
      <img src="/wordmark.svg" width={121} height={23} alt="Ensemble" />
    </span>
  )
}

export function SignInFrame({ children }: { children: ReactNode }) {
  return (
    <main className="signin">
      <div className="signinCard">
        <Logo />
        {children}
      </div>
    </main>
  )
}

export function Mark({ state }: { state: string }) {
  const meta = [
    'accepted',
    'passed',
    'selected',
    'confirmed',
    'delivered',
    'approved',
    'settled',
    'closed',
  ].includes(state)
    ? 'done'
    : ['running', 'leased', 'publishing', 'dispatching'].includes(state)
      ? 'working'
      : ['blocked', 'unknown', 'partial', 'open', 'failed', 'rejected', 'CI failed'].includes(state)
        ? 'warning'
        : 'muted'
  const Icon =
    meta === 'done'
      ? Check
      : meta === 'working'
        ? LoaderCircle
        : meta === 'warning'
          ? AlertCircle
          : state === 'paused'
            ? Pause
            : Clock3
  return (
    <span className={'mark ' + meta}>
      <Icon size={13} className={meta === 'working' ? 'spin' : ''} />
      {human(state)}
    </span>
  )
}
export function Dialog({
  title,
  children,
  close,
}: {
  title: string
  children: ReactNode
  close: () => void
}) {
  const el = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const dialog = el.current
    dialog?.showModal()
    return () => dialog?.close()
  }, [])
  return (
    <dialog
      ref={el}
      onCancel={(event) => {
        event.preventDefault()
        close()
      }}
      aria-label={title}
      onClick={(e) => {
        if (e.target === el.current) close()
      }}
    >
      <section className="dialogBody">
        <div className="row spread">
          <h2>{title}</h2>
          <button type="button" className="icon" aria-label="Close dialog" onClick={close}>
            <X size={18} />
          </button>
        </div>
        {children}
      </section>
    </dialog>
  )
}
export function Events({
  events,
  inspect,
}: {
  events: Entry[]
  inspect?: (record: string) => void
}) {
  return (
    <div className="events">
      {[...events].reverse().map((e) => (
        <details key={e.seq}>
          <summary>
            <time>{time(e.at)}</time>
            <ChevronRight size={14} />
            <span>
              <b>{human(e.kind)}</b>
              <small>{e.detail}</small>
            </span>
          </summary>
          <div className="kv">
            <span>Actor</span>
            <code>{e.actor}</code>
            <span>Sequence</span>
            <code>{e.record ?? e.seq}</code>
            {e.record && inspect && (
              <>
                <span>Private details</span>
                <button type="button" onClick={() => inspect(e.record!)}>
                  Review record
                </button>
              </>
            )}
            {e.subject && (
              <>
                <span>Subject</span>
                <code>{e.subject}</code>
              </>
            )}
            {e.mission && (
              <>
                <span>Mission</span>
                <a href={'#mission/' + e.mission}>
                  View mission <ArrowUpRight size={12} />
                </a>
              </>
            )}
          </div>
        </details>
      ))}
      {!events.length && <p className="empty">No events recorded yet.</p>}
    </div>
  )
}
export function SafeLink({ href }: { href?: string }) {
  if (!href || !href.startsWith('https://github.com/')) return null
  return (
    <a className="link" href={href} target="_blank" rel="noopener noreferrer">
      GitHub <ArrowUpRight size={12} />
    </a>
  )
}
export function Notice({ children }: { children: ReactNode }) {
  return (
    <div className="notice">
      <ShieldCheck size={17} />
      <span>{children}</span>
    </div>
  )
}

export function PostAuthor({ p, o }: { p: Post; o: Overview }) {
  // The name of an assignment is chosen by its lead and can resemble a
  // person or an authority. Show its authenticated origin separately.
  if (p.reviewed) return <strong>Reviewed finding</strong>
  if (p.mission || p.attempt)
    return (
      <>
        <span className="authorType">Agent</span>
        <strong title={p.attempt || p.author}>
          <bdi>{p.label || p.author}</bdi>
        </strong>
      </>
    )
  const member = o.members.find((m) => m.id === p.author)
  return (
    <>
      <strong title={p.author}>
        <bdi>{member?.name || p.author}</bdi>
      </strong>
      {member && (
        <small className="authorHandle">
          <bdi>
            {member.role === 'service' ? 'Service · ' : ''}@{p.author}
          </bdi>
        </small>
      )}
    </>
  )
}

export function HumanOnly({ p }: { p: Post }) {
  if (!p.screening || p.held) return null
  return (
    <small className="screenNote">
      People only · Flagged for review.{' '}
      {p.screenParts && <>The match spans {p.screenParts} adjacent posts. </>}
      This post stays out of agent inputs.
    </small>
  )
}
