import { Volume2, X } from 'lucide-react'
import { useSpeechAudio } from './useSpeechAudio'

export function AnswerAudio({ answer, model }: { answer: string; model: string }) {
  const { audio, busy, error, synthesize, cancel } = useSpeechAudio()
  const text = answer.replace(/\s*\[\d+\]/g, ' ').replace(/\s+([,.!?;:])/g, '$1').trim()

  return <>
    <div className="pipeline-actions">
      {busy ? <button type="button" className="button secondary" onClick={cancel}><X size={16} /> Cancel audio</button>
        : !audio && <button type="button" className="button secondary" disabled={!text}
            onClick={() => void synthesize({ text, model, format: 'wav' })}><Volume2 size={16} /> Read aloud</button>}
      {audio && <audio className="answer-audio" controls autoPlay src={audio.url} aria-label="Answer audio" />}
    </div>
    {error && <p className="notice" role="status">{error}</p>}
  </>
}
