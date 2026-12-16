package server

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/Mohan99633/TinyDot/internal/backend"
)

func transcriptionHandler(models backend.TranscriptionModels) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil {
			failure(w, 415, "expected WAV, MP3, FLAC, or Ogg audio")
			return
		}
		switch contentType {
		case "audio/wav", "audio/x-wav", "audio/mpeg", "audio/flac", "audio/x-flac", "audio/ogg", "application/ogg":
		default:
			failure(w, 415, "expected WAV, MP3, FLAC, or Ogg audio")
			return
		}
		worker, err := models.Worker(r.URL.Query().Get("model"))
		if err != nil {
			status := 503
			if errors.Is(err, backend.ErrInvalidRequest) {
				status = 400
			}
			failure(w, status, err.Error())
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, backend.MaxTranscriptionBytes)
		audio, err := io.ReadAll(r.Body)
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				failure(w, 413, "audio exceeds 12 MiB")
				return
			}
			failure(w, 400, "could not read audio")
			return
		}
		result, err := worker.Transcribe(r.Context(), audio)
		if err != nil {
			status, message := transcriptionFailure(err)
			failure(w, status, message)
			return
		}
		writeJSON(w, 200, result)
	}
}

func transcriptionFailure(err error) (int, string) {
	switch {
	case errors.Is(err, backend.ErrInvalidRequest):
		return 400, err.Error()
	case errors.Is(err, backend.ErrBusy):
		return 429, err.Error()
	case errors.Is(err, backend.ErrTranscriberUnavailable), errors.Is(err, backend.ErrWhisperUnavailable), errors.Is(err, backend.ErrAudioDecoderUnavailable):
		return 503, err.Error()
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return 504, "transcription cancelled or timed out"
	default:
		return 502, "transcription worker failed; check the selected model installation"
	}
}
