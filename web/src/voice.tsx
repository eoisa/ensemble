import { Volume2 } from 'lucide-react'
export function Speak({ text }: { text: string }) {
  if (!('speechSynthesis' in window)) return null
  const local = speechSynthesis.getVoices().find((v) => v.localService && v.lang.startsWith('en'))
  if (!local) return null
  return (
    <button
      className="plain"
      onClick={() => {
        if (speechSynthesis.speaking) {
          speechSynthesis.cancel()
          return
        }
        const u = new SpeechSynthesisUtterance(text)
        u.voice = local
        speechSynthesis.speak(u)
      }}
    >
      <Volume2 size={14} />
      Read aloud
    </button>
  )
}
export function Dictation(_props: { enabled: boolean; accept: (s: string) => void }) {
  return null
}
