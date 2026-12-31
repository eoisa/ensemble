import { useEffect, useRef, useState } from 'react'
import { Download, X } from 'lucide-react'
import { api } from './api'
import type { Receipt } from './recall'

const id = /^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,95}$/

// Bind a download to the visible revision and liabilities. Pagination can
// change the work list, but it may not change any field in this header.
export function receiptKey(r: Receipt) {
  const { work, ...header } = r
  return JSON.stringify(header)
}

async function download(r: Receipt, signal: AbortSignal, progress: (n: number) => void) {
  if (
    !id.test(r.mission) ||
    !Number.isSafeInteger(r.assigned) ||
    r.assigned < 0 ||
    r.assigned > 35000 ||
    r.assigned !== r.returned
  )
    throw new Error()

  const url = '/v1/missions/' + encodeURIComponent(r.mission) + '/recall?'
  const params = new URLSearchParams({ generation: String(r.generation), export: 'returns' })
  const items: Receipt['work']['items'] = []
  const tasks = new Set<string>()
  const attempts = new Set<string>()
  let maximum = 0,
    unknown = 0
  do {
    const page = await api<Receipt>(url + params, { signal })
    signal.throwIfAborted()
    const { work } = page
    if (
      receiptKey(page) !== receiptKey(r) ||
      work.revision !== r.revision ||
      !Array.isArray(work.items) ||
      work.items.length !== Math.min(r.assigned - items.length, 1024)
    )
      throw new Error()
    for (const w of work.items) {
      if (
        !w.returnedAt ||
        !Number.isFinite(Date.parse(w.returnedAt)) ||
        Date.parse(w.returnedAt) < Date.parse(r.fencedAt) ||
        typeof w.task !== 'string' ||
        typeof w.attempt !== 'string' ||
        !id.test(w.task) ||
        !id.test(w.attempt) ||
        tasks.has(w.task) ||
        attempts.has(w.attempt) ||
        !['settled', 'unknown'].includes(w.bill) ||
        Boolean(w.resolution) !== Boolean(w.resolvedAt) ||
        (w.resolution && (w.bill !== 'settled' || !['worker', 'maximum'].includes(w.resolution)))
      )
        throw new Error()
      tasks.add(w.task)
      attempts.add(w.attempt)
      if (w.resolution === 'maximum') maximum++
      if (w.bill === 'unknown') unknown++
      items.push(w)
    }
    if (!work.next) break
    if (items.length >= r.assigned || work.next !== items.at(-1)?.attempt) throw new Error()
    params.set('after', work.next)
    progress(items.length)
  } while (true)
  if (items.length !== r.assigned || maximum !== r.maximum || unknown > r.unknownBills)
    throw new Error()
  signal.throwIfAborted()
  const data = JSON.stringify({ ...r, work: { revision: r.revision, items } }) + '\n'
  const blob = URL.createObjectURL(new Blob([data], { type: 'application/json' }))
  const link = document.createElement('a')
  link.href = blob
  link.download = `returns-${r.mission}-${r.generation}.json`
  link.click()
  window.setTimeout(() => URL.revokeObjectURL(blob), 30000)
}

export function ReturnDownload({ receipt, failed }: { receipt: Receipt; failed: () => void }) {
  const [count, show] = useState<number>()
  const current = useRef<AbortController | null>(null)
  useEffect(() => () => current.current?.abort(), [])
  if (receipt.assigned !== receipt.returned) return null
  async function save() {
    if (current.current) return
    const job = new AbortController()
    current.current = job
    show(0)
    try {
      await download(receipt, job.signal, show)
    } catch {
      if (!job.signal.aborted) failed()
    } finally {
      current.current = null
      show(undefined)
    }
  }
  return (
    <div className="row spread returnDownload">
      {count === undefined ? (
        <button onClick={save}>
          <Download size={15} />
          Download receipt
        </button>
      ) : (
        <button onClick={() => current.current?.abort()}>
          <X size={15} />
          Cancel download
        </button>
      )}
      <span role="status">
        {count === undefined
          ? 'JSON · Keep this file private'
          : `Checked ${count.toLocaleString()} of ${receipt.assigned.toLocaleString()}`}
      </span>
    </div>
  )
}
