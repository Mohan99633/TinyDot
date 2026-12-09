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
	model, err := r.rankingModel(ctx, id)
	if err != nil {
		return nil, err
	}
	return r.rankDocuments(ctx, model, request)
}

func (r Runtime) rankingModel(ctx context.Context, id string) (manifest.Manifest, error) {
	model, err := r.Store.Model(ctx, id)
	if err != nil {
		return model, err
	}
	if model.Task != manifest.Reranking {
		return model, fmt.Errorf("%w: model is not a reranking model", backend.ErrInvalidRequest)
	}
	if !r.RerankingAvailable() {
		return model, backend.ErrRerankerUnavailable
	}
	return model, nil
}

func (r Runtime) rankDocuments(ctx context.Context, model manifest.Manifest, request backend.RerankRequest) ([]float64, error) {
	path, err := r.Store.Blob(model.Artifact.SHA256)
	if err != nil {
		return nil, err
	}
	request.Artifact = path
	if err := r.acquireEncoder(ctx, model); err != nil {
		return nil, err
	}
	defer r.text.release()
	return r.reranker.Rerank(ctx, request)
}
