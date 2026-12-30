import { useState, useEffect } from 'react'
import { ArrowUpRight, ShieldCheck } from 'lucide-react'
import { api, post, errorText } from './api'
import type { Overview } from './api'
import { Dialog, Logo, Notice } from './shared'

type Session = {
  fresh: boolean
  tag: string
  principal: { tenant: string; space: string; user: string }
}
type Challenge = { location?: string; previous: string }

export function Renewal({ o, rotated }: { o: Overview; rotated: () => void }) {
  const [open, show] = useState(false)
  useEffect(() => {
    function request() {
      show(true)
    }
    window.addEventListener('isa:confirm', request)
    return () => window.removeEventListener('isa:confirm', request)
  }, [])
  return open ? <Review o={o} close={() => show(false)} rotated={rotated} /> : null
}

function Review({ o, rotated, close }: { o: Overview; rotated: () => void; close: () => void }) {
  const [challenge, track] = useState<Challenge>()
  const [error, warn] = useState('')
  const [busy, work] = useState(false)
  const [done, finish] = useState(false)
  async function begin() {
    work(true)
    warn('')
    try {
      const reply = await post<Challenge>('/auth/confirm')
      if (
        !reply.previous ||
        (!o.demo && (!reply.location || new URL(reply.location).protocol !== 'https:'))
      )
        throw new Error('Invalid sign-in destination.')
      track(reply)
    } catch (e) {
      warn(errorText(e))
    } finally {
      work(false)
    }
  }
  const { tenant, workspace, actor } = o
  useEffect(() => {
    if (!challenge || done) return
    const active = new AbortController()
    let checking = false
    async function check() {
      if (checking || !challenge || active.signal.aborted) return
      checking = true
      try {
        const s = await api<Session>('/auth/session', { signal: active.signal })
        if (active.signal.aborted || s.tag === challenge.previous) return
        if (
          !s.fresh ||
          s.principal.tenant !== tenant ||
          s.principal.space !== workspace.id ||
          s.principal.user !== actor.id
        ) {
          throw new Error('The active identity changed. Reopen the workspace.')
        }
        finish(true)
        warn('')
        rotated()
      } catch (e) {
        if (!active.signal.aborted) warn(errorText(e))
      } finally {
        checking = false
      }
    }
    void check()
    const poll = window.setInterval(check, 2000)
    window.addEventListener('focus', check)
    const ttl = window.setTimeout(() => {
      warn('The sign-in window expired. Start a new confirmation.')
      track(undefined)
    }, 300000)
    return () => {
      active.abort()
      window.clearInterval(poll)
      window.clearTimeout(ttl)
      window.removeEventListener('focus', check)
    }
  }, [challenge, done, tenant, workspace.id, actor.id, rotated])
  return (
    <Dialog title={done ? 'Identity confirmed' : 'Confirm your identity'} close={close}>
      <p>
        {actor.name} · {workspace.name}
      </p>
      {done ? (
        <>
          <Notice>
            Review the request and submit it again if you want to proceed. No action was replayed.
          </Notice>
          <div className="row end">
            <button className="primary" onClick={close}>
              Return to review
            </button>
          </div>
        </>
      ) : (
        <>
          <Notice>
            Approvals and sensitive changes require a recent sign-in. Your original request stays
            open for review.
          </Notice>
          {error && <p role="alert">{error}</p>}
          {challenge?.location ? (
            <>
              <p>Sign in as the same person in the new tab. Come back here when you’re done.</p>
              <a
                className="renewLink"
                href={challenge.location}
                target="_blank"
                rel="noopener noreferrer"
              >
                Continue to sign in <ArrowUpRight size={16} />
              </a>
              <p>
                <small>Waiting for confirmation · {new URL(challenge.location).hostname}</small>
              </p>
            </>
          ) : challenge ? (
            <p role="status">Checking your new session…</p>
          ) : (
            <div className="row end">
              <button type="button" onClick={close}>
                Cancel
              </button>
              <button type="button" className="primary" onClick={begin} disabled={busy}>
                <ShieldCheck size={16} />
                {o.demo ? 'Confirm demo identity' : 'Prepare sign-in'}
              </button>
            </div>
          )}
        </>
      )}
    </Dialog>
  )
}

export function ConfirmedTab() {
  const [checked, show] = useState<Session>()
  const [error, warn] = useState('')
  useEffect(() => {
    api<Session>('/auth/session')
      .then(show)
      .catch((e) => warn(errorText(e)))
  }, [])
  return (
    <div className="signin">
      <header>
        <Logo />
      </header>
      <main>
        <div className="signinCard">
          <h1>
            {error || (checked && !checked.fresh)
              ? 'Sign-in required'
              : checked
                ? 'Identity confirmed'
                : 'Checking your session…'}
          </h1>
          {checked?.fresh && (
            <p>
              Return to the original tab to review and submit your request. You can close this tab.
            </p>
          )}
          {error && <p role="alert">{error}</p>}
          <a className="link" href="/">
            Open workspace
          </a>
        </div>
      </main>
    </div>
  )
}
