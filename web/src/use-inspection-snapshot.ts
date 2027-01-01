import { useEffect, useRef, useState } from 'react'
import { errorText } from './api'

// Private access and history reads are explicit, expiring snapshots. A
// replacement read, unmount or purpose change invalidates late replies.
export function useInspectionSnapshot<T extends { asOf: string; nextExpiry?: string }>() {
  const [result, set] = useState<T>()
  const [error, warn] = useState('')
  const [loading, busy] = useState('')
  const request = useRef<AbortController | undefined>(undefined)
  const deadline = useRef({ monotonic: 0, wall: 0 })

  // Some devices suspend the monotonic timer during sleep. Either clock
  // can shorten this display window. Neither can extend it alone.
  function remaining() {
    return Math.min(
      deadline.current.monotonic - performance.now(),
      deadline.current.wall - Date.now(),
    )
  }
  useEffect(() => () => request.current?.abort(), [])
  useEffect(() => {
    if (!result) return
    const owner = request.current
    const clear = () => {
      if (request.current !== owner || owner?.signal.aborted) return
      set(undefined)
      warn('This snapshot expired. Check again for a new copy.')
    }
    const visible = () => {
      if (!(remaining() > 0)) clear()
    }
    const timer = setTimeout(clear, Math.max(0, remaining()))
    document.addEventListener('visibilitychange', visible)
    window.addEventListener('pageshow', visible)
    window.addEventListener('focus', visible)
    return () => {
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', visible)
      window.removeEventListener('pageshow', visible)
      window.removeEventListener('focus', visible)
    }
  }, [result])

  function reset() {
    request.current?.abort()
    request.current = undefined
    set(undefined)
    warn('')
    busy('')
  }

  async function read(kind: string, load: (signal: AbortSignal) => Promise<T>) {
    reset()
    busy(kind)
    const controller = new AbortController()
    request.current = controller
    const started = performance.now()
    const wall = Date.now()
    try {
      const r = await load(controller.signal)
      if (controller.signal.aborted) return
      const ttl = r.nextExpiry ? Date.parse(r.nextExpiry) - Date.parse(r.asOf) : 60000
      deadline.current = {
        monotonic: started + Math.min(ttl, 60000),
        wall: wall + Math.min(ttl, 60000),
      }
      if (!(remaining() > 0)) throw new Error('This review expired. Check again.')
      set(r)
    } catch (e) {
      if (!controller.signal.aborted) warn(errorText(e))
    } finally {
      if (!controller.signal.aborted) busy('')
    }
  }
  return { result, error, loading, read, reset }
}
