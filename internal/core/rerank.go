package core

import (
	"context"
	"fmt"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

func (r Runtime) WithRerankWorker(worker backend.RerankWorker) Runtime {
	r.reranker = worker
	return r
}

func (r Runtime) RerankingAvailable() bool { return r.reranker != nil }

func (r Runtime) Rerank(ctx context.Context, id string, query string, documents []string) ([]float64, error) {
	request := backend.RerankRequest{Query: query, Documents: documents}
	if err := request.Validate(); err != nil {
		return nil, err
	}
	model, err := r.Store.Model(ctx, id)
	if err != nil {
		return nil, err
	}
	if model.Task != manifest.Reranking {
		return nil, fmt.Errorf("%w: model is not a reranking model", backend.ErrInvalidRequest)
	}
	if !r.RerankingAvailable() {
		return nil, backend.ErrRerankerUnavailable
	}
	request.Artifact, err = r.Store.Blob(model.Artifact.SHA256)
	if err != nil {
		return nil, err
	}
	if err := r.acquireEncoder(ctx, model); err != nil {
		return nil, err
	}
	defer r.text.release()
	return r.reranker.Rerank(ctx, request)
}
