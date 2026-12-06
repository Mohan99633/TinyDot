import { useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { AudioLines, CircleAlert, Upload, X } from 'lucide-react'

const uploadLimit = 12 * 1024 * 1024

const mediaTypes: Record<string, string> = { wav: 'audio/wav', mp3: 'audio/mpeg', flac: 'audio/flac', ogg: 'audio/ogg', oga: 'audio/ogg', opus: 'audio/ogg' }

export function Transcription({ pocket, whisper, compressed }: { pocket: boolean; whisper: boolean; compressed: boolean }) {
  const available = pocket || whisper
  const [choice, setModel] = useState('pocketsphinx')
  const model = pocket && whisper ? choice : whisper ? 'whisper-tiny-en' : 'pocketsphinx'
  const [file, setFile] = useState<File | null>(null)
  const [transcript, setTranscript] = useState<string | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const active = useRef<AbortController | null>(null)
  const extension = file?.name.split('.').pop()?.toLowerCase() ?? ''
  const mediaType = Object.hasOwn(mediaTypes, extension) ? mediaTypes[extension] : undefined
  const supported = !!mediaType && (compressed || extension === 'wav')

  useEffect(() => () => { active.current?.abort() }, [])

  async function transcribe(event: FormEvent) {
    event.preventDefault()
    if (!available || !file || !mediaType || !supported || active.current || file.size > uploadLimit) return
    const controller = new AbortController()
    active.current = controller
    setBusy(true)
    setError('')
    setTranscript(null)
    try {
      const result = await fetch('/api/v1/audio/transcriptions?model=' + encodeURIComponent(model), {
        method: 'POST',
        headers: { 'Content-Type': mediaType },
        body: file,
        signal: controller.signal,
      })
      const payload = await result.json()
      if (!result.ok) throw new Error(payload.error || 'Transcription failed')
      setTranscript(payload.text)
    } catch (error) {
      setError(controller.signal.aborted ? 'Transcription canceled.' : error instanceof Error ? error.message : 'Transcription failed')
    } finally {
      if (active.current === controller) active.current = null
      setBusy(false)
    }
  }

  return <section className="panel view-panel">
    <div className="panel-header"><h2>Speech to text</h2><AudioLines size={19} /></div>
    {!available && <p className="notice" role="status"><CircleAlert size={16} />Configure PocketSphinx or Whisper tiny.en and restart TinyDot to enable transcription.</p>}
    <form className="generate-form" onSubmit={transcribe}>
      {whisper && <label>Transcription model<select value={model} onChange={event => setModel(event.target.value)} disabled={busy}>
        {pocket && <option value="pocketsphinx">PocketSphinx</option>}
        <option value="whisper-tiny-en">Whisper tiny.en</option>
      </select></label>}
      <label>English recording<input type="file" accept={compressed ? '.wav,.mp3,.flac,.ogg,.oga,.opus' : '.wav'} disabled={busy} onChange={event => {
        setFile(event.target.files?.[0] ?? null)
        setTranscript(null)
        setError('')
      }} />
        <span className="muted">{compressed ? 'PCM WAV, MP3, FLAC, or Ogg' : '16-bit PCM WAV'}. Up to 60 seconds and 12 MiB.</span>
      </label>
      {file && !supported && <p className="notice" role="status">{compressed ? 'Choose a supported audio file.' : 'Choose a PCM WAV file or configure FFmpeg for compressed audio.'}</p>}
      {file && file.size > uploadLimit && <p className="notice" role="status">The recording exceeds 12 MiB.</p>}
      <div className="form-actions">{busy ?
        <button type="button" className="button secondary" onClick={event => { event.preventDefault(); active.current?.abort() }}><X size={16} /> Cancel</button> :
        <button className="button primary" disabled={!available || !file || !supported || file.size > uploadLimit}><Upload size={16} /> Transcribe</button>}
      </div>
    </form>
    {error && <p className="notice" role="status"><CircleAlert size={16} />{error}</p>}
    {transcript !== null && <div className="response" role="status"><h3>Transcript</h3><p>{transcript || 'No speech recognized.'}</p></div>}
  </section>
}
