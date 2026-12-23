package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mohan99633/TinyDot/internal/manifest"
)

func TestCatalog(t *testing.T) {
	entries, err := List()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 101 {
		t.Fatalf("only %d entries", len(entries))
	}
	for _, e := range entries {
		m := e.Manifest
		if !strings.HasPrefix(e.Upstream, m.Publisher+"/") || strings.Count(e.Upstream, "/") != 1 {
			t.Fatalf("bad upstream for %s", m.ID)
		}
		if m.Task != manifest.TextGeneration || m.ChatTemplate == "" || m.Artifact.URL == "" {
			t.Fatalf("incomplete %s", m.ID)
		}
	}
	if _, err := Lookup("missing"); err == nil {
		t.Fatal("accepted unknown model")
	}
}

func TestPresets(t *testing.T) {
	files, err := filepath.Glob("../../examples/*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		f, err := os.Open(file)
		if err != nil {
			t.Fatal(err)
		}
		m, err := manifest.Read(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if m.Task != manifest.TextGeneration {
			continue
		}
		got, err := Lookup(m.ID)
		if err != nil || got != m {
			t.Errorf("preset mismatch for %s: %v", m.ID, err)
		}
	}
}
