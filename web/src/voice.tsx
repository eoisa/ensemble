import { Mic, Square, Volume2 } from 'lucide-react'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { api, errorText } from './api'
import { Dialog } from './shared'

export function Speak({ text }: { text: string }) {
  const [voice, choose] = useState<SpeechSynthesisVoice>()
  const [on, speaking] = useState(false)
  const active = useRef<SpeechSynthesisUtterance | null>(null)
  useEffect(() => {
    if (!('speechSynthesis' in window)) return
    const load = () =>
      choose(speechSynthesis.getVoices().find((v) => v.localService && v.lang.startsWith('en')))
    load()
    speechSynthesis.addEventListener('voiceschanged', load)
    return () => {
      speechSynthesis.removeEventListener('voiceschanged', load)
      if (active.current) {
        active.current = null
        speechSynthesis.cancel()
      }
    }
  }, [text])
  if (!voice) return null
  return (
    <button
      className="plain"
      onClick={() => {
        if (on) {
          active.current = null
          speechSynthesis.cancel()
          speaking(false)
          return
        }
        speechSynthesis.cancel()
        const u = new SpeechSynthesisUtterance(text)
        active.current = u
        u.voice = voice
        u.onend = u.onerror = () => {
          if (active.current === u) {
            active.current = null
            speaking(false)
          }
        }
        speaking(true)
        speechSynthesis.speak(u)
      }}
    >
      <Volume2 size={14} />
      {on ? 'Stop reading' : 'Read aloud'}
    </button>
  )
}

type Mode = 'consent' | 'connecting' | 'listening' | 'transcribing' | 'review' | 'error'

type Input = { accept: (s: string) => void; pauseCurrent?: () => void }

