package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/core"
)

type generationRequest struct {
	Model     string `json:"model"`
	Prompt    string `json:"prompt"`
	MaxTokens int    `json:"maxTokens"`
}

type generationEvent struct {
	Stage  string `json:"stage"`
	Text   string `json:"text,omitempty"`
	Error  string `json:"error,omitempty"`
	Status int    `json:"status,omitempty"`
}

func readGeneration(w http.ResponseWriter, r *http.Request) (generationRequest, bool) {
	var request generationRequest
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/json" {
		failure(w, 415, "expected application/json")
		return request, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(&request); err != nil {
		failure(w, 400, "invalid generation request")
		return request, false
	}
	if err := d.Decode(new(any)); err != io.EOF {
		failure(w, 400, "expected one generation request")
		return request, false
	}
	return request, true
}

func generationFailure(err error) (int, string) {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return 404, "model is not installed; import or pull it first"
	case errors.Is(err, backend.ErrInvalidRequest):
		return 400, err.Error()
	case errors.Is(err, backend.ErrBusy), errors.Is(err, core.ErrTextQueueFull), errors.Is(err, core.ErrTextQueueTimeout):
		return 429, err.Error()
	case errors.Is(err, backend.ErrUnavailable), errors.Is(err, core.ErrMemory):
		return 503, err.Error()
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return 504, "generation cancelled or timed out"
	default:
		slog.Warn("generation failed", "error", err)
		return 502, "local worker failed; verify that the model and llama.cpp build are compatible"
	}
}

func generateHandler(runtime core.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		request, ok := readGeneration(w, r)
		if !ok {
			return
		}
		text, err := runtime.Generate(r.Context(), request.Model, request.Prompt, request.MaxTokens)
		if err != nil {
			status, message := generationFailure(err)
			failure(w, status, message)
			return
		}
		writeJSON(w, 200, map[string]string{"text": text})
	}
}

func streamGenerationHandler(runtime core.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		request, ok := readGeneration(w, r)
		if !ok {
			return
		}
		serveEvents(w, r, generationEvent{Stage: "starting"}, generationEvent{Stage: "heartbeat"}, func(ctx context.Context, emit func(any)) {
			text, err := runtime.GenerateStream(ctx, request.Model, request.Prompt, request.MaxTokens, func(delta string) {
				emit(generationEvent{Stage: "delta", Text: delta})
			})
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				status, message := generationFailure(err)
				emit(generationEvent{Stage: "error", Error: message, Status: status})
				return
			}
			emit(generationEvent{Stage: "completed", Text: text})
		})
	}
}
