const eventLimit = 512 * 1024

async function* responseLines(response: Response, signal: AbortSignal): AsyncGenerator<string> {
  if (!response.ok) {
    const payload = await response.json().catch(() => ({}))
    const error = typeof payload.error === 'string' ? payload.error : payload.error?.message
    throw new Error(error || 'Request failed (' + response.status + ')')
  }
  if (!response.body) throw new Error('The browser cannot read the response stream')
  signal.throwIfAborted()
  const reader = response.body.getReader()
  const stopReading = () => { void reader.cancel().catch(() => {}) }
  signal.addEventListener('abort', stopReading, { once: true })
  const decoder = new TextDecoder()
  let pending = ''
  try {
    for (;;) {
      const next = await reader.read()
      signal.throwIfAborted()
      if (next.done) {
        if (pending) throw new Error('The response stream ended mid-event')
        return
      }
      pending += decoder.decode(next.value, { stream: true })
      let newline = pending.indexOf('\n')
      while (newline !== -1) {
        if (newline > eventLimit) throw new Error('The response event is too large')
        signal.throwIfAborted()
        yield pending.slice(0, newline).replace(/\r$/, '')
        pending = pending.slice(newline + 1)
        newline = pending.indexOf('\n')
      }
      if (pending.length > eventLimit) throw new Error('The response event is too large')
    }
  } finally {
    signal.removeEventListener('abort', stopReading)
    stopReading()
  }
}

export async function* readNDJSON<T>(response: Response, signal: AbortSignal): AsyncGenerator<T> {
  for await (const line of responseLines(response, signal)) yield JSON.parse(line) as T
}

export async function* readChatEvents<T>(response: Response, signal: AbortSignal): AsyncGenerator<T> {
  let data = ''
  for await (const line of responseLines(response, signal)) {
    if (line.startsWith('data:')) {
      data += (data ? '\n' : '') + line.slice(5).replace(/^ /, '')
      if (data.length > eventLimit) throw new Error('The response event is too large')
    } else if (line === '' && data) {
      if (data === '[DONE]') return
      const event = JSON.parse(data)
      if (event.error) throw new Error(event.error.message || 'Chat generation failed')
      yield event as T
      data = ''
    }
  }
  throw new Error('Chat ended before the reply was confirmed.')
}
