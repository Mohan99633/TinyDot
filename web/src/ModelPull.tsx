import { useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { CircleAlert, Download, X } from 'lucide-react'
import { readNDJSON } from './streams'

type PullEvent = {
  stage: 'starting' | 'downloading' | 'verifying' | 'cached' | 'installed' | 'error' | 'heartbeat'
  model?: string
  received: number
  total: number
  error?: string
}

const manifestLimit = 64 * 1024

function describe(event: PullEvent): string {
  switch (event.stage) {
    case 'starting': return 'Preparing to download ' + event.model + '…'
    case 'downloading': return `${event.received.toLocaleString()} of ${event.total.toLocaleString()} bytes (${Math.floor(event.received * 100 / event.total)}%)`
    case 'verifying': return 'Verifying artifact SHA-256…'
    case 'cached': return 'Using verified cached artifact…'
    case 'installed': return 'Installed ' + event.model
    default: return ''
  }
}

export function ModelPull({ available, onInstalled }: { available: boolean; onInstalled: () => void }) {
  const [file, setFile] = useState<File | null>(null)
  return <section className="panel view-panel">
    <div className="panel-header"><h2>Pull a model</h2><Download size={18} /></div>
    <PullControls available={available} onInstalled={onInstalled} file={file}>
      {busy => <label>Model manifest<input type="file" accept=".json,application/json" disabled={busy}
        onChange={event => setFile(event.target.files?.[0] ?? null)} />
        <span className="muted">Choose a v1 JSON manifest with a pinned artifact URL and SHA-256.</span>
      </label>}
    </PullControls>
  </section>
}

type PullProps = {
  available: boolean
  file: File | null
  onInstalled: () => void
  children: (busy: boolean) => ReactNode
}

export function PullControls({ available, onInstalled, file, children }: PullProps) {
  const [progress, setProgress] = useState<PullEvent | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [stopped, setStopped] = useState(false)
  const active = useRef<AbortController | null>(null)

  useEffect(() => () => {
    active.current?.abort()
    active.current = null
  }, [])

  useEffect(() => {
    setProgress(null)
    setStopped(false)
    setError('')
  }, [file])

  async function start() {
    if (!available || !file || file.size > manifestLimit || active.current) return
    const controller = new AbortController()
    active.current = controller
    setBusy(true)
    setProgress(null)
    setStopped(false)
    setError('')
    try {
      const response = await fetch('/api/v1/models/pull', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: file,
        signal: controller.signal,
      })
      for await (const update of readNDJSON<PullEvent>(response, controller.signal)) {
        if (update.stage === 'error') throw new Error(update.error || 'Model pull failed')
        if (update.stage !== 'heartbeat') setProgress(update)
        if (update.stage === 'installed') {
          onInstalled()
          return
        }
      }
      throw new Error('The pull ended before installation was confirmed. Retry with the same manifest.')
    } catch (err) {
      if (active.current !== controller) return
      if (controller.signal.aborted) setStopped(true)
      else setError(err instanceof Error ? err.message : 'Model pull failed')
    } finally {
      if (active.current === controller) {
        active.current = null
        setBusy(false)
      }
    }
  }

  return <>
    <div className="generate-form">
      {children(busy)}
      {file && file.size > manifestLimit && <p className="notice" role="status">The manifest exceeds 64 KiB.</p>}
      <div className="form-actions">{busy ?
        <button type="button" className="button secondary" onClick={event => { event.preventDefault(); active.current?.abort() }}><X size={16} /> Cancel pull</button> :
        <button type="button" onClick={start} className="button primary" disabled={!available || !file || file.size > manifestLimit}><Download size={16} /> Pull model</button>}
      </div>
    </div>
    {progress?.stage === 'downloading' && busy && <div className="meter"><progress aria-label="Model download progress" max={progress.total} value={progress.received} /></div>}
    {progress && !error && !stopped && <p className="muted" role="status">{describe(progress)}</p>}
    {stopped && <p className="muted" role="status">Pull stopped. Use the same manifest to resume a partial download.</p>}
    {error && <p className="notice" role="status"><CircleAlert size={16} />{error}</p>}
  </>
}
