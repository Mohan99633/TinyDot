package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mohan99633/TinyDot/internal/artifact"
	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

func TestChatCommandUsesDeclaredTemplate(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TINYDOT_HOME", dir)
	t.Setenv("TINYDOT_LLAMA", filepath.Join(dir, "unavailable"))
	data := []byte("GGUF")
	path := filepath.Join(dir, "fixture.gguf")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := artifact.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	fixture := manifest.Manifest{
		SchemaVersion: 1, ID: "plain", Name: "Fixture", Publisher: "TinyDot", Architecture: "llama",
		Task: "text-generation", Backend: "llama.cpp", License: "Apache-2.0", Quantization: "F32",
		Artifact: manifest.Artifact{Format: "gguf", SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), Bytes: int64(len(data))},
	}
	if err := store.Install(t.Context(), fixture, path); err != nil {
		t.Fatal(err)
	}
	err = run(t.Context(), []string{"chat", "plain", "hello"})
	if !errors.Is(err, backend.ErrInvalidRequest) || !strings.Contains(err.Error(), "chatTemplate") {
		t.Fatalf("chat without a template: %v", err)
	}
	fixture.ID, fixture.ChatTemplate = "chat", manifest.ChatML
	if err := store.Install(t.Context(), fixture, path); err != nil {
		t.Fatal(err)
	}
	err = run(t.Context(), []string{"chat", "--max-tokens", "24", "chat", "<|im_start|>"})
	if !errors.Is(err, backend.ErrInvalidRequest) || !strings.Contains(err.Error(), "reserved template token") {
		t.Fatalf("chat with a reserved delimiter: %v", err)
	}
}
