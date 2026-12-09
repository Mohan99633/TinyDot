package server

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"os"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/core"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

type embeddingChoice struct {
	Object    string `json:"object"`
	Index     int    `json:"index"`
	Embedding any    `json:"embedding"`
}

func openAIEmbeddings(runtime core.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Model          string          `json:"model"`
			Input          json.RawMessage `json:"input"`
			EncodingFormat string          `json:"encoding_format"`
		}
		if !readOpenAIJSON(w, r, &request, "expected an embedding request with model and input") {
			return
		}
		if !manifest.ValidID(request.Model) || (request.EncodingFormat != "" && request.EncodingFormat != "float" && request.EncodingFormat != "base64") {
			openAIFailure(w, 400, "expected an installed model ID and float or base64 encoding")
			return
		}
		var inputs []string
		var single string
		if len(request.Input) > 0 && request.Input[0] == '"' && json.Unmarshal(request.Input, &single) == nil {
			inputs = []string{single}
		} else if err := json.Unmarshal(request.Input, &inputs); err != nil {
			openAIFailure(w, 400, "input must be a string or an array of strings")
			return
		}
		vectors, err := runtime.Embed(r.Context(), request.Model, inputs)
		if err != nil {
			status, message := encoderFailure(err, "embedding")
			openAIFailure(w, status, message)
			return
		}
		choices := make([]embeddingChoice, len(vectors))
		for i, vector := range vectors {
			var embedding any = vector
			if request.EncodingFormat == "base64" {
				encoded := make([]byte, 0, 4*len(vector))
				for _, value := range vector {
					encoded = binary.LittleEndian.AppendUint32(encoded, math.Float32bits(float32(value)))
				}
				embedding = base64.StdEncoding.EncodeToString(encoded)
			}
			choices[i] = embeddingChoice{Object: "embedding", Index: i, Embedding: embedding}
		}
		writeJSON(w, 200, struct {
			Object string            `json:"object"`
			Model  string            `json:"model"`
			Data   []embeddingChoice `json:"data"`
		}{Object: "list", Model: request.Model, Data: choices})
	}
}

func encoderFailure(err error, operation string) (int, string) {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return 404, "model is not installed; import or pull it first"
	case errors.Is(err, backend.ErrInvalidRequest):
		return 400, err.Error()
	case errors.Is(err, core.ErrTextQueueFull), errors.Is(err, core.ErrTextQueueTimeout):
		return 429, err.Error()
	case errors.Is(err, backend.ErrUnavailable), errors.Is(err, backend.ErrEmbeddingUnavailable), errors.Is(err, backend.ErrRerankerUnavailable), errors.Is(err, core.ErrMemory):
		return 503, err.Error()
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return 504, operation + " request cancelled or timed out"
	default:
		slog.Warn(operation+" failed", "error", err)
		return 502, "local " + operation + " worker failed; check the model and its input token limit"
	}
}
