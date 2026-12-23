import { useEffect, useMemo, useState } from 'react'
import { ArrowUpRight, Brain, Code, Feather, MessageSquare } from 'lucide-react'
import { PullControls } from './ModelPull'
import { size } from './size'

const starters = [
  { id: 'gemma-3-270m-it', label: 'Lightweight', icon: Feather },
  { id: 'qwen3-0.6b', label: 'Everyday chat', icon: MessageSquare },
  { id: 'qwen2.5-coder-1.5b-instruct', label: 'Coding', icon: Code },
  { id: 'deepseek-r1-distill-qwen-1.5b', label: 'Reasoning', icon: Brain },
]

function normalize(text: string) {
  return text.toLowerCase().replace(/[\s._:/-]+/g, '')
}

type Entry = {
  category: string
  upstream: string
  manifest: {
    id: string
    name: string
    license: string
    quantization: string
    source: string
    artifact: { bytes: number }
  }
}

type Props = { available: boolean; installed: { id: string }[]; onInstalled: () => void }

export function Catalog({ available, installed, onInstalled }: Props) {
  const [entries, setEntries] = useState<Entry[]>([])
  const [failed, setFailed] = useState(false)
  const [query, setQuery] = useState('')
  const [category, setCategory] = useState('')
  const [id, setID] = useState('')

  useEffect(() => {
    if (!available) return
    const controller = new AbortController()
    setFailed(false)
    fetch('/api/v1/catalog', { signal: controller.signal }).then(async response => {
      if (!response.ok) throw new Error()
      const rows: Entry[] = await response.json()
      setEntries(rows.sort((a, b) => a.manifest.artifact.bytes - b.manifest.artifact.bytes))
    }).catch(() => { if (!controller.signal.aborted) setFailed(true) })
    return () => controller.abort()
  }, [available])

  const categories = [...new Set(entries.map(entry => entry.category))].sort()
  const search = normalize(query)
  const matches = entries.filter(entry => (!category || category === entry.category) &&
    (normalize(entry.upstream).includes(search) || normalize(entry.manifest.id).includes(search)))
  const selected = matches.find(entry => entry.manifest.id === id)
  const model = selected?.manifest
  const present = installed.some(row => row.id === model?.id)
  const file = useMemo(() => model ? new File([JSON.stringify(model)], model.id + '.json') : null, [model])

  return <section className="panel view-panel catalog">
    <div className="panel-header">
      <h2>Chat model catalog</h2>
      <span className="muted" role="status">{matches.length} of {entries.length} models</span>
    </div>
    {failed ? <p className="notice">Could not load the local catalog. Reopen Model hub to retry.</p> :
      <PullControls available={available && !present} file={file} onInstalled={onInstalled}>
        {busy => <>
          {!category && !search && <div className="catalog-picks" role="group" aria-label="Quick picks">
            {starters.map(({ id: pick, label, icon: Icon }) => {
              const entry = entries.find(row => row.manifest.id === pick)
              return entry && <button key={pick} type="button" disabled={busy} aria-pressed={id === pick}
                onClick={() => setID(pick)}>
                <strong><Icon size={16} />{label}</strong>
                <span>{entry.manifest.name}</span>
                <small>{size(entry.manifest.artifact.bytes)}</small>
              </button>
            })}
          </div>}
          <div className="catalog-filters">
            <label>Filter catalog
              <input type="search" placeholder="Model or publisher" value={query} disabled={busy}
                onChange={event => { setQuery(event.target.value); setID('') }} />
            </label>
            <label>Category
              <select value={category} disabled={busy} onChange={event => { setCategory(event.target.value); setID('') }}>
                <option value="">All categories</option>
                {categories.map(name => <option key={name}>{name}</option>)}
              </select>
            </label>
          </div>
          <label>Catalog model
            <select disabled={busy || !matches.length} value={id} onChange={event => setID(event.target.value)}>
              <option value="">{matches.length ? 'Choose a model · smallest first' : 'No matching models'}</option>
              {matches.map(({ manifest }) => <option key={manifest.id} value={manifest.id}>
                {manifest.name} · {size(manifest.artifact.bytes)}
              </option>)}
            </select>
          </label>
          {selected && model ? <div className="catalog-detail">
            <strong>{model.id}</strong>
            <span>{selected.upstream.split('/')[0]} · {selected.category} · {model.quantization} · {model.license}</span>
            <div>
              <a href={'https://huggingface.co/' + selected.upstream} target="_blank" rel="noreferrer">Model card <ArrowUpRight size={14} /></a>
              <a href={model.source} target="_blank" rel="noreferrer">GGUF source <ArrowUpRight size={14} /></a>
            </div>
            {present && <span>This ID is already installed. Choose it in Chat.</span>}
          </div> : <p className="muted">Browse offline. Pulling a model downloads its GGUF from Hugging Face and verifies the checksum.</p>}
        </>}
      </PullControls>}
  </section>
}
