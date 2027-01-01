import { useEffect, useState } from 'react'
import { Upload, Download, ArrowUpRight, CheckCircle2, CircleAlert } from 'lucide-react'
import { api, date, errorText, viewFor } from './api'
import type { Corpus, DeliveryCheck, Mission, Overview } from './api'

export function CorpusImport({ o, refresh }: { o: Overview; refresh: () => void }) {
  const [chosen, pick] = useState<{ file: File; key: string; view: string }>()
  const [busy, work] = useState(false)
  const [error, warn] = useState('')
  const [saved, record] = useState<Corpus>()
  const policy = o.evaluationEngine === 'cel-v1'
  async function upload() {
    if (!chosen || busy || o.workspace.frozen || chosen.view !== viewFor(o)) return
    work(true)
    warn('')
    try {
      const result = await api<{ id: string; manifest: Corpus }>(
        '/v1/workspaces/' + o.workspace.id + '/corpora',
        {
          method: 'POST',
          headers: {
            'Content-Type': 'application/x-ndjson',
            'Idempotency-Key': chosen.key,
            'X-Ensemble-View': chosen.view,
          },
          body: chosen.file,
        },
      )
      pick(undefined)
      record(result.manifest)
      refresh()
    } catch (e) {
      warn(errorText(e))
    } finally {
      work(false)
    }
  }
  return (
    <div className="corpusImport">
      <h4>Protected evaluations</h4>
      <small>
        {policy
          ? 'Check a CEL expression against a table of expected decisions. Running a test cannot change access permissions.'
          : 'Register a JavaScript function and distinct test groups. Explicit cases can use up to three helper files.'}{' '}
        Use NDJSON up to 32 MiB and only material you have permission to test. Models cannot access
        the code or examples.
      </small>
      <div className="row">
        <label className="fileButton">
          <Upload size={15} /> Choose corpus
          <input
            type="file"
            accept=".ndjson,.jsonl"
            disabled={busy || o.workspace.frozen}
            onChange={(e) => {
              const file = e.target.files?.[0]
              if (!file) return
              e.target.value = ''
              record(undefined)
              if (!file.size || file.size > 32 * 1024 * 1024) {
                pick(undefined)
                warn('Choose a nonempty file up to 32 MiB.')
                return
              }
              warn('')
              pick({ file, key: crypto.randomUUID(), view: viewFor(o) })
            }}
          />
        </label>
        {policy ? (
          <a href="/private-policy.ndjson" download="private-policy.ndjson">
            <Download size={14} /> Private thread example
          </a>
        ) : (
          <>
            <a href="/seat-checks.ndjson" download="seat-checks.ndjson">
              <Download size={14} /> Sample file
            </a>
            <a href="/invitation-matrix.ndjson" download="invitation-matrix.ndjson">
              <Download size={14} /> Input matrix
            </a>
          </>
        )}
      </div>
      {chosen && chosen.view === viewFor(o) && (
        <div>
          <small>
            {chosen.file.name} ·{' '}
            {(chosen.file.size / 1024).toLocaleString(undefined, { maximumFractionDigits: 1 })} KiB
          </small>
          <button className="primary" disabled={busy || o.workspace.frozen} onClick={upload}>
            {busy ? 'Checking examples…' : 'Register corpus'}
          </button>
        </div>
      )}
      {error && <p role="alert">{error}</p>}
      {saved && (
        <p role="status">
          {saved.jobs.toLocaleString()} jobs registered. Select this product source in a new mission
          to run the evaluation.
        </p>
      )}
    </div>
  )
}

type Mismatch = {
  task: string
  attempt: string
  number: number
  count: number
  passed: number
  digest: string
  checker: string
}
type Batch = { mission: string; items: Mismatch[]; next?: string }

