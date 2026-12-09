import { useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { CircleAlert, Image, X } from 'lucide-react'

const maxImageBytes = 4 * 1024 * 1024
const maxPromptBytes = 1024
const encoder = new TextEncoder()

type VisionModel = { id: string; name: string }

function encodeImage(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => {
      const data = reader.result
      if (typeof data !== 'string' || !data.includes(',')) {
        reject(new Error('Could not read the selected image.'))
        return
      }
      resolve(data.slice(data.indexOf(',') + 1))
    }
    reader.onerror = () => reject(new Error('Could not read the selected image.'))
    reader.readAsDataURL(file)
  })
}

export function Vision({ models, available, onModels }: {
  models?: VisionModel[]
  available?: boolean
  onModels: () => void
}) {
  const [selection, setSelection] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const [prompt, setPrompt] = useState('')
  const [answer, setAnswer] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const request = useRef<AbortController | null>(null)
  const model = models?.find(item => item.id === selection) ?? models?.[0]
  const validFile = !!file && /\.(png|jpe?g)$/i.test(file.name) && file.size > 0 && file.size <= maxImageBytes
  const promptBytes = encoder.encode(prompt).length
  const canAsk = !!available && !!model && validFile && !!prompt.trim() && promptBytes <= maxPromptBytes

  useEffect(() => () => {
    request.current?.abort()
    request.current = null
  }, [])

  function clearAnswer() {
    setAnswer('')
    setError('')
  }

  async function ask(event: FormEvent) {
    event.preventDefault()
    if (!canAsk || !model || !file || request.current) return
    const controller = new AbortController()
    request.current = controller
    setBusy(true)
    clearAnswer()
    try {
      const image = await encodeImage(file)
      controller.signal.throwIfAborted()
      const response = await fetch('/api/v1/vision', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ model: model.id, prompt, image }),
        signal: controller.signal,
      })
      const payload = await response.json().catch(() => ({}))
      controller.signal.throwIfAborted()
      if (!response.ok) throw new Error(payload.error || 'Image question failed (' + response.status + ')')
      if (typeof payload.text !== 'string' || !payload.text.trim()) throw new Error('The vision model returned an empty answer.')
      setAnswer(payload.text)
    } catch (cause) {
      if (request.current === controller) {
        setError(controller.signal.aborted ? 'Image question canceled.' : cause instanceof Error ? cause.message : 'Image question failed.')
      }
    } finally {
      if (request.current === controller) {
        request.current = null
        setBusy(false)
      }
    }
  }

  return <section className="panel view-panel">
    <div className="panel-header"><h2>Ask about an image</h2><Image size={19} /></div>
    {available === false && <p className="notice" role="status"><CircleAlert size={16} />Set TINYDOT_LLAMA_MTMD to the llama-mtmd-cli executable and restart TinyDot.</p>}
    {models?.length === 0 && <p className="notice" role="status"><CircleAlert size={16} />Install a vision-language model with its projector.</p>}
    {models?.length === 0 && <button type="button" className="button secondary" onClick={onModels}>Open installed models</button>}
    <form className="generate-form" onSubmit={ask}>
      <label>Vision model<select value={model?.id ?? ''} disabled={!model || busy} onChange={event => {
        setSelection(event.target.value)
        clearAnswer()
      }}>
        {!model && <option value="">{models ? 'No vision models installed' : 'Model inventory unavailable'}</option>}
        {models?.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}
      </select></label>
      <label>Image<input type="file" accept=".png,.jpg,.jpeg" disabled={busy} onChange={event => {
        setFile(event.target.files?.[0] ?? null)
        clearAnswer()
      }} />
        <span className="muted">PNG or JPEG up to 4 MiB and 1,024 pixels per side.</span>
      </label>
      {file && !validFile && <p className="notice" role="status">Choose a nonempty PNG or JPEG up to 4 MiB.</p>}
      <label>Question<textarea rows={3} value={prompt} maxLength={maxPromptBytes} disabled={busy} required
        onChange={event => { setPrompt(event.target.value); clearAnswer() }} placeholder="What is in this image?" /></label>
      {promptBytes > maxPromptBytes && <p className="notice" role="status">Shorten the question to 1,024 UTF-8 bytes.</p>}
      <div className="form-actions">
        {busy ? <button type="button" className="button secondary" onClick={event => {
          event.preventDefault()
          request.current?.abort()
        }}><X size={16} /> Cancel</button> : <button type="submit" className="button primary" disabled={!canAsk}><Image size={16} /> Ask image</button>}
      </div>
    </form>
    {busy && <p className="muted" role="status">Analyzing image…</p>}
    {error && <p className="notice" role="status"><CircleAlert size={16} />{error}</p>}
    {answer && <div className="response" role="status"><h3>Answer</h3><p>{answer}</p></div>}
  </section>
}
