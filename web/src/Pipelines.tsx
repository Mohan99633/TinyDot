import { useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { ArrowRight, CircleAlert, Download, GitBranch, Play, Plus, X } from 'lucide-react'

type Pipeline = {
  schemaVersion: 1; id: string; task: 'retrieval'; embeddingModel: string; rerankingModel: string
  candidateCount: number; topN: number; answerModel?: string
}
type ModelOption = { id: string; name: string }
type Match = { index: number; embeddingScore: number; relevanceScore: number }
type Answer = { model: string; status: 'cited' | 'insufficient_context' | 'unverified'; text?: string; citations?: number[] }
type RunResult = { documents: string[]; matches: Match[]; answer?: Answer }
type Operation = 'save' | 'run' | 'delete'

const endpoint = '/api/v1/pipelines'
const encoder = new TextEncoder()

async function pipelineRequest<T>(path: string, signal: AbortSignal, method = 'GET', body?: object): Promise<T> {
  const response = await fetch(endpoint + path, {
    method, signal,
    ...(body && { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
  })
  if (response.status === 204) return undefined as T
  const payload = await response.json().catch(() => null)
  signal.throwIfAborted()
  if (!response.ok) throw new Error(payload?.error || 'Pipeline request failed (' + response.status + ')')
  return payload as T
}

export function Pipelines({ embeddings, rerankers, chatModels, available, chatAvailable }: {
  embeddings: ModelOption[]; rerankers: ModelOption[]; chatModels: ModelOption[]; available?: boolean; chatAvailable?: boolean
}) {
  const [definitions, setDefinitions] = useState<Pipeline[]>()
  const [listError, setListError] = useState('')
  const [reload, setReload] = useState(0)
  const [selected, setSelected] = useState('')
  const [id, setID] = useState('')
  const [embedding, setEmbedding] = useState('')
  const [reranker, setReranker] = useState('')
  const [answerModel, setAnswerModel] = useState('')
  const [candidateCount, setCandidateCount] = useState('8')
  const [topN, setTopN] = useState('3')
  const [query, setQuery] = useState('')
  const [passages, setPassages] = useState('')
  const [result, setResult] = useState<RunResult>()
  const [error, setError] = useState<{ operation: Operation; message: string }>()
  const [savedMessage, setSavedMessage] = useState('')
  const [busy, setBusy] = useState<Operation>()
  const [confirmDelete, setConfirmDelete] = useState(false)
  const active = useRef<AbortController | null>(null)

  const definition = definitions?.find(item => item.id === selected) ?? definitions?.[0]
  const embeddingModel = embeddings.find(item => item.id === embedding)?.id ?? embeddings[0]?.id
  const rerankingModel = rerankers.find(item => item.id === reranker)?.id ?? rerankers[0]?.id
  const selectedAnswerModel = chatModels.some(item => item.id === answerModel) ? answerModel : ''
  const documents = passages.split(/\r?\n/).map(text => text.trim()).filter(Boolean)
  const validInput = !!query.trim() && encoder.encode(query).length <= 512 &&
    documents.length > 0 && documents.length <= 15 && documents.every(text => encoder.encode(text).length <= 1536)
  const modelsInstalled = !!definition && embeddings.some(item => item.id === definition.embeddingModel) &&
    rerankers.some(item => item.id === definition.rerankingModel)
  const answerReady = !definition?.answerModel || (!!chatAvailable && chatModels.some(item => item.id === definition.answerModel))
  const selectedPath = definition ? '/' + encodeURIComponent(definition.id) : ''

  useEffect(() => {
    const controller = new AbortController()
    setListError('')
    void pipelineRequest<Pipeline[]>('', controller.signal).then(setDefinitions).catch(cause => {
      if (!controller.signal.aborted) setListError(cause instanceof Error ? cause.message : 'Could not load saved pipelines.')
    })
    return () => controller.abort()
  }, [reload])
  useEffect(() => () => {
    active.current?.abort()
    active.current = null
  }, [])

  async function perform(operation: Operation, action: (signal: AbortSignal) => Promise<void>) {
    if (active.current) return
    const controller = new AbortController()
    active.current = controller
    setBusy(operation)
    setError(undefined)
    try {
      await action(controller.signal)
    } catch (cause) {
      if (active.current === controller) {
        const message = controller.signal.aborted ? 'Pipeline run canceled.' : cause instanceof Error ? cause.message : 'Pipeline request failed.'
        setError({ operation, message })
      }
    } finally {
      if (active.current === controller) {
        active.current = null
        setBusy(undefined)
      }
    }
  }

  function save(event: FormEvent) {
    event.preventDefault()
    if (!embeddingModel || !rerankingModel || !definitions || active.current) return
    setConfirmDelete(false)
    setSavedMessage('')
    void perform('save', async signal => {
      const saved = await pipelineRequest<Pipeline>('', signal, 'POST', {
        schemaVersion: 1, id, task: 'retrieval', embeddingModel, rerankingModel,
        candidateCount: Number(candidateCount), topN: Number(topN),
        ...(selectedAnswerModel && { answerModel: selectedAnswerModel }),
      })
      signal.throwIfAborted()
      setDefinitions(items => [...(items ?? []).filter(item => item.id !== saved.id), saved].sort((a, b) => a.id < b.id ? -1 : a.id > b.id ? 1 : 0))
      setSelected(saved.id)
      setID('')
      setResult(undefined)
      setSavedMessage('Saved ' + saved.id + '.')
    })
  }

  function run(event: FormEvent) {
    event.preventDefault()
    if (!definition || !available || !modelsInstalled || !answerReady || !validInput || active.current) return
    setResult(undefined)
    setConfirmDelete(false)
    void perform('run', async signal => {
      const response = await pipelineRequest<{ results: Match[]; answer?: Answer }>(selectedPath + '/run', signal, 'POST', { query, documents })
      signal.throwIfAborted()
      setResult({ documents, matches: response.results, answer: response.answer })
    })
  }

  function remove() {
    if (!definition || active.current) return
    void perform('delete', async signal => {
      await pipelineRequest<void>(selectedPath, signal, 'DELETE')
      signal.throwIfAborted()
      setDefinitions(items => items?.filter(item => item.id !== definition.id))
      setSelected('')
      setConfirmDelete(false)
      setResult(undefined)
      setSavedMessage('')
    })
  }

  return <>
    <section className="panel view-panel">
      <div className="panel-header"><h2>Run retrieval</h2><GitBranch size={19} /></div>
      {listError && <p className="notice" role="status"><CircleAlert size={16} />{listError}
        <button type="button" className="button secondary" onClick={() => setReload(value => value + 1)}>Retry</button></p>}
      {!definitions && !listError && <p className="notice" role="status">Loading saved pipelines…</p>}
      {definitions?.length === 0 && <p className="notice">Create a pipeline to rank passages by relevance.</p>}
      {definition && <form className="generate-form" onSubmit={run}>
        <label>Saved pipeline<select value={definition.id} disabled={!!busy} onChange={event => {
          setSelected(event.target.value)
          setResult(undefined)
          setError(undefined)
          setConfirmDelete(false)
        }}>{definitions?.map(item => <option key={item.id} value={item.id}>{item.id}</option>)}</select></label>
        <div className={definition.answerModel ? "pipeline-stages with-answer" : "pipeline-stages"} aria-label="Pipeline stages">
          <span><small>Embed and shortlist</small><strong>{definition.embeddingModel}</strong></span>
          <ArrowRight size={16} aria-hidden="true" />
          <span><small>Rerank</small><strong>{definition.rerankingModel}</strong></span>
          {definition.answerModel && <><ArrowRight size={16} aria-hidden="true" /><span><small>Answer</small><strong>{definition.answerModel}</strong></span></>}
        </div>
        <div className="pipeline-actions">
          <a className="button secondary" href={endpoint + selectedPath} download={definition.id + '.json'}><Download size={16} /> Export JSON</a>
          {!confirmDelete && <button type="button" className="button secondary" disabled={!!busy} onClick={() => setConfirmDelete(true)}>Delete</button>}
          {confirmDelete && <>
            <button type="button" className="button secondary" disabled={!!busy} onClick={remove}>Confirm delete</button>
            <button type="button" className="button secondary" disabled={!!busy} onClick={() => setConfirmDelete(false)}>Keep pipeline</button>
          </>}
        </div>
        {!modelsInstalled && <p className="muted">Install this pipeline’s embedding and reranking models to run it.</p>}
        {available === false && <p className="muted">Set TINYDOT_LLAMA_EMBEDDING to the llama-embedding executable and restart TinyDot.</p>}
        {!answerReady && <p className="muted">Install the saved answer model and configure the text worker to run this pipeline.</p>}
        <label>Query<textarea rows={2} maxLength={512} value={query} disabled={!!busy} required
          onChange={event => setQuery(event.target.value)} /></label>
        <label>Passages<textarea rows={5} maxLength={24000} value={passages} disabled={!!busy} required
          onChange={event => setPassages(event.target.value)} />
          <span className="muted">One passage per line. Up to 15 passages, 1,536 UTF-8 bytes each.</span>
        </label>
        {query && passages && !validInput && <p className="muted" role="status">Use a nonempty query of up to 512 UTF-8 bytes and 1 to 15 valid passages.</p>}
        <div className="form-actions">{busy === 'run'
          ? <button type="button" className="button secondary" onClick={event => {
            event.preventDefault()
            active.current?.abort()
          }}><X size={16} /> Cancel run</button>
          : <button type="submit" className="button primary" disabled={!!busy || !available || !modelsInstalled || !answerReady || !validInput}><Play size={16} /> Run pipeline</button>}
        </div>
        {busy === 'run' && <p className="muted" role="status">{definition.answerModel ? 'Running retrieval and answer stages…' : 'Ranking passages…'}</p>}
      </form>}
      {error && error.operation !== 'save' && <p className="notice" role="status"><CircleAlert size={16} />{error.message}</p>}
      {result?.answer && <div className="response" role="status"><h3>Answer</h3>
        {result.answer.status === 'cited' ? <>
          <p>{result.answer.text}</p>
          <p className="muted">Cited passages {result.answer.citations?.map(index => index + 1).join(', ')}</p>
        </> : <p>{result.answer.status === 'insufficient_context'
          ? 'The model reported insufficient context.' : 'The model did not return a verifiable passage reference.'}</p>}
      </div>}
      {result && <div className="response pipeline-results" role="status"><h3>Ranked passages</h3><ol>
        {result.matches.map(match => <li key={match.index}><strong>Passage {match.index + 1}</strong>
          <p>{result.documents[match.index]}</p>
          <small>Relevance {match.relevanceScore.toFixed(3)} · Similarity {match.embeddingScore.toFixed(3)}</small>
        </li>)}
      </ol></div>}
    </section>
    <section className="panel view-panel">
      <div className="panel-header"><h2>Create retrieval pipeline</h2><Plus size={19} /></div>
      <form className="generate-form" onSubmit={save}>
        <label>Pipeline ID<input value={id} onChange={event => setID(event.target.value)} maxLength={80}
          pattern="[a-z0-9][a-z0-9._:\\-]{0,79}" title="Use lowercase letters, digits, dots, underscores, colons or hyphens." placeholder="document-search" required disabled={!!busy} /></label>
        <label>Embedding model<select value={embeddingModel ?? ''} disabled={!embeddingModel || !!busy} onChange={event => setEmbedding(event.target.value)}>
          {!embeddingModel && <option value="">Install an embedding model</option>}
          {embeddings.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select></label>
        <label>Reranking model<select value={rerankingModel ?? ''} disabled={!rerankingModel || !!busy} onChange={event => setReranker(event.target.value)}>
          {!rerankingModel && <option value="">Install a reranking model</option>}
          {rerankers.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select></label>
        <label>Answer model<select value={selectedAnswerModel} disabled={!!busy} onChange={event => setAnswerModel(event.target.value)}>
          <option value="">Retrieval only</option>
          {chatModels.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}
        </select></label>
        <div className="pipeline-limits">
          <label>Shortlist size<input type="number" min={1} max={15} value={candidateCount} required disabled={!!busy}
            onChange={event => setCandidateCount(event.target.value)} /></label>
          <label>Results to return<input type="number" min={1} max={candidateCount || 15} value={topN} required disabled={!!busy}
            onChange={event => setTopN(event.target.value)} /></label>
        </div>
        <div className="form-actions"><button type="submit" className="button primary"
          disabled={!!busy || !definitions || !embeddingModel || !rerankingModel}><Plus size={16} /> Save pipeline</button></div>
      </form>
      {error?.operation === 'save' && <p className="notice" role="status"><CircleAlert size={16} />{error.message}</p>}
      {savedMessage && <p className="notice" role="status">{savedMessage}</p>}
    </section>
  </>
}