function LocalReplay({ mission, item }: { mission: Mission; item: Mismatch }) {
  const digest = mission.corpus?.digest
  if (
    mission.corpus?.engine !== 'cel-v1' ||
    !digest ||
    !/^[a-f0-9]{64}$/.test(digest) ||
    !Number.isSafeInteger(item.number) ||
    item.number < 1
  )
    return null
  const name = 'job-' + item.number + '.json'
  const save = () => {
    const data = JSON.stringify({ mission: mission.id, items: [item] }) + '\n'
    const url = URL.createObjectURL(new Blob([data], { type: 'application/json' }))
    const link = document.createElement('a')
    link.href = url
    link.download = name
    link.click()
    window.setTimeout(() => URL.revokeObjectURL(url), 30000)
  }
  return (
    <>
      <button type="button" onClick={save}>
        <Download size={14} /> Save grade
      </button>
      <p>
        To see which decisions differed, use this grade and your original policy file on a machine
        with the same build of the command-line tool. The examples stay on that machine.
      </p>
      <p>
        <code>
          ensemble corpus explain --matrix-id {digest} --job {item.number} --receipt {name} POLICY.ndjson
        </code>
      </p>
    </>
  )
}

function MismatchList({ m }: { m: Mission }) {
  const [marks, move] = useState([''])
  const [page, show] = useState<Batch>()
  const [error, warn] = useState('')
  const [retry, again] = useState(0)
  const after = marks[marks.length - 1]
  useEffect(() => {
    const request = new AbortController()
    show(undefined)
    warn('')
    api<Batch>(
      '/v1/missions/' + m.id + '/mismatches' + (after ? '?after=' + encodeURIComponent(after) : ''),
      { signal: request.signal },
    )
      .then((r) => {
        if (request.signal.aborted) return
        if (r.mission !== m.id || r.items.some((item) => item.checker !== m.corpus?.checker))
          throw new Error('The evaluation profile changed.')
        show(r)
      })
      .catch((e) => {
        if (!request.signal.aborted) warn(errorText(e))
      })
    return () => request.abort()
  }, [m.id, m.corpus?.checker, after, retry])
  if (error)
    return (
      <>
        <p role="alert">{error}</p>
        <button onClick={() => again(retry + 1)}>Retry</button>
      </>
    )
  if (!page) return <p>Loading mismatches…</p>
  return (
    <>
      {page.items.map((item) => (
        <details key={item.task}>
          <summary>
            Job {item.number.toLocaleString()} · {item.passed} of {item.count} passed
          </summary>
          <p>
            Input group <code>{item.digest}</code>
          </p>
          <p>
            Assignment <code>{item.task}</code>
          </p>
          <p>
            Attempt <code>{item.attempt}</code>
          </p>
          <LocalReplay mission={m} item={item} />
        </details>
      ))}
      {(marks.length > 1 || page.next) && (
        <div className="row spread">
          <button disabled={marks.length === 1} onClick={() => move(marks.slice(0, -1))}>
            Previous
          </button>
          <small>Page {marks.length}</small>
          <button
            disabled={!page.next}
            onClick={() => {
              if (page.next) move([...marks, page.next])
            }}
          >
            Next
          </button>
        </div>
      )}
    </>
  )
}

