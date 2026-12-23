package catalog

import (
	"encoding/json"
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

func TestDuplicateEntries(t *testing.T) {
	rows, err := List()
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"id", "upstream", "digest", "url", "template"} {
		t.Run(field, func(t *testing.T) {
			pair := []Entry{rows[0], rows[1]}
			switch field {
			case "id":
				pair[1].Manifest.ID = pair[0].Manifest.ID
			case "upstream":
				pair[1].Upstream = strings.ToUpper(pair[0].Upstream)
			case "digest":
				pair[1].Manifest.Artifact.SHA256 = pair[0].Manifest.Artifact.SHA256
			case "url":
				pair[1].Manifest.Artifact.URL = ""
			case "template":
				pair[1].Manifest.ChatTemplate = ""
			}
			raw, err := json.Marshal(pair)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := parse(string(raw)); err == nil {
				t.Fatal("invalid catalog accepted")
			}
		})
	}
}
