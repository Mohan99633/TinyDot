package server

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/core"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

func visionHandler(runtime core.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/json" {
			failure(w, 415, "expected application/json")
			return
		}
		var request struct {
			Model     string `json:"model"`
			Image     string `json:"image"`
			Prompt    string `json:"prompt"`
			MaxTokens *int   `json:"maxTokens"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, int64(base64.StdEncoding.EncodedLen(backend.MaxVisionImageBytes))+(8<<10))
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			visionBodyFailure(w, err)
			return
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			visionBodyFailure(w, err)
			return
		}
		if len(request.Image) > base64.StdEncoding.EncodedLen(backend.MaxVisionImageBytes) {
			failure(w, 413, "image exceeds 4 MiB")
			return
		}
		image, err := base64.StdEncoding.DecodeString(request.Image)
		if err != nil {
			failure(w, 400, "image must be standard base64")
			return
		}
		if len(image) > backend.MaxVisionImageBytes {
			failure(w, 413, "image exceeds 4 MiB")
			return
		}
		if !manifest.ValidID(request.Model) {
			failure(w, 400, "expected an installed model ID")
			return
		}
		tokens := 64
		if request.MaxTokens != nil {
			tokens = *request.MaxTokens
		}
		text, err := runtime.DescribeImage(r.Context(), request.Model, backend.VisionRequest{Image: image, Prompt: request.Prompt, MaxTokens: tokens})
		if err != nil {
			status, message := generationFailure(err)
			failure(w, status, message)
			return
		}
		writeJSON(w, 200, map[string]string{"model": request.Model, "text": text})
	}
}

func visionBodyFailure(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		failure(w, 413, "vision request exceeds its size limit")
		return
	}
	failure(w, 400, "expected one vision request with a base64-encoded image")
}
