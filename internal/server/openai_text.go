package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Mohan99633/TinyDot/internal/artifact"
	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/core"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

type openAIModel struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	OwnedBy string `json:"owned_by"`
}

func compatibleModel(m manifest.Manifest) openAIModel {
	// The local inventory has no creation time for imported models.
	return openAIModel{ID: m.ID, Object: "model", OwnedBy: m.Publisher}
}

func openAIListModels(store *artifact.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		models, err := store.List(r.Context())
		if err != nil {
			openAIFailure(w, 500, "could not list installed models")
			return
		}
		list := make([]openAIModel, 0, len(models))
		for _, model := range models {
			list = append(list, compatibleModel(model))
		}
		writeJSON(w, 200, struct {
			Object string        `json:"object"`
			Data   []openAIModel `json:"data"`
		}{Object: "list", Data: list})
	}
}

func openAIGetModel(store *artifact.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		model, err := store.Model(r.Context(), r.PathValue("model"))
		switch {
		case err == nil:
			writeJSON(w, 200, compatibleModel(model))
		case errors.Is(err, os.ErrNotExist):
			openAIFailure(w, 404, "model is not installed")
		default:
			openAIFailure(w, 500, "could not read installed model")
		}
	}
}

type completionRequest struct {
	Model     string `json:"model"`
	Prompt    string `json:"prompt"`
	MaxTokens *int   `json:"max_tokens"`
	N         *int   `json:"n"`
	Stream    bool   `json:"stream"`
}

type completionChoice struct {
	Index        int     `json:"index"`
	Text         string  `json:"text"`
	Logprobs     *string `json:"logprobs"`
	FinishReason *string `json:"finish_reason"`
}

type completionResponse struct {
	ID      string             `json:"id"`
	Object  string             `json:"object"`
	Created int64              `json:"created"`
	Model   string             `json:"model"`
	Choices []completionChoice `json:"choices"`
}

func readOpenAIJSON(w http.ResponseWriter, r *http.Request, request any, message string) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		openAIFailure(w, 415, "expected application/json")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	parser := json.NewDecoder(r.Body)
	parser.DisallowUnknownFields()
	if err := parser.Decode(request); err != nil {
		openAIFailure(w, 400, message)
		return false
	}
	if err := parser.Decode(new(any)); err != io.EOF {
		openAIFailure(w, 400, "expected one JSON request")
		return false
	}
	return true
}

func readCompletion(w http.ResponseWriter, r *http.Request) (completionRequest, int, bool) {
	var request completionRequest
	if !readOpenAIJSON(w, r, &request, "expected one text completion request with a string prompt and supported fields") {
		return request, 0, false
	}
	tokens := 128
	if request.MaxTokens != nil {
		tokens = *request.MaxTokens
	}
	if !manifest.ValidID(request.Model) || (request.N != nil && *request.N != 1) {
		openAIFailure(w, 400, "expected a local model ID and a single completion")
		return request, 0, false
	}
	if err := (backend.TextRequest{Prompt: request.Prompt, MaxTokens: tokens}).Validate(); err != nil {
		openAIFailure(w, 400, err.Error())
		return request, 0, false
	}
	return request, tokens, true
}

func openAICompletions(runtime core.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		request, tokens, ok := readCompletion(w, r)
		if !ok {
			return
		}
		base := completionResponse{
			ID: "cmpl-" + rand.Text(), Object: "text_completion",
			Created: time.Now().Unix(), Model: request.Model,
		}
		if request.Stream {
			streamOpenAICompletion(w, r, runtime, request, tokens, base)
			return
		}
		result, err := runtime.Complete(r.Context(), request.Model, request.Prompt, tokens, nil)
		if err != nil {
			status, message := generationFailure(err)
			openAIFailure(w, status, message)
			return
		}
		base.Choices = []completionChoice{{Text: result.Text, FinishReason: &result.FinishReason}}
		writeJSON(w, 200, base)
	}
}

type sseFrame string

func streamOpenAICompletion(w http.ResponseWriter, r *http.Request, runtime core.Runtime, request completionRequest, tokens int, base completionResponse) {
	serveOpenAIText(w, r, nil, func(ctx context.Context, emit func(string)) (backend.TextResult, error) {
		return runtime.Complete(ctx, request.Model, request.Prompt, tokens, emit)
	}, func(text string, reason *string) any {
		response := base
		response.Choices = []completionChoice{{Text: text, FinishReason: reason}}
		return response
	})
}

func serveOpenAIText(w http.ResponseWriter, r *http.Request, first any,
	complete func(context.Context, func(string)) (backend.TextResult, error),
	eventFor func(string, *string) any,
) {
	encode := func(event any) error {
		if frame, ok := event.(sseFrame); ok {
			_, err := io.WriteString(w, string(frame))
			return err
		}
		body, err := json.Marshal(event)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "data: %s\n\n", body)
		return err
	}
	serveEventStream(w, r, "text/event-stream", sseFrame(": started\n\n"), sseFrame(": keep-alive\n\n"), encode, func(ctx context.Context, emit func(any)) {
		var sent strings.Builder
		started := false
		send := func(text string, reason *string) {
			if !started && first != nil {
				emit(first)
			}
			started = true
			emit(eventFor(text, reason))
		}
		result, err := complete(ctx, func(delta string) {
			sent.WriteString(delta)
			send(delta, nil)
		})
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			status, message := generationFailure(err)
			emit(openAIErrorBody(status, message))
			return
		}
		tail, ok := strings.CutPrefix(result.Text, sent.String())
		if !ok {
			emit(openAIErrorBody(502, "worker returned inconsistent completion text"))
			return
		}
		send(tail, &result.FinishReason)
		emit(sseFrame("data: [DONE]\n\n"))
	})
}
