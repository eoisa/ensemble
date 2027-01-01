import { useCallback, useEffect, useState } from 'react'
import { SquareTerminal, ShieldCheck } from 'lucide-react'
import { api, post, date, errorText, ApiError, NeedsRenewal } from './api'
import type { Overview } from './api'
import { Notice } from './shared'

export function terminalRequest(raw: string) {
  const parts = raw.split('/')
  if (parts.length !== 8 || parts[0] !== 'terminal') return
  const [, tenant, space, user, scope, rawPort, state, challenge] = parts
  const port = Number(rawPort)
  if (
    ![tenant, space, user].every((v) => /^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,95}$/.test(v)) ||
    !['control', 'read'].includes(scope) ||
    !Number.isInteger(port) ||
    String(port) !== rawPort ||
    port < 1024 ||
    port > 65535 ||
    state === challenge ||
    ![state, challenge].every((v) => /^[a-zA-Z0-9_-]{43}$/.test(v))
  )
    return
  return { tenant, space, user, control: scope === 'control', port, state, challenge }
}
export function PairTerminal({ route, o }: { route: string; o: Overview }) {
  const req = terminalRequest(route)
  const [value, setValue] = useState('')
  const [busy, working] = useState(false)
  const [message, warn] = useState('')
  if (!req || req.user !== o.actor.id || req.tenant !== o.tenant || req.space !== o.workspace.id) {
    return (
      <main className="pairPage">
        <h2>Check your terminal profile</h2>
        <p>
          Start a new sign-in from this computer. Your profile and workspace must match this
          browser.
        </p>
        <a href="#workspace">See workspace details</a>
      </main>
    )
  }
  const match = value.trim().toUpperCase()
  const valid = /^[0-9A-F]{8}$/.test(match)
  async function approve() {
    if (!valid || busy || !req) return
    working(true)
    warn('')
    try {
      const r = await post<{ code: string }>('/auth/terminal/approve', { ...req, match })
      if (!/^[a-zA-Z0-9_-]{43}$/.test(r.code)) throw new Error('Invalid terminal response.')
      // No general return URL. Only this fixed loopback IP, path and validated
      // ephemeral port receive the short-lived code. Redemption requires PKCE.
      const to = new URL('http://127.0.0.1:' + req.port + '/ensemble/return')
      to.searchParams.set('state', req.state)
      to.searchParams.set('code', r.code)
      location.replace(to.href)
    } catch (error) {
      if (error instanceof NeedsRenewal)
        warn('Confirm your identity, then review and submit again.')
      else if (error instanceof ApiError && error.status === 403)
        warn('Check that the code and account match your terminal.')
      else warn(errorText(error))
      working(false)
    }
  }
  return (
    <main className="pairPage">
      <div className="row">
        <SquareTerminal size={20} />
        <h1>Connect your terminal</h1>
      </div>
      <p>
        Only continue if you ran <code>ensemble login</code> on this computer. Never enter a code sent by
        someone else.
      </p>
      <section className="card">
        <h3>{req.control ? 'Read and control' : 'Read only'}</h3>
        <p>
          {o.actor.name} · {o.workspace.name}
        </p>
        <p>
          The terminal can read the missions, forum, records and downloads you can access, including
          restricted material.
          {(o.actor.role === 'admin' || o.actor.role === 'security') &&
            ' It can inspect reported posts and trace their use within your current permissions.'}
        </p>
        {req.control && (
          <p>
            It can also ask questions, post to the forum, pause or stop missions, and run or change
            local work.
          </p>
        )}
        <Notice>
          Approvals and starting paid work require the browser. This access lasts up to one hour.
          Signing out or renewing your browser identity ends it sooner.
        </Notice>
        <form
          onSubmit={(e) => {
            e.preventDefault()
            void approve()
          }}
        >
          <label>
            Code from your terminal
            <input
              required
              value={value}
              onChange={(e) => setValue(e.target.value.toUpperCase())}
              placeholder="8 characters"
              maxLength={8}
              autoComplete="off"
              autoCapitalize="characters"
              spellCheck={false}
            />
          </label>
          {message && <p role="alert">{message}</p>}
          <div className="row">
            <button className="primary" type="submit" disabled={!valid || busy}>
              <ShieldCheck size={16} />
              Allow terminal access
            </button>
            <a className="link" href="#workspace">
              Cancel
            </a>
          </div>
        </form>
      </section>
      <small>Return address on this computer · 127.0.0.1:{req.port}</small>
    </main>
  )
}

type Grant = { id: string; active: boolean; approved: string; expires: string; control: boolean }
export function Terminals({ o }: { o: Overview }) {
  const [rows, show] = useState<Grant[]>([])
  const [error, warn] = useState('')
  const [busy, setBusy] = useState(false)
  const load = useCallback(async (signal?: AbortSignal) => {
    try {
      const records = await api<Grant[]>('/v1/terminals', { signal })
      if (!signal?.aborted) {
        show(records)
        warn('')
      }
    } catch (e) {
      if (!signal?.aborted) warn(errorText(e))
    }
  }, [])
  useEffect(() => {
    const controller = new AbortController()
    const reload = () => void load(controller.signal)
    reload()
    const interval = window.setInterval(reload, 15000)
    window.addEventListener('focus', reload)
    return () => {
      controller.abort()
      window.clearInterval(interval)
      window.removeEventListener('focus', reload)
    }
  }, [load, o.actor.id])
  async function revoke(id: string) {
    setBusy(true)
    warn('')
    try {
      await post('/v1/terminals/' + id + '/revoke')
      await load()
    } catch (e) {
      warn(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className="card terminalGrants" aria-label="Your terminals">
      <h3>
        <SquareTerminal size={16} />
        Your terminals
      </h3>
      <p>
        Link the CLI from this computer with <code>ensemble login</code>. Use <code>--control</code> to
        request mission controls.
      </p>
      <details>
        <summary>Connection settings</summary>
        <pre>
          {[
            "export ENSEMBLE_ORIGIN='" + location.origin.replaceAll("'", "'\\''") + "'",
            'export ENSEMBLE_SPACE=' + o.workspace.id,
            'export ENSEMBLE_PROFILE=' + o.tenant + '/' + o.actor.id,
            'ensemble login',
          ].join('\n')}
        </pre>
      </details>
      {rows.map((v) => (
        <div key={v.id} className="memberLine">
          <div>
            <b>{v.control ? 'Read and control' : 'Read only'}</b> ·{' '}
            {v.active ? 'Connected' : 'Pending'}
            <br />
            <small>
              Approved {date(v.approved)} · Expires {date(v.expires)}
            </small>
          </div>
          <button className="plain" disabled={busy} onClick={() => void revoke(v.id)}>
            Revoke terminal
          </button>
        </div>
      ))}
      {error && <p role="alert">{error}</p>}
    </section>
  )
}
