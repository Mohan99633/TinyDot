package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Mohan99633/TinyDot/internal/manifest"
	"github.com/Mohan99633/TinyDot/internal/pipeline"
)

type modelSummary struct {
	ID       string `json:"id"`
	Task     string `json:"task"`
	License  string `json:"license"`
	Revision string `json:"revision,omitempty"`
	Bytes    int64  `json:"bytes"`
	HasURL   bool   `json:"hasURL"`
}

func validateFiles(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("validate", flag.ContinueOnError)
	path := flags.String("pipeline", "", "check a retrieval definition against the supplied model manifests")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() == 0 || (flags.NFlag() != 0 && *path == "") {
		return errors.New("usage: tinydot validate [--pipeline DEFINITION] MANIFEST [MANIFEST ...]")
	}
	var report struct {
		Models      []modelSummary `json:"models"`
		UniqueBytes int64          `json:"uniqueArtifactBytes"`
		Pipeline    string         `json:"pipeline,omitempty"`
	}
	models := make(map[string]manifest.Manifest)
	sizes := make(map[string]int64)
	for _, name := range flags.Args() {
		raw, err := readDefinitionFile(name, manifest.MaxBytes)
		if err != nil {
			return err
		}
		m, err := manifest.Read(bytes.NewReader(raw))
		if err != nil {
			return fmt.Errorf("%q: %w", name, err)
		}
		if _, ok := models[m.ID]; ok {
			return fmt.Errorf("duplicate model ID %q", m.ID)
		}
		models[m.ID] = m
		for _, a := range []*manifest.Artifact{&m.Artifact, m.Projector} {
			if a == nil {
				continue
			}
			if size, ok := sizes[a.SHA256]; ok {
				if size != a.Bytes {
					return fmt.Errorf("conflicting sizes for artifact %s", a.SHA256)
				}
				continue
			}
			sizes[a.SHA256] = a.Bytes
			report.UniqueBytes += a.Bytes
		}
		report.Models = append(report.Models, modelSummary{m.ID, m.Task, m.License, m.Revision, m.TotalBytes(), m.Artifact.URL != ""})
	}
	if *path != "" {
		raw, err := readDefinitionFile(*path, 4<<10)
		if err != nil {
			return err
		}
		var d pipeline.Definition
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&d); err != nil {
			return fmt.Errorf("decode pipeline: %w", err)
		}
		if dec.Decode(new(any)) != io.EOF {
			return errors.New("expected one pipeline definition")
		}
		if err := d.Validate(); err != nil {
			return err
		}
		for _, stage := range []struct{ id, task string }{{d.EmbeddingModel, manifest.Embeddings}, {d.RerankingModel, manifest.Reranking}, {d.AnswerModel, manifest.TextGeneration}} {
			if stage.id == "" {
				continue
			}
			m, ok := models[stage.id]
			if !ok {
				return fmt.Errorf("missing %s manifest for %q", stage.task, stage.id)
			}
			if m.Task != stage.task {
				return fmt.Errorf("model %q must support %s", stage.id, stage.task)
			}
			if stage.task == manifest.TextGeneration && m.ChatTemplate == "" {
				return fmt.Errorf("answer model %q requires a chat template", stage.id)
			}
		}
		report.Pipeline = d.ID
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}

func readDefinitionFile(name string, limit int64) ([]byte, error) {
	info, err := os.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("%q: expected a regular file up to %d bytes", name, limit)
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("%q exceeds %d bytes", name, limit)
	}
	return raw, nil
}
