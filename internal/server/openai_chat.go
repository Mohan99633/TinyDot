package server

import (
	"context"
	"crypto/rand"
	"net/http"
	"time"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/core"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

type chatRequest struct {
	Model               string             `json:"model"`
	Messages            []core.ChatMessage `json:"messages"`
	MaxTokens           *int               `json:"max_tokens"`
	MaxCompletionTokens *int               `json:"max_completion_tokens"`
	N                   *int               `json:"n"`
	Stream              bool               `json:"stream"`
}

type chatChoice struct {
	Index        int               `json:"index"`
	Message      *core.ChatMessage `json:"message,omitempty"`
	Delta        *chatDelta        `json:"delta,omitempty"`
	FinishReason *string           `json:"finish_reason"`
}

type chatDelta struct {
	Role    string `json:"role,omitempty"`
	Content string `json:"content,omitempty"`
}

type chatResponse struct {
	ID      string       `json:"id"`
	Object  string       `json:"object"`
	Created int64        `json:"created"`
	Model   string       `json:"model"`
	Choices []chatChoice `json:"choices"`
}

func openAIChatCompletions(runtime core.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request chatRequest
		if !readOpenAIJSON(w, r, &request, "expected one chat request with text messages and supported fields") {
			return
		}
		if !manifest.ValidID(request.Model) || (request.N != nil && *request.N != 1) {
			openAIFailure(w, 400, "expected a local model ID and a single completion")
			return
		}
		tokens := 128
		switch {
		case request.MaxTokens != nil && request.MaxCompletionTokens != nil:
			openAIFailure(w, 400, "specify max_tokens or max_completion_tokens")
			return
		case request.MaxTokens != nil:
			tokens = *request.MaxTokens
		case request.MaxCompletionTokens != nil:
			tokens = *request.MaxCompletionTokens
		}
		if tokens < 1 || tokens > 512 || len(request.Messages) < 1 || len(request.Messages) > 32 {
			openAIFailure(w, 400, "expected 1–32 messages and a completion limit of 1–512 tokens")
			return
		}
		base := chatResponse{
			ID: "chatcmpl-" + rand.Text(), Object: "chat.completion", Created: time.Now().Unix(), Model: request.Model,
		}
		complete := func(ctx context.Context, emit func(string)) (backend.TextResult, error) {
			return runtime.Chat(ctx, request.Model, request.Messages, tokens, emit)
		}
		if request.Stream {
			base.Object = "chat.completion.chunk"
			first := base
			first.Choices = []chatChoice{{Delta: &chatDelta{Role: "assistant"}}}
			serveOpenAIText(w, r, first, complete, func(text string, reason *string) any {
				event := base
				event.Choices = []chatChoice{{Delta: &chatDelta{Content: text}, FinishReason: reason}}
				return event
			})
			return
		}
		result, err := complete(r.Context(), nil)
		if err != nil {
			status, message := generationFailure(err)
			openAIFailure(w, status, message)
			return
		}
		base.Choices = []chatChoice{{Message: &core.ChatMessage{Role: "assistant", Content: result.Text}, FinishReason: &result.FinishReason}}
		writeJSON(w, 200, base)
	}
}