function Recorder({ close, accept, pauseCurrent }: Input & { close: () => void }) {
  const [offerPause, setOfferPause] = useState(false)
  const target = useRef(location.hash)
  const visible = () => document.visibilityState === 'visible' && location.hash === target.current
  const [mode, setMode] = useState<Mode>('consent')
  const [draft, setDraft] = useState('')
  const [seconds, tick] = useState(0)
  const [message, warn] = useState('')
  const release = useRef<() => void>(() => {})
  const finish = useRef<() => void>(() => {})
  // A mission, workspace, actor or mode change remounts this control.
  // Stop accepting packets synchronously when the old view goes away.
  useLayoutEffect(() => () => release.current(), [])
  useLayoutEffect(() => {
    const check = () => {
      if (document.visibilityState !== 'visible' || location.hash !== target.current) {
        release.current()
        close()
      }
    }
    window.addEventListener('hashchange', check)
    document.addEventListener('visibilitychange', check)
    return () => {
      window.removeEventListener('hashchange', check)
      document.removeEventListener('visibilitychange', check)
    }
  }, [close])
  async function start() {
    release.current()
    setMode('connecting')
    setDraft('')
    tick(0)
    warn('')
    let media: MediaStream | undefined
    let ctx: AudioContext | undefined
    let pc: RTCPeerConnection | undefined
    let data: RTCDataChannel | undefined
    let worklet: AudioWorkletNode | undefined
    let timer: number | undefined
    let clock: number | undefined
    let done = false
    let ending = false
    let sent = false
    const abort = new AbortController()
    const id = crypto.randomUUID()
    let offered = false
    const stopInput = () => {
      window.clearInterval(clock)
      media?.getTracks().forEach((t) => t.stop())
      worklet?.disconnect()
      if (ctx && ctx.state !== 'closed') void ctx.close()
    }
    const clean = () => {
      if (done) return
      done = true
      window.clearTimeout(timer)
      window.removeEventListener('pagehide', clean)
      abort.abort()
      if (offered)
        void fetch('/v1/voice/end', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ id }),
          keepalive: true,
        }).catch(() => {})
      stopInput()
      if (data?.readyState === 'open') {
        data.send('cancel')
        data.close()
        window.setTimeout(() => pc?.close(), 150)
      } else pc?.close()
    }
    release.current = clean
    window.addEventListener('pagehide', clean)
    if (!visible()) {
      clean()
      return close()
    }
    const fail = (msg = 'The voice session ended. Retry or type your request.') => {
      if (done) return
      clean()
      setOfferPause(false)
      warn(msg)
      setMode('error')
    }
    timer = window.setTimeout(
      () => fail('Connection timed out. Check microphone permissions and retry.'),
      15000,
    )
    try {
      ctx = new AudioContext({ sampleRate: 16000 })
      await ctx.resume()
      if (done) return
      media = await navigator.mediaDevices.getUserMedia({
        video: false,
        audio: { channelCount: 1 },
      })
      if (done) {
        stopInput()
        return
      }
      await ctx.audioWorklet.addModule('/capture.js')
      if (done) return
      const input = ctx.createMediaStreamSource(media)
      const capture = new AudioWorkletNode(ctx, 'ensemble-capture')
      worklet = capture
      const peer = new RTCPeerConnection({ iceServers: [] })
      pc = peer
      const channel = peer.createDataChannel('ensemble-voice-v1', { ordered: true })
      data = channel
      peer.onconnectionstatechange = () => {
        if (['failed', 'disconnected', 'closed'].includes(peer.connectionState)) fail()
      }
      channel.onerror = channel.onclose = () => fail()
      channel.onmessage = ({ data }) => {
        if (done || typeof data !== 'string') return
        const packet = JSON.parse(data)
        if (packet.type === 'error') {
          fail(packet.text)
          return
        }
        if (typeof packet.text !== 'string') return
        if (packet.type === 'partial' && !ending) setDraft(packet.text)
        if (packet.type === 'final' && ending && sent) {
          clean()
          if (!visible()) return close()
          // A recognizer can discard a question mark or negation.
          // Only offer the control. A separate click must submit it.
          setOfferPause(
            !!pauseCurrent &&
              /^(?:(?:please )?pause this mission|put this mission on hold)[.!]?$/i.test(
                packet.text.trim(),
              ),
          )
          setDraft(packet.text)
          setMode('review')
        }
      }
      capture.port.onmessage = ({ data }) => {
        if (done) return
        if (channel.readyState !== 'open' || channel.bufferedAmount > 192000) {
          fail()
          return
        }
        channel.send(data)
        if (data === 'finish') {
          sent = true
          stopInput()
        }
      }
      finish.current = () => {
        if (done || ending) return
        ending = true
        window.clearInterval(clock)
        setMode('transcribing')
        media?.getTracks().forEach((t) => t.stop())
        capture.port.postMessage('finish')
        window.clearTimeout(timer)
        timer = window.setTimeout(
          () => fail('Transcription timed out. Try a shorter phrase.'),
          13000,
        )
      }
      channel.onopen = () => {
        if (done || !ctx) return
        window.clearTimeout(timer)
        timer = window.setTimeout(finish.current, 25000)
        let elapsed = 0
        clock = window.setInterval(() => tick(++elapsed), 1000)
        input.connect(capture)
        capture.connect(ctx.destination)
        setMode('listening')
      }
      const offer = await peer.createOffer()
      await peer.setLocalDescription(offer)
      if (done) return
      offered = true
      const answer = await api<{ sdp: string }>('/v1/voice', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id, sdp: offer.sdp }),
        signal: abort.signal,
      })
      if (!done) await peer.setRemoteDescription({ type: 'answer', sdp: answer.sdp })
    } catch (error) {
      fail(
        error instanceof DOMException && error.name === 'NotAllowedError'
          ? 'Microphone access was denied. Allow it in your browser or type your request.'
          : errorText(error),
      )
    }
  }
  return (
    <Dialog title="Dictate a request" close={close}>
      <div className="recorder">
        {mode === 'consent' && (
          <p>
            Speak for up to 25 seconds. This server transcribes English speech in memory. Audio
            stays off disk. You can edit the transcript before sending it to the lead.
          </p>
        )}
        {mode === 'error' && <p role="alert">{message}</p>}
        {pauseCurrent && mode === 'consent' && (
          <p>
            Say “Please pause this mission” to bring up a pause button. You confirm before work
            pauses.
          </p>
        )}
        {(mode === 'connecting' || mode === 'listening' || mode === 'transcribing') && (
          <div role="status">
            <b className="row">
              <i className="dot" />
              {mode === 'listening'
                ? 'Listening · ' + (25 - seconds) + 's left'
                : mode === 'transcribing'
                  ? 'Finishing transcript…'
                  : 'Connecting microphone…'}
            </b>
            <p>{draft || 'Live captions will appear here.'}</p>
          </div>
        )}
        {mode === 'review' && (
          <label>
            Review transcript
            <textarea
              rows={4}
              maxLength={4000}
              value={draft}
              onChange={(e) => {
                setOfferPause(false)
                setDraft(e.target.value)
              }}
            />
          </label>
        )}
        {mode === 'review' && offerPause && pauseCurrent && (
          <div className="voicePause">
            <p>
              Pause this mission? Your draft stays here. The transcript won’t be sent to the lead.
            </p>
            <button
              type="button"
              className="primary"
              onClick={() => {
                const active = visible()
                close()
                if (active) pauseCurrent()
              }}
            >
              Pause mission
            </button>
          </div>
        )}
        <div className="row spread">
          <button className="plain" type="button" onClick={close}>
            Cancel
          </button>
          {['consent', 'error'].includes(mode) && (
            <button type="button" className="primary" onClick={start}>
              <Mic size={16} />
              Start recording
            </button>
          )}
          {mode === 'listening' && (
            <button type="button" className="primary" onClick={() => finish.current()}>
              <Square size={14} />
              Finish recording
            </button>
          )}
          {mode === 'review' && (
            <button
              type="button"
              className={offerPause ? undefined : 'primary'}
              disabled={!draft.trim()}
              onClick={() => {
                accept(draft.trim())
                close()
              }}
            >
              Use transcript
            </button>
          )}
        </div>
      </div>
    </Dialog>
  )
}

export function Dictation({ enabled, accept, pauseCurrent }: Input & { enabled: boolean }) {
  const [open, show] = useState(false)
  if (
    !enabled ||
    !window.isSecureContext ||
    !navigator.mediaDevices ||
    !('RTCPeerConnection' in window) ||
    !('AudioWorkletNode' in window)
  )
    return null
  return (
    <>
      <button
        className="icon"
        type="button"
        aria-label="Dictate request"
        title="Dictate request"
        onClick={() => show(true)}
      >
        <Mic size={17} />
      </button>
      {open && <Recorder close={() => show(false)} accept={accept} pauseCurrent={pauseCurrent} />}
    </>
  )
}
