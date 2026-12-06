package core

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (r Runtime) Chat(ctx context.Context, id string, messages []ChatMessage, maxTokens int, emit func(string)) (backend.TextResult, error) {
	model, err := r.Store.Model(ctx, id)
	if err != nil {
		return backend.TextResult{}, err
	}
	prompt, stops, err := renderChat(model.ChatTemplate, messages)
	if err != nil {
		return backend.TextResult{}, err
	}
	return r.completeModel(ctx, model, backend.TextRequest{Prompt: prompt, MaxTokens: maxTokens, StopSequences: stops, OnDelta: emit})
}

func renderChat(template string, messages []ChatMessage) (string, []string, error) {
	var start, endRole, endTurn string
	var stops, reserved []string
	switch template {
	case manifest.ChatML:
		start, endRole, endTurn = "<|im_start|>", "\n", "<|im_end|>\n"
		stops = []string{"<|im_end|>", "<|im_start|>", "<|endoftext|>"}
		reserved = stops
	case manifest.Llama3Chat:
		// llama-completion lets the model tokenizer add any required BOS.
		start, endRole, endTurn = "<|start_header_id|>", "<|end_header_id|>\n\n", "<|eot_id|>"
		stops = []string{"<|eot_id|>", "<|eom_id|>", "<|end_of_text|>", "<|start_header_id|>", "<|python_tag|>"}
		reserved = append([]string{"<|begin_of_text|>", "<|end_header_id|>"}, stops...)
	default:
		return "", nil, fmt.Errorf("%w: model manifest must declare a supported chatTemplate", backend.ErrInvalidRequest)
	}
	if len(messages) == 0 || len(messages) > 32 {
		return "", nil, fmt.Errorf("%w: chat requires 1–32 messages", backend.ErrInvalidRequest)
	}
	var prompt strings.Builder
	nextRole := "user"
	for i, msg := range messages {
		if msg.Role != nextRole && !(i == 0 && msg.Role == "system") {
			return "", nil, fmt.Errorf("%w: chat requires an optional first system message and alternating user and assistant messages", backend.ErrInvalidRequest)
		}
		if len(msg.Content) > 8192 || strings.TrimSpace(msg.Content) == "" || !utf8.ValidString(msg.Content) || strings.ContainsRune(msg.Content, 0) {
			return "", nil, fmt.Errorf("%w: chat messages require nonempty UTF-8 text without NUL", backend.ErrInvalidRequest)
		}
		for _, token := range reserved {
			if strings.Contains(msg.Content, token) {
				return "", nil, fmt.Errorf("%w: chat message contains a reserved template token", backend.ErrInvalidRequest)
			}
		}
		prompt.WriteString(start + msg.Role + endRole + msg.Content + endTurn)
		if prompt.Len() > 8192 {
			return "", nil, fmt.Errorf("%w: formatted chat prompt exceeds 8192 bytes", backend.ErrInvalidRequest)
		}
		if msg.Role == "user" {
			nextRole = "assistant"
		} else {
			nextRole = "user"
		}
	}
	if nextRole != "assistant" {
		return "", nil, fmt.Errorf("%w: the final chat message must be from the user", backend.ErrInvalidRequest)
	}
	prompt.WriteString(start + "assistant" + endRole)
	if prompt.Len() > 8192 {
		return "", nil, fmt.Errorf("%w: formatted chat prompt exceeds 8192 bytes", backend.ErrInvalidRequest)
	}
	return prompt.String(), stops, nil
}
