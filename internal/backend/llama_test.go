package backend

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLlamaWorkerUsesPrivateCache(t *testing.T) {
	t.Setenv("LLAMA_CACHE", "parent-cache")
	t.Setenv("HF_TOKEN", "parent-token")
	dir := t.TempDir()
	env := llamaWorkerEnv(dir)
	if !slices.Contains(env, "LLAMA_CACHE="+dir) {
		t.Fatalf("worker cache was not set to the private directory: %v", env)
	}
	if slices.Contains(env, "LLAMA_CACHE=parent-cache") || slices.Contains(env, "HF_TOKEN=parent-token") {
		t.Fatal("worker inherited parent cache or credentials")
	}
}

func TestUnavailableBackend(t *testing.T) {
	worker := NewLlama(filepath.Join(t.TempDir(), "missing"))
	if worker.Available() {
		t.Fatal("missing backend reported available")
	}
	_, err := worker.Generate(t.Context(), TextRequest{Prompt: "Hello", MaxTokens: 2})
	if err != ErrUnavailable {
		t.Fatalf("expected unavailable, got %v", err)
	}
}

func TestRealLlama(t *testing.T) {
	executable, model := os.Getenv("TINYDOT_TEST_LLAMA"), os.Getenv("TINYDOT_TEST_GGUF")
	if executable == "" || model == "" {
		t.Skip("set TINYDOT_TEST_LLAMA and TINYDOT_TEST_GGUF to exercise a real local worker")
	}
	path, err := filepath.Abs(model)
	if err != nil {
		t.Fatal(err)
	}
	text, err := NewLlama(executable).Generate(t.Context(), TextRequest{Artifact: path, Prompt: "Once upon a time", MaxTokens: 24})
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(text.Text) == "" {
		t.Fatal("worker returned empty text")
	}
	t.Logf("worker output: %q", text.Text)
}
