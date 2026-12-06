import { useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { ArrowRight, CircleAlert, MessageSquare, Plus, Send, X } from 'lucide-react'
import { readChatEvents } from './streams'

type ChatModel = { id: string; name: string; chatTemplate?: 'chatml' | 'llama3' | '' }
type Message = { role: 'user' | 'assistant'; content: string }
type PendingTurn = { prompt: string; reply: string }
type ChatEvent = { choices: { delta: { content?: string }; finish_reason: string | null }[] }

export function Chat({ models, ready, onModels }: { models?: ChatModel[]; ready: boolean; onModels: () => void }) {
  const available = models?.filter(model => model.chatTemplate === 'chatml' || model.chatTemplate === 'llama3') ?? []
  const [choice, setChoice] = useState('')
  const [history, setHistory] = useState<Message[]>([])
  const [pending, setPending] = useState<PendingTurn | null>(null)
  const [draft, setDraft] = useState('')
  const [system, setSystem] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const active = useRef<AbortController | null>(null)
  const transcript = useRef<HTMLOListElement>(null)
  const follow = useRef(true)
  const modelID = choice || available[0]?.id || ''
  const modelPresent = available.some(model => model.id === modelID)
  const historyFull = history.length + (system.trim() ? 1 : 0) + 1 > 32

  useEffect(() => () => { active.current?.abort() }, [])
  useEffect(() => {
    const list = transcript.current
    if (list && follow.current) list.scrollTop = list.scrollHeight
  }, [history, pending])

  function reset() {
    if (active.current) return
    setHistory([])
    setPending(null)
    setDraft('')
    setSystem('')
    setError('')
    if (!modelPresent) setChoice('')
    follow.current = true
  }

  async function send(event: FormEvent) {
    event.preventDefault()
    if (!ready || !modelPresent || !draft.trim() || historyFull || active.current) return
    const prompt = draft
    const controller = new AbortController()
    active.current = controller
    setChoice(modelID)
    setBusy(true)
    setError('')
    setPending({ prompt, reply: '' })
    follow.current = true
    try {
      const messages = [
        ...(system.trim() ? [{ role: 'system', content: system }] : []),
        ...history,
        { role: 'user', content: prompt },
      ]
      const response = await fetch('/v1/chat/completions', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ model: modelID, messages, stream: true }),
        signal: controller.signal,
      })
      let reply = ''
      let finished = false
      for await (const update of readChatEvents<ChatEvent>(response, controller.signal)) {
        const answer = update.choices[0]
        if (answer?.delta?.content) {
          reply += answer.delta.content
          setPending({ prompt, reply })
        }
        if (answer?.finish_reason) finished = true
      }
      if (!finished || !reply.trim()) throw new Error('The model did not return a complete reply.')
      setHistory([...history, { role: 'user', content: prompt }, { role: 'assistant', content: reply }])
      setPending(null)
      setDraft('')
    } catch (err) {
      setError(controller.signal.aborted ? 'Reply canceled. You can edit or resend your message.' : err instanceof Error ? err.message : 'Chat failed')
    } finally {
      active.current = null
      setBusy(false)
    }
  }

  const visibleMessages = pending
    ? [...history, { role: 'user' as const, content: pending.prompt }, { role: 'assistant' as const, content: pending.reply }]
    : history

  return <section className="panel view-panel chat-panel">
    <div className="panel-header">
      <h2>Conversation</h2>
      {(history.length > 0 || pending) && <button type="button" className="button secondary" onClick={reset} disabled={busy}><Plus size={16} /> New chat</button>}
    </div>
    {models === undefined && <p className="muted">Waiting for the model inventory…</p>}
    {models && available.length === 0 && !history.length && !pending && <div className="empty">
      <div className="empty-icon"><MessageSquare size={23} /></div>
      <h3>No chat-capable models installed</h3>
      <p>Install a GGUF model with a ChatML or Llama 3 template declared in its manifest.</p>
      <button type="button" className="button secondary" onClick={onModels}>Installed models <ArrowRight size={15} /></button>
    </div>}
    {(available.length > 0 || history.length > 0 || pending) && <>
      <div className="chat-settings generate-form">
        <label>Chat model<select value={modelID} disabled={busy || history.length > 0} onChange={event => {
          setChoice(event.target.value)
          setPending(null)
          setError('')
        }}>
          {!modelPresent && <option value={modelID}>Model unavailable</option>}
          {available.map(model => <option key={model.id} value={model.id}>{model.name}</option>)}
        </select></label>
        {history.length === 0 && <details>
          <summary>System instructions</summary>
          <div className="chat-field">
            <label htmlFor="chat-instructions">Instructions</label>
            <textarea id="chat-instructions" rows={3} value={system} maxLength={8192} disabled={busy}
              onChange={event => setSystem(event.target.value)} placeholder="Optional instructions for the model" />
          </div>
        </details>}
      </div>
      {!ready && <p className="notice" role="status"><CircleAlert size={16} />Configure the llama.cpp worker to chat with installed models.</p>}
      {visibleMessages.length > 0 && <ol className="chat-transcript" aria-label="Conversation messages" aria-live="polite" aria-busy={busy} ref={transcript} onScroll={event => {
        const list = event.currentTarget
        follow.current = list.scrollHeight - list.clientHeight - list.scrollTop < 24
      }}>
        {visibleMessages.map((message, index) => <li key={index} className="chat-message" data-role={message.role}>
          <strong>{message.role === 'user' ? 'You' : 'Assistant'}</strong>
          {message.content ? <p>{message.content}</p> : <p className="muted">{busy ? 'Generating…' : 'No reply received.'}</p>}
          {pending && !busy && index === visibleMessages.length - 1 && message.content && <small className="muted">Partial reply</small>}
        </li>)}
      </ol>}
      {error && <p className="notice" role="status"><CircleAlert size={16} />{error}</p>}
      {historyFull && <p className="notice" role="status">This conversation reached the message limit. Start a new chat to continue.</p>}
      <form className="generate-form chat-compose" onSubmit={send}>
        <div className="chat-field">
          <label htmlFor="chat-message">Message</label>
          <textarea id="chat-message" rows={3} value={draft} maxLength={8192} disabled={busy}
            onChange={event => setDraft(event.target.value)} placeholder="Type a message" required />
        </div>
        <div className="form-actions">{busy ?
          <button type="button" className="button secondary" onClick={event => { event.preventDefault(); active.current?.abort() }}><X size={16} /> Cancel reply</button> :
          <button type="submit" className="button primary" disabled={!ready || !modelPresent || !draft.trim() || historyFull}><Send size={16} /> Send</button>}
        </div>
      </form>
    </>}
  </section>
}
