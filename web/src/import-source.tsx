import { useState } from 'react'
import { Upload } from 'lucide-react'
import { api, errorText, viewFor } from './api'
import type { Overview, Receipt } from './api'
import { asBase64, inspectSurvey, sha256 } from './survey'
import type { Choice } from './survey'
import { ChoiceReview } from './choice-review'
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
      Object.keys(value.checks).some(
        (k) =>
          !['path', 'function', 'cases', 'helpers', 'pairStatements', 'objectFields'].includes(k),
      ))
  )
    throw new Error('Use the exact field names from the JSON snapshot format.')
  const paths = Object.keys(value.files).sort()
  if (
    !paths.length ||
    paths.length > 500 ||
    paths.some((p) => !p || p.length > 200 || !/^[a-zA-Z0-9._@/+=-]+$/.test(p))
  )
    throw new Error('Check the file list and select 1 to 500 supported paths.')
  const targets = new Map<string, string>()
  if (value.checks) {
    const fields = value.checks.objectFields
    if (
      fields !== undefined &&
      (!Array.isArray(fields) ||
        fields.length < 1 ||
        fields.length > 8 ||
        fields.some(
          (s: unknown) =>
            typeof s !== 'string' ||
            !/^[A-Za-z_$][0-9A-Za-z_$]{0,63}$/.test(s) ||
            ['constructor', 'prototype', '__proto__'].includes(s),
        ) ||
        new Set(fields).size !== fields.length ||
        !Array.isArray(value.checks.cases) ||
        value.checks.cases.some(
          (row: { args?: unknown } | null) =>
            !Array.isArray(row?.args) || row.args.length !== fields.length,
        ))
    )
      throw new Error('Use 1 to 8 distinct object fields and one value per field in every example.')
    const helpers = value.checks.helpers === undefined ? [] : value.checks.helpers
    if (!Array.isArray(helpers) || helpers.length > 3)
      throw new Error('Use up to three helper functions.')
    if (
      (value.checks.pairStatements !== undefined &&
        typeof value.checks.pairStatements !== 'boolean') ||
      (value.checks.pairStatements && helpers.length)
    )
      throw new Error('Combining two statements requires a single target without helpers.')
    const used = new Set<string>()
    const names = new Set<string>()
    for (const [index, target] of [value.checks, ...helpers].entries()) {
      if (
        !target ||
        typeof target.path !== 'string' ||
        !paths.includes(target.path) ||
        !target.path.endsWith('.js') ||
        typeof target.function !== 'string' ||
        !/^[A-Za-z_$][0-9A-Za-z_$]{0,63}$/.test(target.function) ||
        (index !== 0 && Object.keys(target).some((k) => !['path', 'function'].includes(k))) ||
        used.has(target.path.toLowerCase()) ||
        names.has(target.function)
      )
        throw new Error('Each check target needs its own JavaScript path and function name.')
      names.add(target.function)
      used.add(target.path.toLowerCase())
      targets.set(target.path, target.function)
    }
  }
  const digest = await sha256(bytes)
  return {
    view: viewFor(o),
    binding: o.demo && o.device ? o.deviceBinding : undefined,
    bytes,
    paths,
    targets,
    digest,
    key: crypto.randomUUID(),
    base:
      typeof value.base === 'string' && /^[a-f0-9]{40}$/.test(value.base) ? value.base : undefined,
    measurements: Array.isArray(value.measurements) ? value.measurements.length : 0,
    objectFields: (value.checks?.objectFields ?? []) as string[],
    pairStatements: value.checks?.pairStatements === true,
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
  const [comparison, choose] = useState<Choice>()
  const [reviewError, setReviewError] = useState('')
  const [reading, read] = useState(false)
  const [goal, describe] = useState('Make onboarding better.')
  const [locked, lock] = useState(false)
  const allowChoice = !!(
    file &&
    file.base &&
    file.checks &&
    file.bytes.byteLength <= 3_140_000 &&
    o.demo &&
    file.binding
  )
  function discardSurvey() {
    choose(undefined)
    setReviewError('')
    describe('Make onboarding better.')
    warn('')
    lock(false)
  }
  async function attach(f: File) {
    if (!file?.binding || !allowChoice || reading || sending) return
    discardSurvey()
    read(true)
    try {
      choose(await inspectSurvey(f, file, file.binding))
    } catch (e) {
      setReviewError(
        e instanceof Error && e.message.startsWith('Review stopped.')
          ? e.message
          : 'Choose the survey JSON from the portfolio command. This file could not be matched.',
      )
    } finally {
      read(false)
    }
  }
  async function start() {
    if (
      !comparison ||
      !file?.binding ||
      !matches ||
      sending ||
      reading ||
      file.view !== viewFor(o) ||
      !goal.trim() ||
      file.binding !== o.deviceBinding
    )
      return
    send(true)
    lock(true)
    warn('')
    try {
      const target = goal.trim()
      const key =
        'console-' + (await sha256(JSON.stringify([file.view, file.binding, file.digest, target])))
      const result = await api<Receipt>('/v1/workspaces/' + o.workspace.id + '/local-solves', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'Idempotency-Key': key,
          'X-Ensemble-View': file.view,
          'X-Ensemble-Device': file.binding,
        },
        body: JSON.stringify({
          goal: target,
          binding: file.binding,
          sha256: file.digest,
          source: asBase64(file.bytes),
        }),
      })
      if (!/^mission_[a-z0-9_]{1,80}$/.test(result?.id))
        throw new Error('No mission receipt received.')
      clear()
      location.hash = 'mission/' + result.id
      refresh()
    } catch (e) {
      warn(errorText(e) + ' Retry here with the same goal to recover the original receipt.')
    } finally {
      send(false)
    }
  }
  function clear() {
    discardSurvey()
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
          'X-Ensemble-View': file.view,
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
            if (!sending && !reading) clear()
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
            {file.objectFields.length > 0 && (
              <>
                <span>Function input</span>
                <span>
                  One object with {file.objectFields.length}{' '}
                  {file.objectFields.length === 1 ? 'field' : 'fields'} in order
                  <code>{file.objectFields.join(', ')}</code>
                </span>
              </>
            )}
            {file.pairStatements && (
              <>
                <span>Edit scope</span>
                <span>
                  The lead can combine two separately checked statements in one file. The result
                  must pass a new check.
                </span>
              </>
            )}
            <span>SHA-256</span>
            <code>{file.digest}</code>
          </div>
          <details className="sourceList" open={file.paths.length <= 5}>
            <summary>Selected files</summary>
            <div>
              {file.paths.map((p) => (
                <code key={p}>
                  {p}
                  {file.targets.has(p) && <strong> · {file.targets.get(p)}()</strong>}
                </code>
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
          {allowChoice && !comparison && (
            <div className="attachSurvey">
              <label className="fileButton">
                <Upload size={15} />
                {reading ? 'Checking…' : 'Add portfolio survey'}
                <input
                  type="file"
                  accept=".json"
                  disabled={sending || reading}
                  onChange={(e) => {
                    const f = e.target.files?.[0]
                    e.target.value = ''
                    if (f) void attach(f)
                  }}
                />
              </label>
              <small>
                Optional. Compare the original options locally and start a Qwen team with this
                source.
              </small>
            </div>
          )}
          {reviewError && (
            <>
              <p role="alert">{reviewError}</p>
              <button type="button" className="outline" onClick={discardSurvey}>
                Remove survey
              </button>
            </>
          )}
          {comparison ? (
            <>
              <ChoiceReview choice={comparison} remove={locked ? undefined : discardSurvey} />
              <label>
                Goal for the team
                <textarea
                  aria-label="Goal for the team"
                  maxLength={4000}
                  value={goal}
                  onChange={(e) => describe(e.target.value)}
                  disabled={sending || locked}
                />
              </label>
              <Notice>
                The workspace will see your goal, selected source and team thread. Qwen3 4B runs on
                this computer with up to 96 calls. The team can propose a change and test it
                locally. No other threads or external writes.
              </Notice>
              <small>
                Repeating this selection and goal with the same account and checker opens the
                original mission.
              </small>
              {file.binding !== o.deviceBinding && (
                <p role="alert">Checker changed. Reopen this review with the current profile.</p>
              )}
            </>
          ) : (
            <Notice>
              Workspace members and approved models may see files, the brief and aggregate results.
            </Notice>
          )}
          {error && <p role="alert">{error}</p>}
          <div className="row spread sourceActions">
            <button type="button" className="outline" disabled={sending || reading} onClick={clear}>
              Cancel
            </button>
            <button
              type="button"
              className="primary"
              disabled={
                !matches ||
                sending ||
                reading ||
                !!reviewError ||
                file.view !== viewFor(o) ||
                (!!comparison && (!goal.trim() || file.binding !== o.deviceBinding))
              }
              onClick={comparison ? start : upload}
            >
              {comparison
                ? sending
                  ? 'Opening…'
                  : locked
                    ? 'Retry launch'
                    : 'Start or resume mission'
                : sending
                  ? 'Importing…'
                  : 'Import to workspace'}
            </button>
          </div>
        </Dialog>
      )}
    </>
  )
}
