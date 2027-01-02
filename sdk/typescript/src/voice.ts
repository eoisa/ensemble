import type { API } from './transport.js'

export interface VoiceOptions {
  signal?: AbortSignal
  partial?: (text: string) => void
  peer?: () => RTCPeerConnection
}
/** Transcribe one explicitly supplied mono utterance. This function never
 * requests a microphone or acts on a transcript. Show it for human review.
 * Supply real-time frames of 64–8192 signed 16-bit samples at 16 kHz. */
export async function transcribe(
  api: Pick<API, 'voice' | 'endVoice'>,
  frames: AsyncIterable<Int16Array>,
  options: VoiceOptions = {},
) {
  const done = new AbortController()
  const signal = AbortSignal.any([
    done.signal,
    AbortSignal.timeout(55000),
    ...(options.signal ? [options.signal] : []),
  ])
  signal.throwIfAborted()
  const id = crypto.randomUUID()
  const pc = options.peer?.() ?? new RTCPeerConnection({ iceServers: [] })
  let offered = false
  try {
    const channel = pc.createDataChannel('ensemble-voice-v1', { ordered: true })
    return await new Promise<string>((resolve, reject) => {
      let sent = false
      const fail = () => reject(new Error('Voice connection closed'))
      signal.addEventListener('abort', () => reject(signal.reason), { once: true })
      pc.onconnectionstatechange = () => {
        if (['closed', 'disconnected', 'failed'].includes(pc.connectionState)) fail()
      }
      channel.onerror = channel.onclose = fail
      channel.onmessage = ({ data }) => {
        try {
          const p = JSON.parse(data)
          if (p.type === 'error') throw new Error('Ensemble could not transcribe this utterance')
          if (typeof p.text !== 'string') return
          if (p.type === 'partial' && !sent) options.partial?.(p.text)
          if (p.type === 'final' && sent) resolve(p.text)
        } catch (e) {
          reject(e)
        }
      }
      channel.onopen = async () => {
        try {
          let samples = 0
          for await (const frame of frames) {
            signal.throwIfAborted()
            samples += frame.length
            if (
              !(frame instanceof Int16Array) ||
              frame.length < 64 ||
              frame.length > 8192 ||
              samples > 480000
            )
              throw new RangeError('Invalid voice frame or utterance duration')
            if (channel.bufferedAmount > 192000) throw new Error('Voice input is arriving too fast')
            channel.send(new Int16Array(frame))
          }
          signal.throwIfAborted()
          if (!samples) throw new Error('No audio')
          sent = true
          channel.send('finish')
        } catch (e) {
          reject(e)
        }
      }
      void (async () => {
        const offer = await pc.createOffer()
        if (!offer.sdp) throw new Error('Missing local voice offer')
        await pc.setLocalDescription(offer)
        signal.throwIfAborted()
        offered = true
        const answer = await api.voice({ body: { id, sdp: offer.sdp }, signal })
        signal.throwIfAborted()
        await pc.setRemoteDescription({ type: 'answer', sdp: answer.sdp })
      })().catch(reject)
    })
  } finally {
    done.abort()
    pc.close()
    if (offered) await api.endVoice({ body: { id }, signal: AbortSignal.timeout(2500) }).catch(() => {})
  }
}
