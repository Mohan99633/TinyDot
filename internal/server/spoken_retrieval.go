package server

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/core"
	"github.com/Mohan99633/TinyDot/internal/pipeline"
)

func spokenRetrievalHandler(runtime core.Runtime, models backend.TranscriptionModels) http.HandlerFunc {
	slot := make(chan struct{}, 1)
	return func(w http.ResponseWriter, r *http.Request) {
		definition, ok := savedPipeline(w, r, runtime.Store)
		if !ok {
			return
		}
		select {
		case slot <- struct{}{}:
			defer func() { <-slot }()
		default:
			failure(w, 429, "spoken retrieval is busy")
			return
		}
		var input struct {
			Audio              []byte   `json:"audio"`
			Documents          []string `json:"documents"`
			TranscriptionModel string   `json:"transcriptionModel"`
		}
		if !readPipelineJSON(w, r, &input, "expected base64-encoded audio and documents", 17<<20) {
			return
		}
		if len(input.Audio) > backend.MaxTranscriptionBytes {
			failure(w, 413, "audio exceeds 12 MiB")
			return
		}
		if len(input.Audio) == 0 {
			failure(w, 400, "provide an audio recording")
			return
		}
		if len(input.Documents) == 0 || len(input.Documents) > pipeline.MaxDocuments {
			failure(w, 400, "provide 1 to 15 documents")
			return
		}
		for _, document := range input.Documents {
			if err := backend.ValidateRankingDocument(document); err != nil {
				failure(w, 400, err.Error())
				return
			}
		}
		worker, err := models.Worker(input.TranscriptionModel)
		if err != nil {
			status, message := transcriptionFailure(err)
			failure(w, status, message)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		transcript, err := worker.Transcribe(ctx, input.Audio)
		if err != nil {
			status, message := transcriptionFailure(err)
			failure(w, status, message)
			return
		}
		query := strings.TrimSpace(transcript.Text)
		if err := backend.ValidateRankingQuery(query); err != nil {
			failure(w, 400, "recording must produce a nonempty UTF-8 query up to 512 bytes without NUL")
			return
		}
		run, err := runtime.RunSavedRetrieval(ctx, definition, query, input.Documents)
		if err != nil {
			status, message := encoderFailure(err, "retrieval")
			failure(w, status, message)
			return
		}
		writeJSON(w, 200, struct {
			core.RetrievalRun
			Query string `json:"query"`
		}{run, query})
	}
}
