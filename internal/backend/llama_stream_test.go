package backend

import (
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCompletionOutputPreservesUTF8AndHidesTerminalMarker(t *testing.T) {
	var preview strings.Builder
	writer := completionOutput{output: &boundedOutput{limit: 1024}, emit: func(delta string) {
		if !utf8.ValidString(delta) {
			t.Fatalf("invalid UTF-8: %q", delta)
		}
		preview.WriteString(delta)
	}}
	body := "An incremental output with café and 日本語."
	raw := "  " + body + strings.Repeat(" ", 24) + endOfTextMarker + "\n\n"
	for _, b := range []byte(raw) {
		if _, err := writer.Write([]byte{b}); err != nil {
			t.Fatal(err)
		}
	}
	if got := preview.String(); got != body {
		t.Fatalf("preview = %q, want %q", got, body)
	}
}

func TestRealLlamaStreamsProvisionalText(t *testing.T) {
	executable, model := os.Getenv("TINYDOT_TEST_LLAMA"), os.Getenv("TINYDOT_TEST_GGUF")
	if executable == "" || model == "" {
		t.Skip("set TINYDOT_TEST_LLAMA and TINYDOT_TEST_GGUF to exercise the real model")
	}
	var preview strings.Builder
	full, err := NewLlama(executable).Generate(t.Context(), TextRequest{
		Artifact: model, Prompt: "Once upon a time", MaxTokens: 80,
		OnDelta: func(delta string) { preview.WriteString(delta) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Len() == 0 || !strings.HasPrefix(full.Text, preview.String()) {
		t.Fatalf("preview %q is not a nonempty prefix of %q", preview.String(), full.Text)
	}
}

func TestCompletionOutputStopsBeforeSplitChatDelimiter(t *testing.T) {
	var preview strings.Builder
	writer := completionOutput{
		output: &boundedOutput{limit: 1024}, emit: func(delta string) { preview.WriteString(delta) },
		stops: []string{"<|im_end|>"},
	}
	for _, chunk := range []string{"A visible answer before the stop token.", "\n<|im", "_end|>ignored role text"} {
		if _, err := writer.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	if got := preview.String(); got != "A visible answer before the stop token." {
		t.Fatalf("unexpected streamed chat text %q", got)
	}
	raw, stopped := cutAtStop(writer.output.Bytes(), writer.stops)
	if !stopped || strings.TrimSpace(string(raw)) != preview.String() {
		t.Fatalf("final stop handling failed: %q, %t", raw, stopped)
	}
}
