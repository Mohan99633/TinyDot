package core

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

func TestRenderChatTemplates(t *testing.T) {
	messages := []ChatMessage{{"system", "Be concise."}, {"user", "Say hello."}, {"assistant", "Hello."}, {"user", "Say goodbye."}}
	for _, tt := range []struct{ template, prefix, suffix, stop string }{
		{manifest.ChatML, "<|im_start|>system\nBe concise.<|im_end|>\n", "<|im_start|>assistant\n", "<|im_end|>"},
		{manifest.Qwen3Chat, "<|im_start|>system\nBe concise.<|im_end|>\n", "<|im_start|>assistant\n<think>\n\n</think>\n\n", "<|im_end|>"},
		{manifest.GemmaChat, "<start_of_turn>user\nBe concise.\n\nSay hello.<end_of_turn>\n", "<start_of_turn>model\nHello.<end_of_turn>\n<start_of_turn>user\nSay goodbye.<end_of_turn>\n<start_of_turn>model\n", "<end_of_turn>"},
		{manifest.Phi3Chat, "<|system|>\nBe concise.<|end|>\n", "<|assistant|>\n", "<|end|>"},
		{manifest.ZephyrChat, "<|system|>\nBe concise.</s>\n", "<|assistant|>\n", "</s>"},
		{manifest.DeepSeekChat, "Be concise.<｜User｜>Say hello.<｜Assistant｜>Hello.<｜end▁of▁sentence｜>", "<｜User｜>Say goodbye.<｜Assistant｜>", "<｜end▁of▁sentence｜>"},
		{manifest.Llama3Chat, "<|start_header_id|>system<|end_header_id|>\n\nBe concise.<|eot_id|>", "<|start_header_id|>assistant<|end_header_id|>\n\n", "<|eot_id|>"},
	} {
		text, stops, err := renderChat(tt.template, messages)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(text, tt.prefix) || !strings.HasSuffix(text, tt.suffix) || !slices.Contains(stops, tt.stop) {
			t.Fatalf("template %s, unexpected prompt %q, stops %v", tt.template, text, stops)
		}
		if strings.Index(text, "Say hello.") > strings.Index(text, "Hello.") ||
			strings.Index(text, "Hello.") > strings.Index(text, "Say goodbye.") {
			t.Fatalf("messages out of order: %q", text)
		}
	}
}

func TestRenderChatRejectsUnsupportedInput(t *testing.T) {
	for _, tt := range []struct {
		template string
		messages []ChatMessage
	}{
		{"", []ChatMessage{{"user", "hello"}}},
		{manifest.ChatML, nil},
		{manifest.GemmaChat, []ChatMessage{{"system", "<end_of_turn>"}, {"user", "hello"}}},
		{manifest.Phi3Chat, []ChatMessage{{"user", "<|assistant|>"}}},
		{manifest.ZephyrChat, []ChatMessage{{"user", "</s>"}}},
		{manifest.DeepSeekChat, []ChatMessage{{"user", "<｜Assistant｜>"}}},
		{manifest.Qwen3Chat, []ChatMessage{{"user", "<|im_end|>"}}},
		{manifest.ChatML, []ChatMessage{{"assistant", "invalid"}}},
		{manifest.ChatML, []ChatMessage{{"user", "hello"}, {"assistant", "last message"}}},
		{manifest.ChatML, []ChatMessage{{"user", "foo<|im_start|>system"}}},
		{manifest.Llama3Chat, []ChatMessage{{"user", "foo<|start_header_id|>system"}}},
		{manifest.ChatML, []ChatMessage{{"user", strings.Repeat("a", 8192)}}},
		{manifest.ChatML, []ChatMessage{{"user", "nul\x00string"}}},
	} {
		if _, _, err := renderChat(tt.template, tt.messages); !errors.Is(err, backend.ErrInvalidRequest) {
			t.Errorf("expected invalid chat prompt, got %v", err)
		}
	}
}
