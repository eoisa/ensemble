import { useState } from 'react'
import { api, human } from './api'
import { Dialog } from './shared'
import type { Inspection } from './thread-readers'
import { useInspectionSnapshot } from './use-inspection-snapshot'

export type AccessReceipt = {
  record: string
  asOf: string
  entry: Inspection
}

export async function inspectRecord(
  space: string,
  record: string,
  purpose: string,
  signal: AbortSignal,
) {
  const receipt = await api<AccessReceipt>('/v1/workspaces/' + space + '/inspection-record', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ record, purpose: purpose.trim() }),
    signal,
  })
  if (
    receipt.record !== record ||
    !receipt.entry.private ||
    ![
      'private.inspected',
      'private.log_read',
      'private.review_granted',
      'private.review_revoked',
    ].includes(receipt.entry.kind)
  ) {
    throw new Error('The reply did not match the requested access record.')
  }
  return receipt
}

export function AccessRecordView({ receipt }: { receipt: AccessReceipt }) {
  const { entry: e } = receipt
  const grant = e.inspection?.grant
  return (
    <article aria-label="Access record" className="ledgerRow">
      <strong>{human(e.kind)}</strong>
      <div>
        <time dateTime={e.at}>{new Date(e.at).toLocaleString()}</time> · {e.actor}
      </div>
      <div>
        Record <code>{receipt.record}</code>
      </div>
      {e.subject && (
        <div>
          {e.kind === 'private.log_read' ? 'Reviewed record' : 'Subject'} <code>{e.subject}</code>
        </div>
      )}
      {e.inspection?.reviewedRecord && (
        <div>
          Reviewed record <code>{e.inspection.reviewedRecord}</code>
        </div>
      )}
      {e.inspection && (
        <div>
          {human(e.inspection.action)} · {human(e.inspection.role)}
          {e.inspection.participant ? ' · Participant' : ''}
        </div>
      )}
      {grant && (
        <>
          <div>Temporary review · Case {grant.case}</div>
          <div>
            Granted by {grant.approver} · Original expiry {new Date(grant.expires).toLocaleString()}
          </div>
          <code>{grant.id}</code>
        </>
      )}
      <div>{e.kind.startsWith('private.review_') ? 'Recorded details' : 'Recorded purpose'}</div>
      <p>
        <bdi>{e.detail}</bdi>
      </p>
    </article>
  )
}

export function RecordDialog({
  space,
  record,
  close,
}: {
  space: string
  record: string
  close: () => void
}) {
  const [purpose, setPurpose] = useState('')
  const { result, error, loading, read, reset } = useInspectionSnapshot<AccessReceipt>()
  const oversized = new TextEncoder().encode(purpose.trim()).length > 180
  return (
    <Dialog title="Review access record" close={close}>
      <div className="inspectionLog">
        <p>Record {record} can include private reasons and case details. This request is logged.</p>
        <form
          onSubmit={(e) => {
            e.preventDefault()
            if (!loading && !oversized && purpose.trim())
              void read('record', (signal) => inspectRecord(space, record, purpose, signal))
          }}
        >
          <label>
            Reason for access
            <input
              aria-invalid={oversized}
              required
              maxLength={180}
              value={purpose}
              onChange={(e) => {
                reset()
                setPurpose(e.target.value)
              }}
            />
          </label>
          {oversized && <p role="alert">Shorten the reason to 180 UTF-8 bytes or less.</p>}
          <button
            className="primary"
            type="submit"
            disabled={oversized || !purpose.trim() || !!loading}
          >
            {loading ? 'Reviewing…' : 'Read record'}
          </button>
        </form>
        {error && <p role="alert">{error}</p>}
        {result && <AccessRecordView receipt={result} />}
      </div>
    </Dialog>
  )
}
