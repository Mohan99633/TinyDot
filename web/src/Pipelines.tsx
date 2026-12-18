import { useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { ArrowRight, CircleAlert, Copy, Download, GitBranch, Pencil, Play, Plus, Upload, X } from 'lucide-react'
import { encodeFile } from './encodeFile'
import { audioUploadLimit, audioUploadType } from './audioUpload'
import { AnswerAudio } from './AnswerAudio'

type Pipeline = {
  schemaVersion: 1; id: string; task: 'retrieval'; embeddingModel: string; rerankingModel: string
  candidateCount: number; topN: number; answerModel?: string
}
type ModelOption = { id: string; name: string }
type Match = { index: number; embeddingScore: number; relevanceScore: number }
type Answer = { model: string; status: 'cited' | 'insufficient_context' | 'unverified'; text?: string; citations?: number[] }
type RunResult = { documents: string[]; matches: Match[]; answer?: Answer; pageNames?: string[]; transcript?: string }
type Operation = 'save' | 'import' | 'run' | 'delete'
type InputSource = 'text' | 'scans' | 'voice'

const endpoint = '/api/v1/pipelines'
const maxDefinitionBytes = 4 * 1024
const maxScannedBytes = 8 * 1024 * 1024
const encoder = new TextEncoder()

class PipelineConflict extends Error {}

async function pipelineRequest<T>(path: string, signal: AbortSignal, method = 'GET', body?: object | File): Promise<T> {
  const response = await fetch(endpoint + path, {
    method, signal,
    ...(body && { headers: { 'Content-Type': 'application/json' }, body: body instanceof File ? body : JSON.stringify(body) }),
  })
  if (response.status === 204) return undefined as T
  const payload = await response.json().catch(() => null)
  signal.throwIfAborted()
  if (response.status === 409) throw new PipelineConflict(payload?.error || 'Pipeline conflict')
  if (!response.ok) throw new Error(payload?.error || 'Pipeline request failed (' + response.status + ')')
  return payload as T
}

export function Pipelines({ embeddings, rerankers, chatModels, available, chatAvailable, ocrAvailable, pocket, whisper, compressedAudio, speechModel, onModels }: {
  embeddings: ModelOption[]; rerankers: ModelOption[]; chatModels: ModelOption[]
  available?: boolean; chatAvailable?: boolean; ocrAvailable?: boolean
  pocket: boolean; whisper: boolean; compressedAudio: boolean; speechModel?: string; onModels: () => void
}) {
  const [definitions, setDefinitions] = useState<Pipeline[]>()
  const [listError, setListError] = useState('')
  const [reload, setReload] = useState(0)
  const [selected, setSelected] = useState('')
  const [draft, setDraft] = useState({ id: '', embedding: '', reranker: '', answerModel: '', candidateCount: '8', topN: '3' })
  const [editor, setEditor] = useState<(typeof draft) & { original: Pipeline; mode: 'edit' | 'copy' }>()
  const updating = editor?.mode === 'edit'
  const idInput = useRef<HTMLInputElement>(null)
  const { id, embedding, reranker, answerModel, candidateCount, topN } = editor ?? draft

  function edit(change: Partial<typeof draft>) {
    if (editor) setEditor({ ...editor, ...change })
    else setDraft({ ...draft, ...change })
  }

  function openEditor(item: Pipeline, mode: 'edit' | 'copy') {
    setEditor({ original: item, mode, id: mode === 'edit' ? item.id : '', embedding: item.embeddingModel, reranker: item.rerankingModel,
      answerModel: item.answerModel ?? '', candidateCount: String(item.candidateCount), topN: String(item.topN) })
    setConfirmDelete(false)
    setSavedMessage(undefined)
    setError(undefined)
    idInput.current?.focus()
  }
  const [importFile, setImportFile] = useState<File>()
  const importInput = useRef<HTMLInputElement>(null)
  const [query, setQuery] = useState('')
  const [passages, setPassages] = useState('')
  const [source, setSource] = useState<InputSource>('text')
  const [pages, setPages] = useState<File[]>([])
  const [recording, setRecording] = useState<File | null>(null)
  const [voiceModel, setVoiceModel] = useState('pocketsphinx')
  const [result, setResult] = useState<RunResult>()
  const [error, setError] = useState<{ operation: Operation; message: string }>()
  const [savedMessage, setSavedMessage] = useState<{ operation: 'save' | 'import'; message: string }>()
  const [busy, setBusy] = useState<Operation>()
  const [confirmDelete, setConfirmDelete] = useState(false)
  const active = useRef<AbortController | null>(null)

  const definition = definitions?.find(item => item.id === selected) ?? definitions?.[0]
  const embeddingModel = embedding || embeddings[0]?.id
  const rerankingModel = reranker || rerankers[0]?.id
  const missingEmbedding = embeddingModel && !embeddings.some(item => item.id === embeddingModel)
  const missingReranker = rerankingModel && !rerankers.some(item => item.id === rerankingModel)
  const missingAnswer = answerModel && !chatModels.some(item => item.id === answerModel)
  const duplicateID = !updating && definitions?.some(item => item.id === id)
  const canSave = definitions && embeddingModel && rerankingModel && !duplicateID &&
    !missingEmbedding && !missingReranker && !missingAnswer
  const documents = passages.split(/\r?\n/).map(text => text.trim()).filter(Boolean)
  const scanned = source === 'scans'
  const spoken = source === 'voice'
  const canTranscribe = pocket || whisper
  const transcriptionModel = pocket && whisper ? voiceModel : whisper ? 'whisper-tiny-en' : 'pocketsphinx'
  const validRecording = !!recording && recording.size > 0 && recording.size <= audioUploadLimit &&
    !!audioUploadType(recording, compressedAudio)
  const validQuery = !!query.trim() && encoder.encode(query).length <= 512 && !query.includes('\0')
  const validPassages = documents.length > 0 && documents.length <= 15 &&
    documents.every(text => encoder.encode(text).length <= 1536 && !text.includes('\0'))
  const validPages = pages.length > 0 && pages.length <= 4 &&
    pages.every(file => file.size > 0 && /\.(png|jpe?g)$/i.test(file.name)) &&
    pages.reduce((total, file) => total + file.size, 0) <= maxScannedBytes
  const stages = definition ? [
    { label: 'Embed and shortlist', id: definition.embeddingModel, installed: embeddings.some(item => item.id === definition.embeddingModel) },
    { label: 'Rerank', id: definition.rerankingModel, installed: rerankers.some(item => item.id === definition.rerankingModel) },
  ] : []
  if (definition?.answerModel) {
    stages.push({ label: 'Answer', id: definition.answerModel, installed: chatModels.some(item => item.id === definition.answerModel) })
  }
  const modelsInstalled = stages.every(stage => stage.installed)
  const answerReady = !definition?.answerModel || !!chatAvailable
  const canRun = available && modelsInstalled && answerReady &&
    (spoken ? canTranscribe && validRecording && validPassages : validQuery && (scanned ? ocrAvailable && validPages : validPassages))
  const validImport = !!importFile && importFile.size > 0 && importFile.size <= maxDefinitionBytes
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
    if (!canSave || !embeddingModel || !rerankingModel || active.current) return
    persistDefinition('save', {
      schemaVersion: 1, id, task: 'retrieval', embeddingModel, rerankingModel,
      candidateCount: Number(candidateCount), topN: Number(topN),
      ...(answerModel && { answerModel }),
    })
  }

  function importDefinition(event: FormEvent) {
    event.preventDefault()
    if (!importFile || !validImport || !definitions || active.current) return
    persistDefinition('import', importFile)
  }

  function persistDefinition(operation: 'save' | 'import', body: object | File) {
    setConfirmDelete(false)
    setSavedMessage(undefined)
    void perform(operation, async signal => {
      let saved: Pipeline
      if (operation === 'save' && updating) {
        try {
          saved = await pipelineRequest<Pipeline>('/' + encodeURIComponent(editor.original.id), signal, 'PUT',
            { expected: editor.original, definition: body })
        } catch (cause) {
          if (!(cause instanceof PipelineConflict)) throw cause
          setResult(undefined)
          const latest = await pipelineRequest<Pipeline[]>('', signal)
          setDefinitions(latest)
          throw new Error('This pipeline changed or was deleted. Keep your edits as a copy or cancel to review the latest settings.')
        }
      } else {
        saved = await pipelineRequest<Pipeline>('', signal, 'POST', body)
      }
      signal.throwIfAborted()
      setDefinitions(items => [...(items ?? []).filter(item => item.id !== saved.id), saved].sort((a, b) => a.id < b.id ? -1 : a.id > b.id ? 1 : 0))
      setSelected(saved.id)
      setResult(undefined)
      if (operation === 'import') {
        setImportFile(undefined)
        if (importInput.current) importInput.current.value = ''
      } else {
        if (editor) setEditor(undefined)
        else edit({ id: '' })
      }
      setSavedMessage({ operation, message: (operation === 'import' ? 'Imported ' : 'Saved ') + saved.id + '.' })
    })
  }

  function run(event: FormEvent) {
    event.preventDefault()
    if (!definition || !canRun || active.current) return
    setResult(undefined)
    setConfirmDelete(false)
    void perform('run', async signal => {
      if (scanned) {
        const encodedPages = await Promise.all(pages.map(async file => ({
          mediaType: /\.png$/i.test(file.name) ? 'image/png' : 'image/jpeg',
          image: await encodeFile(file),
        })))
        signal.throwIfAborted()
        const response = await pipelineRequest<{ results: Match[]; answer?: Answer; documents: string[] }>(
          selectedPath + '/scan', signal, 'POST', { query, pages: encodedPages },
        )
        setResult({ documents: response.documents, matches: response.results, answer: response.answer, pageNames: pages.map(file => file.name) })
        return
      }
      if (spoken && recording) {
        const audio = await encodeFile(recording)
        signal.throwIfAborted()
        const response = await pipelineRequest<{ results: Match[]; answer?: Answer; query: string }>(
          selectedPath + '/voice', signal, 'POST', { audio, documents, transcriptionModel },
        )
        setResult({ documents, matches: response.results, answer: response.answer, transcript: response.query })
        return
      }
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
      setSavedMessage(undefined)
    })
  }

  return <>
    <section className="panel view-panel">
      <div className="panel-header"><h2>Run retrieval</h2><GitBranch size={19} /></div>
      {listError && <p className="notice" role="status"><CircleAlert size={16} />{listError}
        <button type="button" className="button secondary" onClick={() => setReload(value => value + 1)}>Retry</button></p>}
      {!definitions && !listError && <p className="notice" role="status">Loading saved pipelines…</p>}
      {definitions?.length === 0 && <p className="notice">Create or import a pipeline to rank passages by relevance.</p>}
      {definition && <form className="generate-form" onSubmit={run}>
        <label>Saved pipeline<select value={definition.id} disabled={!!busy} onChange={event => {
          setSelected(event.target.value)
          setResult(undefined)
          setError(undefined)
          setConfirmDelete(false)
        }}>{definitions?.map(item => <option key={item.id} value={item.id}>{item.id}</option>)}</select></label>
        <div className={definition.answerModel ? "pipeline-stages with-answer" : "pipeline-stages"} aria-label="Pipeline stages">
          {stages.map((stage, index) => <Stage key={stage.label} stage={stage} connector={index > 0} />)}
        </div>
        <div className="pipeline-actions">
          <a className="button secondary" href={endpoint + selectedPath} download={definition.id + '.json'}><Download size={16} /> Export JSON</a>
          <button type="button" className="button secondary" disabled={!!busy || !!editor} onClick={() => openEditor(definition, 'edit')}>
            <Pencil size={16} /> Edit
          </button>
          <button type="button" className="button secondary" disabled={!!busy || !!editor} onClick={() => openEditor(definition, 'copy')}>
            <Copy size={16} /> Duplicate
          </button>
          {!confirmDelete && <button type="button" className="button secondary" disabled={!!busy || updating} onClick={() => setConfirmDelete(true)}>Delete</button>}
          {confirmDelete && <>
            <button type="button" className="button secondary" disabled={!!busy} onClick={remove}>Confirm delete</button>
            <button type="button" className="button secondary" disabled={!!busy} onClick={() => setConfirmDelete(false)}>Keep pipeline</button>
          </>}
        </div>
        {!modelsInstalled && <div className="pipeline-actions">
          <button type="button" className="button secondary" onClick={onModels}>Open model inventory</button>
        </div>}
        {available === false && <p className="muted">Set TINYDOT_LLAMA_EMBEDDING to the llama-embedding executable and restart TinyDot.</p>}
        {!answerReady && <p className="muted">Configure the local text worker to run the answer stage.</p>}
        <label>Input source<select value={source} disabled={!!busy} onChange={event => {
          const value = event.target.value
          setSource(value === 'scans' || value === 'voice' ? value : 'text')
          setPages([])
          setRecording(null)
          setResult(undefined)
          setError(undefined)
        }}><option value="text">Text passages</option><option value="scans">Scanned pages</option><option value="voice">Spoken query</option></select></label>
        {spoken ? <>
          {pocket && whisper && <label>Transcription model<select value={transcriptionModel} disabled={!!busy}
            onChange={event => setVoiceModel(event.target.value)}>
            <option value="pocketsphinx">PocketSphinx</option><option value="whisper-tiny-en">Whisper tiny.en</option>
          </select></label>}
          <label><span id="pipeline-voice-label">Query recording</span>
            <input type="file" accept={compressedAudio ? '.wav,.mp3,.flac,.ogg,.oga,.opus' : '.wav'}
              disabled={!!busy || !canTranscribe} required aria-labelledby="pipeline-voice-label"
              aria-describedby="pipeline-voice-help"
              onChange={event => { setRecording(event.target.files?.[0] ?? null); setResult(undefined); setError(undefined) }} />
            <span id="pipeline-voice-help" className="muted">
              {compressedAudio ? 'PCM WAV, MP3, FLAC, or Ogg' : '16-bit PCM WAV'}. Up to 60 seconds and 12 MiB.
            </span>
          </label>
          {!canTranscribe && <p className="muted" role="status">Configure PocketSphinx or Whisper tiny.en and restart TinyDot.</p>}
          {recording && !validRecording && <p className="muted" role="status">Choose a supported, nonempty audio file up to 12 MiB.</p>}
        </> : <>
          <label>Query<textarea rows={2} maxLength={512} value={query} disabled={!!busy} required
            onChange={event => setQuery(event.target.value)} /></label>
          {query && !validQuery && <p className="muted" role="status">Use a nonempty query of up to 512 UTF-8 bytes.</p>}
        </>}
        {scanned ? <>
          <label><span id="pipeline-scan-label">Scanned pages</span>
            <input type="file" multiple accept=".png,.jpg,.jpeg" disabled={!!busy || !ocrAvailable} required
            aria-labelledby="pipeline-scan-label" aria-describedby="pipeline-scan-help"
            onChange={event => { setPages(Array.from(event.target.files ?? [])); setResult(undefined); setError(undefined) }} />
            <span id="pipeline-scan-help" className="muted">OCR extracts English text before retrieval. Upload up to four PNG or JPEG pages, 8 MiB total.</span>
          </label>
          {!ocrAvailable && <p className="muted" role="status">Configure Tesseract with English language data and restart TinyDot.</p>}
          {!!pages.length && !validPages && <p className="muted" role="status">Choose one to four nonempty PNG or JPEG files, up to 8 MiB combined.</p>}
        </> : <label>Passages<textarea rows={5} maxLength={24000} value={passages} disabled={!!busy} required
          onChange={event => setPassages(event.target.value)} />
          <span className="muted">One passage per line. Up to 15 passages, 1,536 UTF-8 bytes each.</span>
        </label>}
        {!scanned && passages && !validPassages && <p className="muted" role="status">Enter 1 to 15 valid passages.</p>}
        <div className="form-actions">{busy === 'run'
          ? <button type="button" className="button secondary" onClick={event => {
            event.preventDefault()
            active.current?.abort()
          }}><X size={16} /> Cancel run</button>
          : <button type="submit" className="button primary" disabled={!!busy || !canRun}><Play size={16} /> Run pipeline</button>}
        </div>
        {busy === 'run' && <p className="muted" role="status">{spoken ? 'Running transcription and retrieval…' : scanned ? 'Reading and ranking scanned pages…' : definition.answerModel ? 'Running retrieval and answer stages…' : 'Ranking passages…'}</p>}
      </form>}
      {error && (error.operation === 'run' || error.operation === 'delete') && <p className="notice" role="status"><CircleAlert size={16} />{error.message}</p>}
      {result?.transcript && <div className="response"><h3>Transcribed query</h3><p>{result.transcript}</p></div>}
      {result?.answer && <div className="response"><h3>Answer</h3>
        <div role="status">{result.answer.status === 'cited' ? <>
          <p>{result.answer.text}</p>
          <p className="muted">{result.pageNames ? 'Cited pages' : 'Cited passages'} {result.answer.citations?.map(index => index + 1).join(', ')}</p>
        </> : <p>{result.answer.status === 'insufficient_context'
          ? 'The model reported insufficient context.' : 'The model did not return a verifiable passage reference.'}</p>}</div>
        {result.answer.status === 'cited' && result.answer.text && speechModel &&
          <AnswerAudio key={speechModel} answer={result.answer.text} model={speechModel} />}
      </div>}
      {result && <div className="response pipeline-results" role="status"><h3>{result.pageNames ? 'Ranked pages' : 'Ranked passages'}</h3><ol>
        {result.matches.map(match => <li key={match.index}><strong>{result.pageNames ? `Page ${match.index + 1} · ${result.pageNames[match.index]}` : `Passage ${match.index + 1}`}</strong>
          <p>{result.documents[match.index]}</p>
          <small>Relevance {match.relevanceScore.toFixed(3)} · Similarity {match.embeddingScore.toFixed(3)}</small>
        </li>)}
      </ol></div>}
    </section>
    <section className="panel view-panel">
      <div className="panel-header"><h2>{updating ? 'Edit pipeline' : editor ? 'Duplicate pipeline' : 'Create retrieval pipeline'}</h2><Plus size={19} /></div>
      <form className="generate-form" onSubmit={save}>
        {editor && <p className="muted pipeline-copy">{updating
          ? 'Changes apply to future runs of this pipeline.'
          : <>Copying settings from <strong>{editor.original.id}</strong>. Enter a new ID to save a separate pipeline.</>}</p>}
        <label>Pipeline ID<input ref={idInput} readOnly={updating} value={id} onChange={event => edit({ id: event.target.value })} maxLength={80}
          pattern="[a-z0-9][a-z0-9._:\\-]{0,79}" title="Use lowercase letters, digits, dots, underscores, colons or hyphens." placeholder="document-search" required disabled={!!busy} /></label>
        {duplicateID && <p className="muted" role="status">This ID is already in use. Choose a new pipeline ID.</p>}
        <label>Embedding model<select value={embeddingModel ?? ''} disabled={!embeddingModel || !!busy} onChange={event => edit({ embedding: event.target.value })}>
          {!embeddingModel && <option value="">Install an embedding model</option>}
          {missingEmbedding && <option disabled value={embeddingModel}>Missing · {embeddingModel}</option>}
          {embeddings.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select></label>
        <label>Reranking model<select value={rerankingModel ?? ''} disabled={!rerankingModel || !!busy} onChange={event => edit({ reranker: event.target.value })}>
          {!rerankingModel && <option value="">Install a reranking model</option>}
          {missingReranker && <option disabled value={rerankingModel}>Missing · {rerankingModel}</option>}
          {rerankers.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select></label>
        <label>Answer model<select value={answerModel} disabled={!!busy} onChange={event => edit({ answerModel: event.target.value })}>
          <option value="">Retrieval only</option>
          {missingAnswer && <option disabled value={answerModel}>Missing · {answerModel}</option>}
          {chatModels.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}
        </select></label>
        <div className="pipeline-limits">
          <label>Shortlist size<input type="number" min={1} max={15} value={candidateCount} required disabled={!!busy}
            onChange={event => edit({ candidateCount: event.target.value })} /></label>
          <label>Results to return<input type="number" min={1} max={candidateCount || 15} value={topN} required disabled={!!busy}
            onChange={event => edit({ topN: event.target.value })} /></label>
        </div>
        {(missingEmbedding || missingReranker || missingAnswer) &&
          <p className="muted" role="status">Choose replacements for missing models before saving.</p>}
        <div className="pipeline-actions">
          <button type="submit" className="button primary" disabled={!!busy || !canSave}>
            {updating ? 'Save changes' : <><Plus size={16} /> Save pipeline</>}
          </button>
          {updating && <button type="button" className="button secondary" disabled={!!busy} onClick={() => {
            setEditor({ ...editor, mode: 'copy', id: '' })
            setError(undefined)
            idInput.current?.focus()
          }}>Keep as copy</button>}
          {editor && <button type="button" className="button secondary" disabled={!!busy}
            onClick={() => { setEditor(undefined); setError(undefined) }}>{updating ? 'Cancel edit' : 'Cancel copy'}</button>}
        </div>
      </form>
      {error?.operation === 'save' && <p className="notice" role="status"><CircleAlert size={16} />{error.message}</p>}
      {savedMessage?.operation === 'save' && <p className="notice" role="status">{savedMessage.message}</p>}
    </section>
    <section className="panel view-panel">
      <div className="panel-header"><h2>Import pipeline</h2><Upload size={19} /></div>
      <form className="generate-form" onSubmit={importDefinition}>
        <label>Definition file<input ref={importInput} type="file" accept=".json,application/json" disabled={!!busy}
          onChange={event => {
            setImportFile(event.target.files?.[0])
            setError(undefined)
            setSavedMessage(undefined)
          }} />
          <span className="muted">Exported pipeline JSON, up to 4 KiB.</span>
        </label>
        {importFile && !validImport && <p className="muted" role="status">Choose a nonempty definition file up to 4 KiB.</p>}
        <div className="form-actions"><button type="submit" className="button primary" disabled={!!busy || !definitions || !validImport}>
          <Upload size={16} /> Import JSON
        </button></div>
      </form>
      {error?.operation === 'import' && <p className="notice" role="status"><CircleAlert size={16} />{error.message}</p>}
      {savedMessage?.operation === 'import' && <p className="notice" role="status">{savedMessage.message}</p>}
    </section>
  </>
}


function Stage({ stage, connector }: { stage: { label: string; id: string; installed: boolean }; connector: boolean }) {
  return <>{connector && <ArrowRight size={16} aria-hidden="true" />}
    <span><small>{stage.label}</small><strong>{stage.id}</strong>{!stage.installed && <small className="pipeline-missing">Model missing</small>}</span>
  </>
}
