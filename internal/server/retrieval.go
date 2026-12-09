package server

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/Mohan99633/TinyDot/internal/core"
)

func retrievalHandler(runtime core.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/json" {
			failure(w, http.StatusUnsupportedMediaType, "expected application/json")
			return
		}
		var request core.RetrievalRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			retrievalBodyFailure(w, err)
			return
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			retrievalBodyFailure(w, err)
			return
		}
		results, err := runtime.Retrieve(r.Context(), request)
		if err != nil {
			status, message := encoderFailure(err, "retrieval")
			failure(w, status, message)
			return
		}
		writeJSON(w, http.StatusOK, struct {
			EmbeddingModel string                 `json:"embeddingModel"`
			RerankingModel string                 `json:"rerankingModel"`
			Results        []core.RetrievalResult `json:"results"`
		}{EmbeddingModel: request.EmbeddingModel, RerankingModel: request.RerankingModel, Results: results})
	}
}

func retrievalBodyFailure(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		failure(w, http.StatusRequestEntityTooLarge, "retrieval request exceeds 64 KiB")
		return
	}
	failure(w, http.StatusBadRequest, "expected one retrieval request")
}
