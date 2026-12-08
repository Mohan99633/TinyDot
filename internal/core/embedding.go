package core

import (
	"context"
	"fmt"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

func (r Runtime) WithEmbeddingWorker(worker backend.EmbeddingWorker) Runtime {
	r.embedder = worker
	return r
}

func (r Runtime) EmbeddingsAvailable() bool { return r.embedder != nil }

func (r Runtime) Embed(ctx context.Context, id string, inputs []string) ([][]float64, error) {
	request := backend.EmbeddingRequest{Inputs: inputs}
	if err := request.Validate(); err != nil {
		return nil, err
	}
	model, err := r.Store.Model(ctx, id)
	if err != nil {
		return nil, err
	}
	if model.Task != manifest.Embeddings {
		return nil, fmt.Errorf("%w: model is not an embeddings model", backend.ErrInvalidRequest)
	}
	if !r.EmbeddingsAvailable() {
		return nil, backend.ErrEmbeddingUnavailable
	}
	request.Artifact, err = r.Store.Blob(model.Artifact.SHA256)
	if err != nil {
		return nil, err
	}
	if err := r.acquireEncoder(ctx, model); err != nil {
		return nil, err
	}
	defer r.text.release()
	return r.embedder.Embed(ctx, request)
}

func (r Runtime) acquireEncoder(ctx context.Context, model manifest.Manifest) error {
	if err := r.text.acquire(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		r.text.release()
		return err
	}
	needed := uint64(model.Artifact.Bytes) + textMemoryReserve
	if available := r.availableMemory(); available != nil && *available < needed {
		if resident, ok := r.worker.(interface{ KeepArtifact(string) bool }); ok && resident.KeepArtifact("") {
			if refreshed := r.availableMemory(); refreshed != nil {
				available = refreshed
			}
		}
		if *available < needed {
			r.text.release()
			return fmt.Errorf("%w (%d bytes estimated, %d available)", ErrMemory, needed, *available)
		}
	}
	return nil
}
