import { useState } from 'react'
import { Upload } from 'lucide-react'
import { api, errorText, viewFor } from './api'
import type { Overview } from './api'
import { Dialog, Notice } from './shared'

async function review(file: File, o: Overview) {
  if (!file.size || file.size > 4194304) throw new Error('Choose a nonempty snapshot up to 4 MiB.')
  const bytes = await file.arrayBuffer()
  let value
  try {
    value = JSON.parse(new TextDecoder('utf-8', { fatal: true }).decode(bytes))
  } catch {
    throw new Error('Choose a UTF-8 JSON snapshot.')
  }
  if (!value?.files || typeof value.files !== 'object' || Array.isArray(value.files))
    throw new Error('Expected a snapshot with a files object.')
  // A case variant could bind in the service's JSON decoder while being
  // invisible to this case-sensitive preview. Keep the summary unambiguous.
  const allowed = ['id', 'name', 'brief', 'files', 'base', 'measurements', 'checks']
  if (
    Object.keys(value).some((k) => !allowed.includes(k)) ||
    (value.checks &&
      Object.keys(value.checks).some((k) => !['path', 'function', 'cases'].includes(k)))
  )
    throw new Error('Use the exact field names from the JSON snapshot format.')
  const paths = Object.keys(value.files).sort()
  if (
    !paths.length ||
    paths.length > 500 ||
    paths.some((p) => !p || p.length > 200 || !/^[a-zA-Z0-9._@/+=-]+$/.test(p))
  )
    throw new Error('Check the file list and select 1 to 500 supported paths.')
  const digest = Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256', bytes)), (b) =>
    b.toString(16).padStart(2, '0'),
  ).join('')
  return {
    view: viewFor(o),
    bytes,
    paths,
    digest,
    key: crypto.randomUUID(),
    base:
      typeof value.base === 'string' && /^[a-f0-9]{40}$/.test(value.base) ? value.base : undefined,
    measurements: Array.isArray(value.measurements) ? value.measurements.length : 0,
    checks: Array.isArray(value.checks?.cases) ? value.checks.cases.length : 0,
  }
}

export function ImportSource({ o, refresh }: { o: Overview; refresh: () => void }) {
  const [file, select] = useState<Awaited<ReturnType<typeof review>>>()
  const [expected, compare] = useState('')
  const [busy, work] = useState(false)
  const [error, warn] = useState('')
  const [sending, send] = useState(false)
  const matches = !expected.trim() || file?.digest === expected.trim().toLowerCase()
  function clear() {
    select(undefined)
    warn('')
    compare('')
  }
  async function upload() {
    if (!file || !matches || sending || file.view !== viewFor(o)) return
    send(true)
    warn('')
    try {
      // Use exactly the buffer that the administrator reviewed. The server
      // remains the authority for duplicate fields, limits and data policy.
      await api('/v1/workspaces/' + o.workspace.id + '/snapshots', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'Idempotency-Key': file.key,
          'X-Isa-View': file.view,
        },
        body: file.bytes,
      })
      clear()
      refresh()
    } catch (e) {
      warn(errorText(e))
    } finally {
      send(false)
    }
  }
  return (
    <>
      <label className="fileButton">
        <Upload size={15} />
        Import JSON snapshot
        <input
          type="file"
          accept=".json"
          disabled={busy || sending}
          onChange={async (e) => {
            const selected = e.target.files?.[0]
            e.target.value = ''
            if (!selected) return
            clear()
            work(true)
            try {
              select(await review(selected, o))
            } catch (e) {
              warn(errorText(e))
            } finally {
              work(false)
            }
          }}
        />
      </label>
      <small>
        Preview an approved snapshot here before sharing it with the workspace. Exclude credentials
        and personal information.
      </small>
      {error && !file && <p role="alert">{error}</p>}
      {file && (
        <Dialog
          title="Review product source"
          close={() => {
            if (!sending) clear()
          }}
        >
          <p>Review locally before you share this snapshot.</p>
          <div className="kv sourcePreview">
            <span>Workspace</span>
            <strong>{o.workspace.name}</strong>
            <span>Customer</span>
            <code>{o.tenant}</code>
            {file.base && (
              <>
                <span>Git commit</span>
                <code>{file.base}</code>
              </>
            )}
            <span>Source</span>
            <span>
              {file.bytes.byteLength.toLocaleString()} bytes · {file.paths.length}{' '}
              {file.paths.length === 1 ? 'file' : 'files'}
            </span>
            <span>Measurements</span>
            <span>{file.measurements}</span>
            <span>Protected checks</span>
            <span>{file.checks}</span>
            <span>SHA-256</span>
            <code>{file.digest}</code>
          </div>
          <details className="sourceList" open={file.paths.length <= 5}>
            <summary>Selected files</summary>
            <div>
              {file.paths.map((p) => (
                <code key={p}>{p}</code>
              ))}
            </div>
          </details>
          <label>
            Expected SHA-256 (optional)
            <input
              placeholder="Paste the digest from the CLI receipt"
              autoComplete="off"
              spellCheck={false}
              value={expected}
              maxLength={96}
              onChange={(e) => compare(e.target.value)}
            />
          </label>
          {!matches ? (
            <p role="alert">Digest differs from the selected snapshot.</p>
          ) : (
            !!expected.trim() && <small role="status">Digest matches the selected snapshot.</small>
          )}
          <Notice>
            Workspace members and approved models may see files, the brief and aggregate results.
          </Notice>
          {error && <p role="alert">{error}</p>}
          <div className="row spread">
            <button type="button" className="outline" disabled={sending} onClick={clear}>
              Cancel
            </button>
            <button
              type="button"
              className="primary"
              disabled={!matches || sending || file.view !== viewFor(o)}
              onClick={upload}
            >
              {sending ? 'Importing…' : 'Import to workspace'}
            </button>
          </div>
        </Dialog>
      )}
    </>
  )
}
