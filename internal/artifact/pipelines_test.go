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
