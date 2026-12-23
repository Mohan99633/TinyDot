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
	case manifest.ChatML, manifest.Qwen3Chat:
		start, endRole, endTurn = "<|im_start|>", "\n", "<|im_end|>\n"
		stops = []string{"<|im_end|>", "<|im_start|>", "<|endoftext|>"}
		reserved = stops
	case manifest.Phi3Chat, manifest.ZephyrChat:
		start, endRole, endTurn = "<|", "|>\n", "<|end|>\n"
		if template == manifest.ZephyrChat {
			endTurn = "</s>\n"
		}
		stops = []string{strings.TrimSpace(endTurn), "<|user|>", "<|assistant|>", "<|system|>", "<|endoftext|>"}
		reserved = append([]string{"<s>", "</s>"}, stops...)
	case manifest.GemmaChat:
		start, endRole, endTurn = "<start_of_turn>", "\n", "<end_of_turn>\n"
		stops = []string{"<end_of_turn>", "<start_of_turn>", "<eos>"}
		reserved = append([]string{"<bos>"}, stops...)
	case manifest.DeepSeekChat:
		stops = []string{"<｜end▁of▁sentence｜>", "<｜User｜>", "<｜Assistant｜>"}
		reserved = append([]string{"<｜begin▁of▁sentence｜>"}, stops...)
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
	assistant := start + "assistant" + endRole
	if template == manifest.GemmaChat {
		assistant = start + "model" + endRole
	}
	if template == manifest.DeepSeekChat {
		assistant = "<｜Assistant｜>"
	}
	var prompt strings.Builder
	var system string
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
		switch {
		case template == manifest.DeepSeekChat:
			switch msg.Role {
			case "system":
				prompt.WriteString(msg.Content)
			case "user":
				prompt.WriteString("<｜User｜>" + msg.Content)
			case "assistant":
				prompt.WriteString(assistant + msg.Content + "<｜end▁of▁sentence｜>")
			}
		case template == manifest.GemmaChat && msg.Role == "system":
			// Gemma expects system instructions inside the first user turn.
			system = msg.Content + "\n\n"
		case msg.Role == "assistant":
			prompt.WriteString(assistant + msg.Content + endTurn)
		default:
			prompt.WriteString(start + msg.Role + endRole + system + msg.Content + endTurn)
			system = ""
		}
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
	prompt.WriteString(assistant)
	if template == manifest.Qwen3Chat {
		// Request direct answers from hybrid Qwen3 checkpoints.
		prompt.WriteString("<think>\n\n</think>\n\n")
	}
	if prompt.Len() > 8192 {
		return "", nil, fmt.Errorf("%w: formatted chat prompt exceeds 8192 bytes", backend.ErrInvalidRequest)
	}
	return prompt.String(), stops, nil
}
