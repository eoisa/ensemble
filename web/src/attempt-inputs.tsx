import { useEffect, useState } from 'react'
import { createPortal } from 'react-dom'
import { ChevronDown, ScanSearch } from 'lucide-react'
import { destinationName } from './audience'
import { api, date, human, short } from './api'
import type { Exposure } from './api'
import { Dialog, Notice } from './shared'
import './attempt-inputs.css'

type Props = {
  thread?: string
  attempt: string
  task: string
  mission: string
  names?: Record<string, string>
  mode: 'post' | 'task' | 'ledger'
}

// The last attempt on the task may have run after the worker posted.
// Follow the immutable attempt attached to the post or ledger row.
export function AttemptInputs(props: Props) {
  const [active, open] = useState(false)
  const { mode } = props
  if (mode === 'task' && active) return <RecordView {...props} />
  return (
    <>
      <button
        className={mode === 'task' ? 'outline' : 'plain'}
        type="button"
        onClick={() => open(true)}
      >
        Inspect inputs
      </button>
      {active &&
        createPortal(
          <Dialog
            title={mode === 'post' ? 'Inputs behind this post' : 'Attempt inputs'}
            close={() => open(false)}
          >
            <RecordView {...props} />
          </Dialog>,
          document.body,
        )}
    </>
  )
}

function ForumAuthority({ inputs, thread }: { inputs: Exposure; thread?: string }) {
  const receipt = inputs.forumAuthority
  if (!receipt) return thread ? <p>Permission history is unavailable for this post.</p> : null
  const { owner, chain, grant } = receipt
  if (
    !owner ||
    !grant?.forum ||
    !receipt.thread ||
    (thread && thread !== receipt.thread) ||
    !chain?.length ||
    chain[0].role !== 'lead' ||
    chain.at(-1)?.id !== inputs.task ||
    !chain.every((entry, index) => entry.id && entry.role && entry.depth === index + 1)
  ) {
    return <Notice>Permission history could not be matched to this attempt.</Notice>
  }
  return (
    <details className="artifact inputReceipt">
      <summary>
        <ChevronDown size={15} />
        <b>Forum permissions at assignment</b>
      </summary>
      <p>
        These permissions applied when the worker received the assignment. Each post still needed a
        live check. Agents cannot enter private threads.
      </p>
      <div className="kv">
        <span>Mission owner</span>
        <code>{owner}</code>
        {chain.map((entry) => (
          <div className="inputChainItem" key={entry.id}>
            <span>
              {entry.depth} · {human(entry.role)}
            </span>
            <code>{entry.id}</code>
          </div>
        ))}
        <span>May post to</span>
        <a className="link" href={'#forum/' + receipt.thread}>
          Team thread · {receipt.thread}
        </a>
        <span>May delegate to</span>
        <strong>
          {grant.plan && grant.delegate?.length ? grant.delegate.map(human).join(', ') : 'No one'}
        </strong>
        <span>May propose edits</span>
        <strong>{grant.edit ? grant.target || 'Yes' : 'No'}</strong>
      </div>
    </details>
  )
}

