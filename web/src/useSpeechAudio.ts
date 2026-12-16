import { useEffect, useRef, useState } from 'react'

type SpeechRequest = { text: string; model: string; voice?: string; format: string }

export function useSpeechAudio() {
  const [audio, setAudio] = useState<{ url: string; format: string } | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const active = useRef<AbortController | null>(null)
  const audioURL = useRef<string | null>(null)

  useEffect(() => () => {
    active.current?.abort()
    active.current = null
    if (audioURL.current) URL.revokeObjectURL(audioURL.current)
    audioURL.current = null
  }, [])

  async function synthesize(request: SpeechRequest) {
    if (active.current) return
    const controller = new AbortController()
    active.current = controller
    if (audioURL.current) URL.revokeObjectURL(audioURL.current)
    audioURL.current = null
    setError('')
    setAudio(null)
    setBusy(true)
    try {
      const response = await fetch('/api/v1/audio/speech', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(request),
        signal: controller.signal,
      })
      if (!response.ok) {
        const payload = await response.json().catch(() => ({}))
        throw new Error(payload.error || 'Speech synthesis failed')
      }
      const blob = await response.blob()
      controller.signal.throwIfAborted()
      if (active.current === controller) {
        audioURL.current = URL.createObjectURL(blob)
        setAudio({ url: audioURL.current, format: request.format })
      }
    } catch (cause) {
      if (active.current === controller) {
        setError(controller.signal.aborted ? 'Synthesis canceled.' : cause instanceof Error ? cause.message : 'Speech synthesis failed')
      }
    } finally {
      if (active.current === controller) {
        active.current = null
        setBusy(false)
      }
    }
  }

  return { audio, error, busy, synthesize, cancel: () => active.current?.abort() }
}