export function CorpusEvidence({ m }: { m: Mission }) {
  const c = m.corpus
  const n = m.tally
  if (!c || (m.withheldThrough ?? 0) >= m.revision) return null
  const mismatches = n ? n.jobs - n.passing : 0
  return (
    <section
      className="publication functionChecks corpusEvidence"
      aria-label="Protected evaluation"
    >
      <h4>Protected evaluation</h4>
      {m.verifies && (
        <a className="link checkParent" href={'#mission/' + m.verifies.mission}>
          Original change · revision {m.verifies.revision} <ArrowUpRight size={14} />
        </a>
      )}
      <p>
        {c.engine === 'cel-v1' ? 'CEL policy · ' : ''}
        <code>{c.function}</code> in <code>{c.path}</code>
        {c.helperCount ? (
          <>
            {' '}
            · {c.helperCount} helper {c.helperCount === 1 ? 'file' : 'files'}
          </>
        ) : null}
      </p>
      <progress aria-label="Jobs graded" value={n?.jobs ?? 0} max={c.jobs} />
      <div className="row spread">
        <b>
          {(n?.jobs ?? 0).toLocaleString()} of {c.jobs.toLocaleString()} jobs graded
        </b>
        <span>{mismatches.toLocaleString()} with mismatches</span>
      </div>
      <p>
        {(n?.passed ?? 0).toLocaleString()} of {(n?.cases ?? 0).toLocaleString()} evaluated examples
        passed. The full set has {c.cases.toLocaleString()} examples.
      </p>
      {c.matrix && c.jobSeconds && (
        <p>
          Jobs run for up to {c.jobSeconds.toLocaleString()} seconds each. Retries used{' '}
          {(m.matrixRetries ?? 0).toLocaleString()} of {(c.retries ?? 0).toLocaleString()}. Only
          finished jobs contribute activity.
        </p>
      )}
      <details>
        <summary>Registered inputs and checker</summary>
        {m.verifies && (
          <>
            <p>
              Patch SHA-256 <code>{m.verifies.patchSHA256}</code>
            </p>
            <p>
              Delivery receipt <code>{m.verifies.pin}</code>
            </p>
            <p>
              Original test package <code>{m.verifies.template}</code>
            </p>
          </>
        )}
        <p>{c.provenance}</p>
        {c.matrix && (
          <p>
            Input matrix <code>{c.matrix}</code>
          </p>
        )}
        <p>
          Corpus <code>{c.digest}</code>
        </p>
        <p>
          Program <code>{c.program}</code>
        </p>
        <p>
          Checker <code>{c.checker}</code>
        </p>
      </details>
      {m.state === 'delivered' && mismatches > 0 && (
        <div className="mismatches">
          <h4>Jobs with mismatches</h4>
          <MismatchList m={m} />
        </div>
      )}
    </section>
  )
}

export function DeliveryChecks({ m, checks }: { m: Mission; checks?: DeliveryCheck[] }) {
  if (
    !checks?.length ||
    m.state !== 'delivered' ||
    !m.candidate ||
    (m.withheldThrough ?? 0) >= m.revision
  )
    return null
  return (
    <section aria-label="Additional evaluations" className="publication functionChecks childChecks">
      <h4>Additional evaluations</h4>
      <p>
        {checks.length > 1
          ? checks[0].template !== checks[1].template
            ? 'The last two runs used the same patch with different test packages.'
            : 'The last two runs used the same patch and test package.'
          : 'These tests check the selected patch.'}{' '}
        See the local receipt for the export decision.
      </p>
      {checks.map((item, index) => {
        const tally = item.tally
        const done =
          item.state === 'delivered' && tally?.cases === item.cases && tally.jobs === item.jobs
        const passed = tally?.passed ?? 0
        const failed = (tally?.cases ?? 0) - passed
        return (
          <div key={item.id} className="childCheck">
            <a
              className="link"
              href={'#mission/' + item.id}
              aria-label={'Open evaluation ' + item.manifest.slice(0, 10)}
            >
              <span>
                {index === 0 ? 'Latest run' : date(item.created)} <ArrowUpRight size={14} />
              </span>
              {done ? (
                failed > 0 ? (
                  <strong className="checkFail">
                    <CircleAlert size={14} />
                    {failed.toLocaleString()} {failed === 1 ? 'mismatch' : 'mismatches'}
                  </strong>
                ) : (
                  <strong className="checkOK">
                    <CheckCircle2 size={14} />
                    Passed
                  </strong>
                )
              ) : (
                <strong>{item.state}</strong>
              )}
            </a>
            <p>
              {passed.toLocaleString()} of {item.cases.toLocaleString()} passed ·{' '}
              {(tally?.jobs ?? 0).toLocaleString()} of {item.jobs.toLocaleString()} jobs graded
            </p>
            <details>
              <summary>Compare inputs</summary>
              <p>Started {date(item.created)}</p>
              <p>
                Original test package <code>{item.template}</code>
              </p>
              <p>
                Evaluated program <code>{item.program}</code>
              </p>
              <p>
                Evaluation <code>{item.manifest}</code>
              </p>
            </details>
          </div>
        )
      })}
      {checks.length === 6 && <p>Showing up to six recent runs.</p>}
    </section>
  )
}