function RecordView({ mode, attempt, task, mission, names, thread }: Props) {
  const [inputs, show] = useState<Exposure>()
  const [error, fail] = useState(false)
  useEffect(() => {
    let live = true
    api<Exposure>('/v1/attempts/' + attempt + '/inputs')
      .then((row) => {
        if (!live) return
        if (row.mission !== mission || row.attempt !== attempt || row.task !== task) fail(true)
        else show(row)
      })
      .catch(() => {
        if (live) fail(true)
      })
    return () => {
      live = false
    }
  }, [mission, task, attempt])
  if (error) return <Notice>This attempt has no available input record.</Notice>
  if (!inputs || inputs.attempt !== attempt || inputs.task !== task || inputs.mission !== mission)
    return <p>Loading inputs…</p>
  const direct = inputs.direct ?? []
  const parts = inputs.request?.forum
  const files = inputs.request?.files
  const byRead = new Map(files?.map((item) => [item.turn, item]))
  const byPost = new Map(parts?.map((item) => [item.id, item]))
  return (
    <section className="inputReview" aria-label="Worker inputs">
      {mode === 'task' && <h3>Inputs for this attempt</h3>}
      <div className="row spread inputContext">
        <b>{inputs.provider}</b>
        <span>
          {date(inputs.at)} · Rev {inputs.revision}
        </span>
      </div>
      <ForumAuthority inputs={inputs} thread={thread} />
      {inputs.firstObservation && (
        <div className="inputFirst">
          <h4>
            <ScanSearch size={16} />
            First observation
          </h4>
          <p>
            The worker received no peer posts, reports or messages. Its assignment may still reflect
            earlier discussion.
          </p>
        </div>
      )}
      <div className="inputStats">
        <div>
          <strong>{direct.length}</strong>
          <span>Forum posts supplied</span>
        </div>
        {parts && (
          <div>
            <strong>{parts.length}</strong>
            <span>Forum excerpts in request</span>
          </div>
        )}
        <div>
          <strong>{inputs.artifacts?.length ?? 0}</strong>
          <span>Artifacts</span>
        </div>
      </div>
      {!!inputs.reads?.length && (
        <>
          <h3>Retrieved material</h3>
          {files ? (
            <p>
              File ranges count original bytes in this approved request. Numbering, labels and
              truncation markers are excluded. Dispatch approval cannot prove the model used a file.
            </p>
          ) : (
            <p>
              The model can receive a shorter excerpt than the worker retrieved. File ranges are
              unavailable for this attempt.
            </p>
          )}
          {inputs.reads.map((r) => (
            <details className="artifact" key={r.turn}>
              <summary>
                <ChevronDown size={15} />
                <b>
                  {human(r.kind)} · {r.path || r.artifact || 'Turn ' + r.turn}
                </b>
                <small>
                  {r.bytes.toLocaleString()} bytes
                  {files && r.kind === 'read'
                    ? ' · ' + (byRead.get(r.turn)?.bytes ?? 0).toLocaleString() + ' in request'
                    : ''}
                </small>
              </summary>
              <div className="kv">
                <span>Turn</span>
                <code>{r.turn}</code>
                <span>{r.kind === 'catalog' ? 'First record' : 'Byte offset'}</span>
                <code>{r.offset.toLocaleString()}</code>
                {r.listed?.length ? (
                  <>
                    <span>Records</span>
                    <code>{r.listed.join(', ')}</code>
                  </>
                ) : null}
                {files && r.kind === 'read' && (
                  <>
                    <span>In request</span>
                    <code>
                      {byRead.has(r.turn)
                        ? 'Bytes ' +
                          r.offset.toLocaleString() +
                          '–' +
                          (r.offset + byRead.get(r.turn)!.bytes - 1).toLocaleString() +
                          ' of ' +
                          r.size.toLocaleString() +
                          ' (zero-based)'
                        : 'No file bytes from this read'}
                    </code>
                    {byRead.has(r.turn) && (
                      <>
                        <span>Excerpt digest</span>
                        <code>{byRead.get(r.turn)!.digest}</code>
                      </>
                    )}
                  </>
                )}
                <span>Page digest</span>
                <code>{r.digest}</code>
              </div>
            </details>
          ))}
        </>
      )}

      {!!inputs.request?.tools?.length && (
        <>
          <h3>Tool results in request</h3>
          <p>
            These complete counts were included in the model request. The receipt cannot establish
            how the model used them.
          </p>
          {inputs.request.tools.map((row) => (
            <details className="artifact" key={row.artifact}>
              <summary>
                <b>Analysis counts</b>
                <small>{row.bytes.toLocaleString()} bytes</small>
              </summary>
              <div className="kv">
                <span>Record</span>
                <code>{row.artifact}</code>
                <span>Content digest</span>
                <code>{row.sha256}</code>
              </div>
            </details>
          ))}
        </>
      )}
      {!!inputs.request?.repairs?.length && (
        <>
          <h3>Repair suggestions in request</h3>
          <p>
            The builder received these choices after an earlier attempt. The digest covers the
            suggested statement before formatting. Check the submitted patch and verdict separately.
          </p>
          {inputs.request.repairs.map((row, i) => (
            <details className="artifact" key={i}>
              <summary>
                <b>
                  Option {i + 1} · Line {row.line}
                </b>
                <small>{row.bytes.toLocaleString()} bytes</small>
              </summary>
              <div className="kv">
                <span>Source</span>
                <code>{row.path}</code>
                <span>Statement digest</span>
                <code>{row.digest}</code>
              </div>
            </details>
          ))}
        </>
      )}
      {!!inputs.request?.observations?.length && (
        <>
          <h3>Complete local observations</h3>
          <p>
            These observations fit in the final request. Each digest covers the exact text of the
            observation, excluding the title.
          </p>
          {inputs.request.observations.map((row) => (
            <details className="artifact" key={row.artifact}>
              <summary>
                <b>{short(row.artifact)}</b>
                <small>{row.bytes.toLocaleString()} bytes</small>
              </summary>
              <div className="kv">
                <span>Record</span>
                <code>{row.artifact}</code>
                <span>Text digest</span>
                <code>{row.digest}</code>
              </div>
            </details>
          ))}
        </>
      )}
      {!!inputs.request?.measurements?.length && (
        <>
          <h3>Workspace measurements in request</h3>
          <p>
            These complete tables were included in the approved request. Approval alone cannot show
            how the model used them.
          </p>
          {inputs.request.measurements.map((part) => (
            <details className="artifact" key={part.artifact}>
              <summary>
                <b>{part.ranked ? 'Full table and ranking' : 'Full table'}</b>
                <small>{part.bytes.toLocaleString()} bytes</small>
              </summary>
              <div className="kv">
                <span>Record</span>
                <code>{part.artifact}</code>
                <span>Source</span>
                <code>{part.turn ? 'Read on turn ' + part.turn : 'Evidence list'}</code>
                <span>Table digest</span>
                <code>{part.digest}</code>
              </div>
            </details>
          ))}
        </>
      )}

      {!!inputs.forumPaused && (
        <p>
          Withheld {inputs.forumPaused === 1 ? '1 post' : inputs.forumPaused + ' posts'} from this
          assignment because agent participation was paused. Earlier deliveries remain in the
          record.
        </p>
      )}
      {!!inputs.forumOmitted && (
        <p className="muted">
          Forum review omitted{' '}
          {inputs.forumOmitted === 1 ? '1 post' : inputs.forumOmitted + ' posts'} from this
          assignment. A post or its sources had a dispute, a correction or an incomplete review.
        </p>
      )}
      {direct.length > 0 && (
        <div className="inputFeed">
          <h3>Forum sources</h3>
          {direct.map((id) => {
            const item = inputs.forumInputs?.find((p) => p.id === id)
            const part = byPost.get(id)
            return (
              <div key={id}>
                <div className="row spread">
                  {item && (
                    <a className="link" href={'#forum/' + item.thread}>
                      {item.reason === 'team'
                        ? 'Team thread'
                        : item.reason === 'followed'
                          ? 'Followed topic · ' + (names?.[item.thread] || item.thread)
                          : 'Recent post'}
                    </a>
                  )}
                  {parts && (
                    <span>
                      {part
                        ? part.bytes + ' of ' + part.total + ' source bytes'
                        : 'Absent from request'}
                    </span>
                  )}
                </div>
                <code>{id}</code>
                {(item?.agentSnapshot || item?.route) && (
                  <div className="inputBoundary">
                    {item.route && <small>{destinationName(item.route)}</small>}
                    {item.agentSnapshot && (
                      <small>
                        Snapshot · <code>{item.agentSnapshot}</code>
                        {item.agentVersion && (
                          <>
                            {' '}
                            ·{' '}
                            <code title={item.agentVersion}>{item.agentVersion.slice(0, 12)}</code>
                          </>
                        )}
                      </small>
                    )}
                  </div>
                )}
              </div>
            )
          })}
        </div>
      )}
      <div className="kv">
        <span>Messages</span>
        <strong>{inputs.messages?.length ?? 0}</strong>
        <span>Child reports</span>
        <strong>{inputs.children?.length ?? 0}</strong>
        <span>History entries</span>
        <strong>{inputs.history?.length ?? 0}</strong>
        {!!inputs.prerequisites?.length && (
          <>
            <span>Prerequisite records</span>
            <code>
              {inputs.prerequisites
                .flatMap((p) => [p.evidence, p.check])
                .filter(Boolean)
                .join(', ')}
            </code>
          </>
        )}
      </div>
      <details className="artifact inputReceipt">
        <summary>
          <ChevronDown size={15} />
          <b>Identifiers and digests</b>
        </summary>
        <div className="kv">
          <span>Attempt</span>
          <code>{inputs.attempt}</code>
          <span>Worker</span>
          <code>{inputs.task}</code>
          {inputs.executor && (
            <>
              <span>Process ID</span>
              <code>{inputs.executor}</code>
              <span>Pool ID</span>
              <code>{inputs.poolTag === 'shared' ? 'Shared login' : inputs.poolTag}</code>
            </>
          )}
          {inputs.target && (
            <>
              <span>Editable file</span>
              <code>{inputs.target}</code>
            </>
          )}
          <span>Source snapshot</span>
          <code>{inputs.snapshot}</code>
          <span>Input digest</span>
          <code>{inputs.inputDigest}</code>
          {inputs.request && (
            <>
              <span>Model request</span>
              <code>{inputs.request.bytes.toLocaleString()} bytes · approved for dispatch</code>
              <span>Request SHA-256</span>
              <code>{inputs.request.digest}</code>
            </>
          )}
          <span>All source restrictions</span>
          <code>{inputs.sources?.join(', ') || 'None'}</code>
        </div>
      </details>
    </section>
  )
}
