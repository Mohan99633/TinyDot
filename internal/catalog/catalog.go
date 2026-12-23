// Package catalog exposes pinned, opt-in chat downloads without network discovery.
package catalog

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/Mohan99633/TinyDot/internal/manifest"
)

//go:embed models.json
var data string

type Entry struct {
	Category string            `json:"category"`
	Upstream string            `json:"upstream"`
	Manifest manifest.Manifest `json:"manifest"`
}

var load = sync.OnceValues(func() ([]Entry, error) { return parse(data) })

func List() ([]Entry, error) {
	entries, err := load()
	// Chat manifests are value types with no projector.
	return slices.Clone(entries), err
}

func parse(raw string) ([]Entry, error) {
	var entries []Entry
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&entries); err != nil {
		return nil, err
	}
	ids, sources, hashes := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, e := range entries {
		m := e.Manifest
		if err := m.Validate(); err != nil {
			return nil, fmt.Errorf("catalog model %q: %w", m.ID, err)
		}
		source := strings.ToLower(e.Upstream)
		if e.Category == "" || source == "" || m.Artifact.URL == "" || m.ChatTemplate == "" || ids[m.ID] || sources[source] || hashes[m.Artifact.SHA256] {
			return nil, fmt.Errorf("incomplete or duplicate catalog entry %q", m.ID)
		}
		ids[m.ID], sources[source], hashes[m.Artifact.SHA256] = true, true, true
	}
	return entries, nil
}

func Lookup(id string) (manifest.Manifest, error) {
	entries, err := load()
	if err != nil {
		return manifest.Manifest{}, err
	}
	for _, e := range entries {
		if e.Manifest.ID == id {
			return e.Manifest, nil
		}
	}
	return manifest.Manifest{}, fmt.Errorf("unknown catalog model %q; see tinydot catalog", id)
}
