package artifact

import (
	"errors"
	"os"
	"testing"

	"github.com/Mohan99633/TinyDot/internal/pipeline"
)

func TestSavedPipelinePersistsInExistingModelStore(t *testing.T) {
	root := t.TempDir()
	store, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a store created before the pipeline table was added.
	_, err = store.db.ExecContext(t.Context(), "DROP TABLE pipelines")
	store.Close()
	if err != nil {
		t.Fatal(err)
	}
	store, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	definition := pipeline.Definition{SchemaVersion: 1, ID: "docs", Task: "retrieval",
		EmbeddingModel: "bge", RerankingModel: "jina", CandidateCount: 4, TopN: 2}
	err = store.SavePipeline(t.Context(), definition)
	store.Close()
	if err != nil {
		t.Fatal(err)
	}
	store, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	saved, err := store.Pipeline(t.Context(), definition.ID)
	if err != nil || saved != definition {
		t.Fatalf("reopened pipeline: %+v, %v", saved, err)
	}
	if err := store.DeletePipeline(t.Context(), definition.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pipeline(t.Context(), definition.ID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted pipeline lookup: %v", err)
	}
}

func TestConcurrentPipelineEdits(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	initial := pipeline.Definition{SchemaVersion: 1, ID: "docs", Task: "retrieval",
		EmbeddingModel: "bge", RerankingModel: "jina", CandidateCount: 4, TopN: 2}
	if err := store.SavePipeline(t.Context(), initial); err != nil {
		t.Fatal(err)
	}
	edits := []pipeline.Definition{initial, initial}
	edits[0].TopN = 1
	edits[1].AnswerModel = "chat"
	results := make(chan error, 2)
	for _, edit := range edits {
		go func() { results <- store.UpdatePipeline(t.Context(), initial, edit) }()
	}
	var wins, conflicts int
	for range edits {
		switch err := <-results; {
		case err == nil:
			wins++
		case errors.Is(err, ErrPipelineChanged):
			conflicts++
		default:
			t.Fatal(err)
		}
	}
	saved, err := store.Pipeline(t.Context(), initial.ID)
	if err != nil || wins != 1 || conflicts != 1 || (saved != edits[0] && saved != edits[1]) {
		t.Fatalf("wins=%d conflicts=%d saved=%+v err=%v", wins, conflicts, saved, err)
	}
}
