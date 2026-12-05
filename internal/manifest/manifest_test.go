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
