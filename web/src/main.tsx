import { useEffect, useRef, useState } from 'react'
import type { FormEvent, ReactNode } from 'react'
import { Activity, ArrowRight, ArrowUpRight, AudioLines, Box, Check, ChevronRight, CircleAlert, Cpu, Database, GitBranch, Globe2, HardDrive, Image, LayoutGrid, MemoryStick, MessageSquare, Moon, Play, RefreshCw, ScanText, Search, Sun, Terminal, X } from 'lucide-react'
import { createRoot } from 'react-dom/client'
import { Chat } from './Chat'
import { Speech } from './Speech'
import { Transcription } from './Transcription'
import { ModelPull } from './ModelPull'
import { OCR } from './OCR'
import { Vision } from './Vision'
import { Pipelines } from './Pipelines'
import { readNDJSON } from './streams'
import './style.css'

type GenerationEvent = { stage: 'starting' | 'heartbeat' | 'delta' | 'completed' | 'error'; text?: string; error?: string }

type View = 'Overview' | 'Installed models' | 'Model hub' | 'Generate' | 'Chat' | 'Speech' | 'OCR' | 'Vision' | 'Pipelines'
type Health = { status: string; version: string; inferenceAvailable: boolean; ocrAvailable?: boolean; visionAvailable?: boolean; embeddingsAvailable?: boolean; rerankingAvailable?: boolean; speechAvailable?: boolean; espeakSpeechAvailable?: boolean; piperSpeechAvailable?: boolean; compressedSpeechAvailable?: boolean; transcriptionAvailable?: boolean; pocketSphinxAvailable?: boolean; whisperAvailable?: boolean; compressedAudioAvailable?: boolean }
type Hardware = {
  os: string; architecture: string; logicalCpus: number; runtimeThreads: number; cpuModel?: string;
  memoryTotal?: number; memoryAvailable?: number; diskAvailable?: number; acceleratorStatus: string;
  acceleratorDevices?: { path: string; vendor?: string; driver?: string }[]
}
type Model = { id: string; name: string; license: string; quantization: string; task: 'text-generation' | 'embeddings' | 'reranking' | 'vision-language'; chatTemplate?: 'chatml' | 'llama3' | ''; artifact: { bytes: number }; projector?: { bytes: number } }
type HubModel = { id: string; pipeline_tag?: string; downloads?: number }

const navigation = [
  { name: 'Overview', icon: LayoutGrid },
  { name: 'Installed models', icon: Box },
  { name: 'Model hub', icon: Globe2 },
  { name: 'Generate', icon: Terminal },
  { name: 'Chat', icon: MessageSquare },
  { name: 'Speech', icon: AudioLines },
  { name: 'OCR', icon: ScanText },
  { name: 'Vision', icon: Image },
  { name: 'Pipelines', icon: GitBranch },
] as const

async function api<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch('/api/v1/' + path, init)
  if (!response.ok) {
    const body = await response.json().catch(() => ({}))
    throw new Error(body.error || 'Request failed (' + response.status + ')')
  }
  return await response.json() as T
}

function size(bytes?: number) {
  if (bytes === undefined) return 'Unavailable'
  if (bytes === 0) return '0 B'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  const exponent = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  return (bytes / 1024 ** exponent).toLocaleString(undefined, { maximumFractionDigits: 1 }) + ' ' + units[exponent]
}

