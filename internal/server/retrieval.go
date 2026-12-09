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
		var request core.RetrievalRequest
		if readPipelineJSON(w, r, &request, "expected one retrieval request", 64<<10) {
			runRetrieval(w, r, runtime, request)
		}
	}
}

func runRetrieval(w http.ResponseWriter, r *http.Request, runtime core.Runtime, request core.RetrievalRequest) {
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

func readPipelineJSON(w http.ResponseWriter, r *http.Request, destination any, invalid string, limit int64) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		failure(w, http.StatusUnsupportedMediaType, "expected application/json")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(destination); err == nil {
		err = decoder.Decode(new(any))
		if err == io.EOF {
			return true
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		failure(w, http.StatusRequestEntityTooLarge, "pipeline request exceeds its size limit")
		return false
	}
	failure(w, http.StatusBadRequest, invalid)
	return false
}
