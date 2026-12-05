package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/Mohan99633/TinyDot/internal/backend"
)

func speechHandler(speaker backend.SpeechWorker) http.HandlerFunc {
	if speaker == nil {
		speaker = backend.SpeechModels{}
	}
	return func(w http.ResponseWriter, r *http.Request) {
		contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || contentType != "application/json" {
			failure(w, 415, "expected application/json")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
		parser := json.NewDecoder(r.Body)
		parser.DisallowUnknownFields()
		var request backend.SpeechRequest
		if err := parser.Decode(&request); err != nil || parser.Decode(new(any)) != io.EOF {
			failure(w, 400, "expected one speech request")
			return
		}
		mediaType := request.Format.MediaType()
		if mediaType == "" {
			failure(w, 400, "format must be wav, mp3, or flac")
			return
		}
		audio, err := speaker.Synthesize(r.Context(), request)
		switch {
		case err == nil:
			w.Header().Set("Content-Type", mediaType)
			_, _ = w.Write(audio)
		case errors.Is(err, backend.ErrInvalidRequest):
			failure(w, 400, err.Error())
		case errors.Is(err, backend.ErrBusy):
			failure(w, 429, err.Error())
		case errors.Is(err, backend.ErrSpeechUnavailable), errors.Is(err, backend.ErrPiperUnavailable), errors.Is(err, backend.ErrSpeechEncoderUnavailable):
			failure(w, 503, err.Error())
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			failure(w, 504, "speech synthesis cancelled or timed out")
		default:
			failure(w, 502, "speech worker failed; check the synthesis engine and any required FFmpeg encoder")
		}
	}
}