function App() {
  const [view, setView] = useState<View>('Overview')
  const [theme, setTheme] = useState(() => localStorage.getItem('tinydot-theme') === 'dark' ? 'dark' : 'light')
  const [health, setHealth] = useState<Health>()
  const [hardware, setHardware] = useState<Hardware>()
  const [models, setModels] = useState<Model[]>()
  const [runtimeError, setRuntimeError] = useState('')
  const [loading, setLoading] = useState(true)
  const [query, setQuery] = useState('')
  const [results, setResults] = useState<HubModel[]>()
  const [searching, setSearching] = useState(false)
  const [searchError, setSearchError] = useState('')
  const [selected, setSelected] = useState('')
  const [prompt, setPrompt] = useState('')
  const [output, setOutput] = useState('')
  const [generationError, setGenerationError] = useState('')
  const [generating, setGenerating] = useState(false)
  const [copied, setCopied] = useState(false)
  const activeGeneration = useRef<AbortController | null>(null)
  const textModels = models?.filter(model => model.task === 'text-generation') ?? []

  async function refresh(signal?: AbortSignal) {
    setLoading(true)
    try {
      const [nextHealth, nextHardware, nextModels] = await Promise.all([
        api<Health>('health', { signal }), api<Hardware>('hardware', { signal }), api<Model[]>('models', { signal }),
      ])
      setHealth(nextHealth)
      setHardware(nextHardware)
      setModels(nextModels)
      setRuntimeError('')
      const generative = nextModels.filter(model => model.task === 'text-generation')
      setSelected(current => generative.some(model => model.id === current) ? current : generative[0]?.id || '')
    } catch (error) {
      if (signal?.aborted) return
      setHealth(undefined)
      setRuntimeError(error instanceof Error ? error.message : 'Could not connect to TinyDot')
    } finally {
      if (!signal?.aborted) setLoading(false)
    }
  }

  useEffect(() => {
    const controller = new AbortController()
    void refresh(controller.signal)
    return () => controller.abort()
  }, [])

  useEffect(() => {
    document.documentElement.dataset.theme = theme
    localStorage.setItem('tinydot-theme', theme)
  }, [theme])

  async function search(event: FormEvent) {
    event.preventDefault()
    setSearching(true)
    setSearchError('')
    setResults(undefined)
    try {
      setResults(await api<HubModel[]>('registry/search?q=' + encodeURIComponent(query.trim())))
    } catch (error) {
      setSearchError(error instanceof Error ? error.message : 'Search failed')
    } finally {
      setSearching(false)
    }
  }

  async function generate(event: FormEvent) {
    event.preventDefault()
    if (activeGeneration.current) return
    const controller = new AbortController()
    activeGeneration.current = controller
    setGenerationError('')
    setOutput('')
    setGenerating(true)
    try {
      const response = await fetch('/api/v1/generate/stream', {
        signal: controller.signal,
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ model: selected, prompt, maxTokens: 128 }),
      })
      for await (const event of readNDJSON<GenerationEvent>(response, controller.signal)) {
        if (event.stage === 'delta' && event.text) {
          setOutput(previous => previous + event.text)
        } else if (event.stage === 'completed') {
          setOutput(event.text ?? '')
          return
        } else if (event.stage === 'error') {
          throw new Error(event.error || 'Generation failed')
        }
      }
      throw new Error('Generation ended before a complete response was received.')
    } catch (error) {
      setGenerationError(controller.signal.aborted ? 'Generation canceled.' : error instanceof Error ? error.message : 'Generation failed')
    } finally {
      activeGeneration.current = null
      setGenerating(false)
    }
  }

  async function copyCommand() {
    if (!navigator.clipboard) return
    try {
      await navigator.clipboard.writeText('tinydot import model.json model.gguf')
      setCopied(true)
    } catch {
      setCopied(false)
    }
  }

  const memoryUsed = hardware?.memoryTotal !== undefined && hardware.memoryAvailable !== undefined
    ? Math.max(0, hardware.memoryTotal - hardware.memoryAvailable) / hardware.memoryTotal * 100 : undefined

  function notice(message: string) {
    return <p className="notice" role="status"><CircleAlert size={16} />{message}</p>
  }

  function modelPanel() {
    if (!models) return <p className="muted">{loading ? 'Loading models…' : 'Model inventory unavailable.'}</p>
    if (models.length === 0) return <div className="empty">
      <div className="empty-icon"><Box size={25} strokeWidth={1.5} /></div>
      <h3>No models installed</h3>
      <p>Import a verified GGUF model to run it on this machine.</p>
      <button className="button secondary" onClick={() => setView('Model hub')}><Search size={16} /> Explore Model Hub <ArrowRight size={15} /></button>
    </div>
    return <ul className="model-list">{models.map(model => <li key={model.id}>
      <div className="list-icon"><Box size={19} /></div>
      <div><strong>{model.name}</strong><small>{model.quantization} · {model.license} · {size(model.artifact.bytes + (model.projector?.bytes ?? 0))}{model.task === 'embeddings' && ' · Embeddings'}{model.task === 'reranking' && ' · Reranking'}{model.task === 'vision-language' && ' · Vision'}</small></div>
      {model.task === 'text-generation' && <button className="button secondary" onClick={() => { setSelected(model.id); setView('Generate') }}>Run <ArrowRight size={14} /></button>}
    </li>)}</ul>
  }

  return <div className="shell">
    <aside className="sidebar">
      <div className="brand"><span className="brand-mark"><i /></span><span>TinyDot<span className="brand-period">.</span></span></div>
      <nav aria-label="Workspace">
        {navigation.map(({ name, icon: Icon }) => <button key={name} className={'nav-item ' + (view === name ? 'active' : '')} onClick={() => setView(name)} aria-current={view === name ? 'page' : undefined}>
          <Icon size={19} strokeWidth={1.8} /><span>{name}</span>{view === name && <ChevronRight className="nav-chevron" size={15} />}
        </button>)}
      </nav>
      <div className="sidebar-foot"><div className="status-dot" data-ready={!!health} /><div><strong>Local runtime</strong><small>{health?.version || (loading ? 'Connecting…' : 'Disconnected')}</small></div></div>
    </aside>
    <main>
      <header className="topbar"><span>TinyDot <ChevronRight size={14} /> <strong>{view}</strong></span><div className="tools">
        <button title="Refresh runtime data" aria-label="Refresh runtime data" onClick={() => void refresh()} disabled={loading}><RefreshCw size={17} /></button>
        <button title="Toggle color theme" aria-label="Toggle color theme" onClick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}>{theme === 'dark' ? <Sun size={18} /> : <Moon size={18} />}</button>
      </div></header>
      <div className="content">
        <h1>{view}</h1>
        {runtimeError && notice('Runtime connection failed. ' + runtimeError)}
        {view === 'Overview' && <>
          <section className="hero" aria-label="Runtime status">
            <div className="hero-orbit" aria-hidden="true"><div /><div /><div /><i /></div>
            <div className="hero-content">
              <div className="health"><span className="status-dot" data-ready={!!health} />{health ? 'Runtime online' : loading ? 'Connecting to runtime' : 'Runtime offline'}</div>
              <h2>All AI. All Local.</h2>
              <p>Your models and hardware, managed on this machine.</p>
              <button className="button primary" onClick={() => setView('Model hub')}>Explore models <ArrowRight size={17} /></button>
            </div>
          </section>
          <div className="stats" aria-label="Hardware and model inventory">
            <Stat icon={<Cpu size={19} />} label="CPU threads" value={hardware ? String(hardware.runtimeThreads) : '—'} detail={hardware ? hardware.architecture + ' · ' + hardware.logicalCpus + ' visible' : 'Awaiting hardware data'} />
            <Stat icon={<MemoryStick size={19} />} label="Available memory" value={hardware ? size(hardware.memoryAvailable) : '—'} detail={hardware?.memoryTotal ? 'of ' + size(hardware.memoryTotal) + ' total' : 'RAM capacity'} />
            <Stat icon={<HardDrive size={19} />} label="Free storage" value={hardware ? size(hardware.diskAvailable) : '—'} detail="Model storage volume" />
            <Stat icon={<Box size={19} />} label="Installed models" value={models ? String(models.length) : '—'} detail="Verified local artifacts" />
          </div>
          <div className="overview-grid">
            <section className="panel"><div className="panel-header"><h2>Installed models</h2><button className="text-button" onClick={() => setView('Installed models')}>View all <ArrowUpRight size={15} /></button></div>{modelPanel()}</section>
            <section className="panel machine"><div className="panel-header"><h2>This machine</h2><Activity size={18} /></div>
              <dl><div><dt><Cpu size={17} /> Platform</dt><dd>{hardware ? hardware.os + ' / ' + hardware.architecture : '—'}</dd></div>
                <div><dt><Database size={17} /> Accelerator</dt><dd>
                  {hardware?.acceleratorStatus || '—'}
                  {!!hardware?.acceleratorDevices?.length && <ul className="accelerator-devices">
                    {hardware.acceleratorDevices.map(device => <li key={device.path}>
                      <code>{device.path}</code>
                      {(device.vendor || device.driver) && <span> · {[device.vendor, device.driver].filter(Boolean).join(' · ')}</span>}
                    </li>)}
                  </ul>}
                </dd></div>
                <div><dt><Terminal size={17} /> Text backend</dt><dd>{health ? health.inferenceAvailable ? 'llama.cpp configured' : 'Not configured' : '—'}</dd></div></dl>
              {memoryUsed !== undefined && <div className="meter"><div><span>Memory in use</span><strong>{Math.round(memoryUsed)}%</strong></div><progress aria-label="Memory in use" max={100} value={memoryUsed} /></div>}
            </section>
          </div>
        </>}
        {view === 'Installed models' && <>
          <section className="panel view-panel"><div className="panel-header"><h2>Model inventory</h2><Box size={18} /></div>{modelPanel()}</section>
          <ModelPull available={!!health} onInstalled={() => void refresh()} />
          <section className="panel action-panel"><div><h2>Import a local model</h2><p>Use a v1 model manifest with the artifact size and SHA-256.</p><code>tinydot import model.json model.gguf</code></div>
            {navigator.clipboard && <button className="button secondary" onClick={() => void copyCommand()}>{copied ? <Check size={16} /> : <Terminal size={16} />}{copied ? 'Copied' : 'Copy command'}</button>}
          </section>
        </>}
        {view === 'Model hub' && <section className="panel view-panel">
          <div className="panel-header"><h2>Search Hugging Face</h2><Globe2 size={18} /></div>
          <p className="muted">Search public model metadata. Compatibility and licenses must be verified before importing.</p>
          <form className="search-form" onSubmit={search}><label className="field"><Search size={18} /><input aria-label="Model search" placeholder="Search by model name" value={query} onChange={e => setQuery(e.target.value)} minLength={2} maxLength={128} required /></label>
            <button className="button primary" disabled={searching}>{searching ? 'Searching…' : 'Search'}</button></form>
          {searchError && notice(searchError)}
          {results && (results.length ? <ul className="model-list">{results.map(model => <li key={model.id}>
            <div className="list-icon"><Box size={18} /></div><div><strong>{model.id}</strong><small>{model.pipeline_tag || 'Task unspecified'}{model.downloads !== undefined ? ' · ' + model.downloads.toLocaleString() + ' downloads' : ''}</small></div>
            <a className="button secondary" href={'https://huggingface.co/' + model.id.split('/').map(encodeURIComponent).join('/')} target="_blank" rel="noreferrer">Model card <ArrowUpRight size={15} /></a>
          </li>)}</ul> : <p className="muted" role="status">No matching models.</p>)}
        </section>}
        <div hidden={view !== 'Chat'}><Chat models={models} ready={!!health?.inferenceAvailable} onModels={() => setView('Installed models')} /></div>
        {view === 'Speech' && <><Speech espeak={!!(health?.espeakSpeechAvailable ?? health?.speechAvailable)} piper={!!health?.piperSpeechAvailable} compressed={!!health?.compressedSpeechAvailable} /><Transcription pocket={!!(health?.pocketSphinxAvailable ?? health?.transcriptionAvailable)} whisper={!!health?.whisperAvailable} compressed={!!health?.compressedAudioAvailable} /></>}
        {view === 'OCR' && <OCR available={!!health?.ocrAvailable} />}
        {view === 'Vision' && <Vision available={health ? !!health.visionAvailable : undefined}
          models={models?.filter(model => model.task === 'vision-language')} onModels={() => setView('Installed models')} />}
        {view === 'Pipelines' && <Pipelines available={health ? !!(health.embeddingsAvailable && health.rerankingAvailable) : undefined}
          embeddings={models?.filter(model => model.task === 'embeddings') ?? []}
          rerankers={models?.filter(model => model.task === 'reranking') ?? []}
          chatModels={textModels.filter(model => !!model.chatTemplate)} chatAvailable={health?.inferenceAvailable}
          ocrAvailable={health?.ocrAvailable} pocket={!!health?.pocketSphinxAvailable} whisper={!!health?.whisperAvailable}
          compressedAudio={!!health?.compressedAudioAvailable}
          speechModel={(health?.espeakSpeechAvailable ?? health?.speechAvailable) ? 'espeak-ng' : health?.piperSpeechAvailable ? 'piper-amy' : undefined}
          onModels={() => setView('Installed models')} />}
        {view === 'Generate' && <section className="panel view-panel">
          <div className="panel-header"><h2>Text generation</h2><Terminal size={19} /></div>
          {textModels.length === 0 && notice('Import a text-generation model to start generating.')}
          {health && !health.inferenceAvailable && notice('Configure a trusted llama-completion executable to enable generation.')}
          <form className="generate-form" onSubmit={generate}>
            <label>Model<select value={selected} onChange={event => setSelected(event.target.value)} disabled={textModels.length === 0 || generating}>
              {textModels.length === 0 && <option value="">No text-generation models installed</option>}
              {textModels.map(model => <option key={model.id} value={model.id}>{model.name}</option>)}</select></label>
            <label>Prompt<textarea value={prompt} onChange={event => setPrompt(event.target.value)} maxLength={8192} rows={5} placeholder="Enter a prompt" required /></label>
            <div className="form-actions">{generating ? <button type="button" className="button secondary" onClick={event => { event.preventDefault(); activeGeneration.current?.abort() }}><X size={16} /> Cancel</button> :
              <button type="submit" className="button primary" disabled={!selected || !health?.inferenceAvailable || !prompt.trim()}><Play size={16} /> Generate</button>}</div>
          </form>
          {generationError && notice(generationError)}
          {output && <div className="response" role="status" aria-busy={generating}><h3>Response</h3><p>{output}</p></div>}
        </section>}
        <footer><span><span className="footer-dot" /> TinyDot</span><span>All AI. All Local.</span></footer>
      </div>
    </main>
  </div>
}

function Stat({ icon, label, value, detail }: { icon: ReactNode; label: string; value: string; detail: string }) {
  return <section className="stat"><div className="stat-label">{icon}<h2>{label}</h2></div><strong>{value}</strong><p>{detail}</p></section>
}

createRoot(document.getElementById('root')!).render(<App />)
