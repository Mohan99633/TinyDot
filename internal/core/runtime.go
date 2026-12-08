package core

import (
	"context"
	"errors"
	"fmt"

	"github.com/Mohan99633/TinyDot/internal/artifact"
	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/hardware"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

var ErrMemory = errors.New("available memory is below the preliminary CPU admission estimate")
var ErrTextActive = errors.New("text generation is active or queued; retry when the worker is idle")

type Runtime struct {
	Store            *artifact.Store
	DataDir          string
	worker           backend.TextWorker
	embedder         backend.EmbeddingWorker
	reranker         backend.RerankWorker
	vision           backend.VisionWorker
	text             *textAdmission
	availableMemory  func() *uint64
	textOptimization TextOptimization
}

func NewRuntime(store *artifact.Store, worker backend.TextWorker, dataDir string) Runtime {
	return Runtime{
		Store: store, DataDir: dataDir, worker: worker, text: &textAdmission{},
		availableMemory: hardware.AvailableMemory, textOptimization: OptimizeExact,
	}
}

func (r Runtime) WithTextOptimization(profile TextOptimization) Runtime {
	r.textOptimization = profile
	return r
}

// UnloadText releases the resident worker for id, or the current resident worker when id is empty.
func (r Runtime) UnloadText(ctx context.Context, id string) (bool, error) {
	var path string
	if id != "" {
		model, err := r.Store.Model(ctx, id)
		if err != nil {
			return false, err
		}
		path, err = r.Store.Blob(model.Artifact.SHA256)
		if err != nil {
			return false, err
		}
	}
	resident, ok := r.worker.(interface{ UnloadArtifact(string) bool })
	if !ok {
		return false, nil
	}
	if !r.text.acquireIdle() {
		return false, ErrTextActive
	}
	defer r.text.release()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return resident.UnloadArtifact(path), nil
}

func (r Runtime) Generate(ctx context.Context, id, prompt string, maxTokens int) (string, error) {
	return r.GenerateStream(ctx, id, prompt, maxTokens, nil)
}

func (r Runtime) GenerateStream(ctx context.Context, id, prompt string, maxTokens int, emit func(string)) (string, error) {
	result, err := r.Complete(ctx, id, prompt, maxTokens, emit)
	return result.Text, err
}

func (r Runtime) Complete(ctx context.Context, id, prompt string, maxTokens int, emit func(string)) (backend.TextResult, error) {
	model, err := r.Store.Model(ctx, id)
	if err != nil {
		return backend.TextResult{}, err
	}
	return r.completeModel(ctx, model, backend.TextRequest{Prompt: prompt, MaxTokens: maxTokens, OnDelta: emit})
}

func (r Runtime) completeModel(ctx context.Context, model manifest.Manifest, request backend.TextRequest) (backend.TextResult, error) {
	return r.executeText(ctx, model, request, r.textOptimization, nil)
}

func (r Runtime) executeText(ctx context.Context, model manifest.Manifest, request backend.TextRequest, optimization TextOptimization, report func(TextPlan)) (backend.TextResult, error) {
	if err := request.Validate(); err != nil {
		return backend.TextResult{}, err
	}
	if r.worker == nil {
		return backend.TextResult{}, backend.ErrUnavailable
	}
	if err := r.text.acquire(ctx); err != nil {
		return backend.TextResult{}, err
	}
	defer r.text.release()
	if err := ctx.Err(); err != nil {
		return backend.TextResult{}, err
	}
	plan, path, err := r.selectTextModel(ctx, model, optimization, r.availableMemory())
	if err != nil {
		return backend.TextResult{}, err
	}
	keepArtifact := path
	if plan.Estimate.Fits != nil && !*plan.Estimate.Fits {
		keepArtifact = ""
	}
	if resident, ok := r.worker.(interface{ KeepArtifact(string) bool }); ok && resident.KeepArtifact(keepArtifact) {
		if available := r.availableMemory(); available != nil {
			plan, path, err = r.selectTextModel(ctx, model, optimization, available)
			if err != nil {
				return backend.TextResult{}, err
			}
		}
	}
	if report != nil {
		report(plan)
	}
	estimate := plan.Estimate
	if estimate.Fits != nil && !*estimate.Fits {
		return backend.TextResult{}, fmt.Errorf("%w (%d bytes estimated, %d available)", ErrMemory, estimate.EstimatedBytes, *estimate.AvailableBytes)
	}
	request.Artifact = path
	return r.worker.Generate(ctx, request)
}
