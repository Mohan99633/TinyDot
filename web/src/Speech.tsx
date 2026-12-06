import { useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { AudioLines, CircleAlert, Download, Play, X } from 'lucide-react'

export function Speech({ espeak, piper, compressed }: { espeak: boolean; piper: boolean; compressed: boolean }) {
  const available = espeak || piper
  const [choice, setModel] = useState('espeak-ng')
  const model = espeak && piper ? choice : piper ? 'piper-amy' : 'espeak-ng'

  const [text, setText] = useState('')
  const [voice, setVoice] = useState('en-us')
  const [preferredFormat, setFormat] = useState('wav')
  const format = compressed ? preferredFormat : 'wav'
  const [audio, setAudio] = useState<{ url: string; format: string } | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const active = useRef<AbortController | null>(null)
  const textBytes = new TextEncoder().encode(text).length

  useEffect(() => () => active.current?.abort(), [])
  useEffect(() => () => { if (audio) URL.revokeObjectURL(audio.url) }, [audio])

  async function speak(event: FormEvent) {
    event.preventDefault()
    if (active.current) return
    const controller = new AbortController()
    active.current = controller
    setError('')
    setAudio(null)
    setBusy(true)
    try {
      const result = await fetch('/api/v1/audio/speech', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ text, model, voice: model === 'piper-amy' ? 'amy' : voice, format }),
        signal: controller.signal,
      })
      if (!result.ok) {
        const payload = await result.json().catch(() => ({}))
        throw new Error(payload.error || 'Speech synthesis failed')
      }
      const blob = await result.blob()
      if (!controller.signal.aborted) setAudio({ url: URL.createObjectURL(blob), format })
    } catch (error) {
      setError(controller.signal.aborted ? 'Synthesis canceled.' : error instanceof Error ? error.message : 'Speech synthesis failed')
    } finally {
      if (active.current === controller) active.current = null
      setBusy(false)
    }
  }

  return <section className="panel view-panel">
    <div className="panel-header"><h2>Text to speech</h2><AudioLines size={19} /></div>
    {!available && <p className="notice" role="status"><CircleAlert size={16} />Configure eSpeak NG or Piper Amy and restart TinyDot to enable speech synthesis.</p>}
    <form className="generate-form" onSubmit={speak}>
      {piper && <label>Speech model<select value={model} onChange={event => setModel(event.target.value)} disabled={busy}>
        {espeak && <option value="espeak-ng">eSpeak NG</option>}
        <option value="piper-amy">Piper Amy (neural)</option>
      </select></label>}
      {model === 'espeak-ng' && <label>Voice<select value={voice} onChange={event => setVoice(event.target.value)} disabled={busy}>
        <option value="en-us">English (US)</option>
        <option value="en-gb">English (UK)</option>
      </select></label>}
      {compressed && <label>Audio format<select value={format} onChange={event => setFormat(event.target.value)} disabled={busy}>
        <option value="wav">WAV</option>
        <option value="mp3">MP3</option>
        <option value="flac">FLAC</option>
      </select></label>}
      <label>Text<textarea rows={5} maxLength={4096} value={text} onChange={event => setText(event.target.value)} placeholder="Enter the text you want to hear" required /><span className="muted">{textBytes} / 4096 bytes</span></label>
      <div className="form-actions">{busy ?
        <button type="button" className="button secondary" onClick={event => { event.preventDefault(); active.current?.abort() }}><X size={16} /> Cancel</button> :
        <button className="button primary" disabled={!available || !text.trim() || textBytes > 4096}><Play size={16} /> Synthesize</button>}
      </div>
    </form>
    {error && <p className="notice" role="status"><CircleAlert size={16} />{error}</p>}
    {audio && <div className="speech-result"><audio controls src={audio.url} aria-label="Synthesized speech" /><a className="button secondary" href={audio.url} download={`tinydot-speech.${audio.format}`}><Download size={16} /> Download {audio.format.toUpperCase()}</a></div>}
  </section>
}
