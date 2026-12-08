import { useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { CircleAlert, ScanText, X } from 'lucide-react'

const maxImageBytes = 8 * 1024 * 1024

export function OCR({ available }: { available: boolean }) {
  const [file, setFile] = useState<File | null>(null)
  const [text, setText] = useState<string | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const active = useRef<AbortController | null>(null)
  const name = file?.name.toLowerCase() ?? ''
  const mediaType = name.endsWith('.png') ? 'image/png' : /\.jpe?g$/.test(name) ? 'image/jpeg' : ''
  const validFile = !!file && !!mediaType && file.size > 0 && file.size <= maxImageBytes

  useEffect(() => () => { active.current?.abort() }, [])

  async function recognize(event: FormEvent) {
    event.preventDefault()
    if (!file || !validFile || !available || active.current) return
    const controller = new AbortController()
    active.current = controller
    setBusy(true)
    setText(null)
    setError('')
    try {
      const response = await fetch('/api/v1/ocr', {
        method: 'POST', headers: { 'Content-Type': mediaType }, body: file, signal: controller.signal,
      })
      const payload = await response.json()
      if (!response.ok) throw new Error(payload.error || 'Text recognition failed')
      setText(payload.text)
    } catch (cause) {
      setError(controller.signal.aborted ? 'Text recognition canceled.' : cause instanceof Error ? cause.message : 'Text recognition failed')
    } finally {
      if (active.current === controller) active.current = null
      setBusy(false)
    }
  }

  return <section className="panel view-panel">
    <div className="panel-header"><h2>Image to text</h2><ScanText size={19} /></div>
    {!available && <p className="notice" role="status"><CircleAlert size={16} />Configure Tesseract with English language data and restart TinyDot.</p>}
    <form className="generate-form" onSubmit={recognize}>
      <label>Image<input type="file" accept=".png,.jpg,.jpeg" disabled={busy} onChange={event => {
        setFile(event.target.files?.[0] ?? null)
        setText(null)
        setError('')
      }} />
        <span className="muted">English text in PNG or JPEG. Up to 8 MiB and 4,096 pixels per side.</span>
      </label>
      {file && !validFile && <p className="notice" role="status">Choose a nonempty PNG or JPEG up to 8 MiB.</p>}
      <div className="form-actions">{busy ?
        <button type="button" className="button secondary" onClick={event => { event.preventDefault(); active.current?.abort() }}><X size={16} /> Cancel</button> :
        <button type="submit" className="button primary" disabled={!available || !validFile}><ScanText size={16} /> Extract text</button>}
      </div>
    </form>
    {error && <p className="notice" role="status"><CircleAlert size={16} />{error}</p>}
    {text !== null && <div className="response" role="status"><h3>Recognized text</h3><p>{text || 'No text recognized.'}</p></div>}
  </section>
}
