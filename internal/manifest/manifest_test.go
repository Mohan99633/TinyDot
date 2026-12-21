package manifest

import (
	"strings"
	"testing"
)

func TestRemoteManifestRequiresPinnedRevision(t *testing.T) {
	ref := strings.Repeat("a", 40)
	m := Manifest{SchemaVersion: 1, ID: "model", Name: "Example", Publisher: "TinyDot", Source: "https://huggingface.co/example/model",
		Revision: ref, Architecture: "llama", Task: "text-generation", Backend: "llama.cpp", License: "MIT", Quantization: "F32",
		Artifact: Artifact{Format: "gguf", Bytes: 5, SHA256: strings.Repeat("b", 64), URL: "https://huggingface.co/example/model/resolve/" + ref + "/weights.gguf"}}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	m.Artifact.URL = strings.Replace(m.Artifact.URL, ref, "main", 1)
	if err := m.Validate(); err == nil {
		t.Fatal("moving branch accepted")
	}
	m.Artifact.URL = "https://huggingface.co/example/model/resolve/" + ref + "/%2e%2e/weights.gguf"
	if err := m.Validate(); err == nil {
		t.Fatal("traversal path accepted")
	}
}

func TestOversizedManifest(t *testing.T) {
	if _, err := Read(strings.NewReader(strings.Repeat(" ", MaxBytes+1))); err == nil {
		t.Fatal("oversized manifest accepted")
	}
}

func TestLocalVariantGroupRequiresPinnedSource(t *testing.T) {
	m := Manifest{SchemaVersion: 1, ID: "model", Name: "Example", Publisher: "TinyDot", Architecture: "llama",
		Task: "text-generation", Backend: "llama.cpp", License: "MIT", Quantization: "F32",
		Artifact: Artifact{Format: "gguf", Bytes: 5, SHA256: strings.Repeat("b", 64)}}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	m.VariantGroup = "example"
	if err := m.Validate(); err == nil {
		t.Fatal("unpinned variant group accepted")
	}
	m.Source = "https://huggingface.co/example/model"
	m.Revision = strings.Repeat("a", 40)
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	m.VariantGroup = "invalid group"
	if err := m.Validate(); err == nil {
		t.Fatal("invalid group accepted")
	}
}

func TestQwen2TextManifests(t *testing.T) {
	m := Manifest{SchemaVersion: 1, ID: "qwen", Name: "Qwen", Publisher: "Qwen", Architecture: "qwen2", Task: TextGeneration, Backend: "llama.cpp", License: "Apache-2.0", Quantization: "Q4_K_M", Artifact: Artifact{Format: "gguf", Bytes: 64, SHA256: strings.Repeat("a", 64)}}
	for _, template := range []string{"", ChatML} {
		m.ChatTemplate = template
		if err := m.Validate(); err != nil {
			t.Fatal(err)
		}
	}
	m.ChatTemplate = Llama3Chat
	if m.Validate() == nil {
		t.Fatal("accepted Llama 3 template for Qwen2")
	}
	m.ChatTemplate = ""
	m.Task = Embeddings
	if m.Validate() == nil {
		t.Fatal("accepted a Qwen2 embedding model")
	}
}
