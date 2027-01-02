import { useCallback, useEffect, useState } from 'react'
import { SquareTerminal, ShieldCheck } from 'lucide-react'
import { api, post, date, errorText, ApiError, NeedsRenewal } from './api'
import type { Overview } from './api'
import { Notice } from './shared'
import type {
  Terminal as Grant,
  TerminalRequest,
  TerminalTicket,
} from '../../sdk/typescript/src/generated'

export function terminalRequest(raw: string): TerminalRequest | undefined {
  const parts = raw.split('/')
  if (parts.length !== 8 || parts[0] !== 'terminal') return
  const [, tenant, space, user, scope, rawPort, state, challenge] = parts
  const port = Number(rawPort)
  const app = /^app:(workflows|full):([a-zA-Z0-9][a-zA-Z0-9_.-]{0,95})$/.exec(scope)
  if (
    ![tenant, space, user].every((v) => /^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,95}$/.test(v)) ||
    (!app && !['control', 'read'].includes(scope)) ||
    !Number.isInteger(port) ||
    String(port) !== rawPort ||
    port < 1024 ||
    port > 65535 ||
    state === challenge ||
    ![state, challenge].every((v) => /^[a-zA-Z0-9_-]{43}$/.test(v))
  )
    return
  return {
    tenant,
    space,
    user,
    control: scope === 'control',
    port,
    state,
    challenge,
    application: app?.[2],
    access: app?.[1],
  }
}
export function PairTerminal({ route, o }: { route: string; o: Overview }) {
  const req = terminalRequest(route)
  const [value, setValue] = useState('')
  const [busy, working] = useState(false)
  const [message, warn] = useState('')
  if (!req || req.user !== o.actor.id || req.tenant !== o.tenant || req.space !== o.workspace.id) {
    return (
      <main className="pairPage">
        <h2>
          {req?.application ? 'Check the application profile' : 'Check your terminal profile'}
        </h2>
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
      const r = await post<TerminalTicket>('/auth/terminal/approve', { ...req, match })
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
        <h1>{req.application ? 'Connect ' + req.application : 'Connect your terminal'}</h1>
      </div>
      <p>
        {req.application ? (
          'Only continue if you started this connection on this computer. The application name is self-reported.'
        ) : (
          <>
            Only continue if you ran <code>ensemble login</code> on this computer.
          </>
        )}{' '}
        Never enter a code sent by someone else.
      </p>
      <section className="card">
        <h3>
          {req.application
            ? req.access === 'full'
              ? 'Full delegated access'
              : 'Application workflows only'
            : req.control
              ? 'Read and control'
              : 'Read only'}
        </h3>
        <p>
          {o.actor.name} · {o.workspace.name}
        </p>
        {req.application ? (
          <p>
            {req.access === 'full'
              ? 'This app can act with your account permissions, including starting paid work, uploading data, approving publication and changing access. Only approve an app you trust with this account.'
              : 'This app can run, read and control its own workflows, including requesting tools and reserving your workspace budget. It cannot read other missions or change workspace settings.'}
          </p>
        ) : (
          <p>
            The terminal can read the missions, forum, records and downloads you can access,
            including restricted material.
            {(o.actor.role === 'admin' || o.actor.role === 'security') &&
              ' It can inspect reported posts and trace their use within your current permissions.'}
          </p>
        )}
        {req.control && (
          <p>
            It can also ask questions, post to the forum, pause or stop missions, and run or change
            local work.
          </p>
        )}
        <Notice>
          {!req.application && 'Approvals and starting paid work require the browser. '}This access
          lasts up to one hour. Signing out or renewing your browser identity ends it sooner.
        </Notice>
        <form
          onSubmit={(e) => {
            e.preventDefault()
            void approve()
          }}
        >
          <label>
            {req.application ? 'Code from ' + req.application : 'Code from your terminal'}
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
              {req.application ? 'Allow application access' : 'Allow terminal access'}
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
    <section className="card terminalGrants" aria-label="Your terminals and apps">
      <h3>
        <SquareTerminal size={16} />
        Your terminals and apps
      </h3>
      <p>
        Link the CLI from this computer with <code>ensemble login</code>. Use <code>--control</code>{' '}
        to request mission controls. For a registered app, start sign-in inside that app and review
        the access it requests here.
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
            <b>
              {v.application
                ? v.application + ' · ' + v.access
                : v.control
                  ? 'Read and control'
                  : 'Read only'}
            </b>{' '}
            · {v.active ? 'Connected' : 'Pending'}
            <br />
            <small>
              Approved {date(v.approved)} · Expires {date(v.expires)}
            </small>
          </div>
          <button className="plain" disabled={busy} onClick={() => void revoke(v.id)}>
            {v.application ? 'Revoke application' : 'Revoke terminal'}
          </button>
        </div>
      ))}
      {error && <p role="alert">{error}</p>}
    </section>
  )
}
