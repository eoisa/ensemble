import { useState, useEffect } from 'react'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { api, errorText } from './api'
import type { Detail, ResultPage } from './api'

type Collection = 'messages' | 'tasks' | 'artifacts' | 'expenses'

// Only keep marker IDs for pages we've left. The server checks each one
// against the current mission and visibility on every read.
export function useRecords<T>(d: Detail, collection: Collection, initial: T[], state = '') {
  const [trail, move] = useState<string[]>([])
  const [loaded, show] = useState<{ key: string; page?: ResultPage<T>; error?: string }>()
  const after = trail.at(-1) || ''
  const local = !after && !state
  const key = [
    collection,
    d.mission.id,
    d.mission.revision,
    d.mission.withheldThrough,
    after,
    state,
  ].join('/')
  useEffect(() => {
    if (local) return
    const controller = new AbortController()
    const q = new URLSearchParams({ after })
    if (state) q.set('state', state)
    api<ResultPage<T>>('/v1/missions/' + d.mission.id + '/' + collection + '?' + q, {
      signal: controller.signal,
    })
      .then((page) => {
        if (controller.signal.aborted) return
        if (page.revision !== d.mission.revision)
          throw new Error('The mission has changed. Return to the first page.')
        show({ key, page })
      })
      .catch((e) => {
        if (!controller.signal.aborted) show({ key, error: errorText(e) })
      })
    return () => controller.abort()
  }, [d, key, after, collection, local, state])
  const result = loaded?.key === key ? loaded : undefined
  const items = local ? initial : (result?.page?.items ?? [])
  const next = local ? d.next[collection] : result?.page?.next
  const error = !local && result?.error
  const loading = !local && !result
  const reset = () => {
    move([])
    show(undefined)
  }
  const firstText = collection === 'messages' ? 'Latest messages' : 'First page'
  const controls = (
    <>
      {(next || trail.length > 0) && (
        <nav className="pageControls" aria-label={collection + ' pages'}>
          <button
            type="button"
            className="plain"
            title={firstText}
            disabled={!after}
            onClick={reset}
          >
            {trail.length > 1 ? firstText : 'Page ' + (trail.length + 1)}
          </button>
          <span className="row">
            <button
              type="button"
              onClick={() => move(trail.slice(0, -1))}
              disabled={!after}
              aria-label={'Previous ' + collection}
            >
              <ChevronLeft size={14} />
              {collection === 'messages' ? 'Newer' : 'Back'}
            </button>
            <button
              type="button"
              onClick={() => next && move([...trail, next])}
              disabled={!next}
              aria-label={'Next ' + collection}
            >
              {collection === 'messages' ? 'Older' : 'Next'}
              <ChevronRight size={14} />
            </button>
          </span>
        </nav>
      )}
      {error && <p role="alert">{error}</p>}
      {loading && <p className="empty">Loading {collection}…</p>}
    </>
  )
  return { items, next, controls, after, reset, loading, error }
}
