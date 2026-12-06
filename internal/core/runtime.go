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

type Runtime struct {
	Store   *artifact.Store
	DataDir string
	worker  backend.TextWorker
	text    *textAdmission
}

func NewRuntime(store *artifact.Store, worker backend.TextWorker, dataDir string) Runtime {
	return Runtime{Store: store, DataDir: dataDir, worker: worker, text: &textAdmission{}}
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
	return r.executeText(ctx, model, request, OptimizeExact, nil)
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
	resident, canEvict := r.worker.(interface{ KeepArtifact(string) bool })
	if canEvict {
		path, err := r.Store.Blob(model.Artifact.SHA256)
		if err != nil {
			return backend.TextResult{}, err
		}
		resident.KeepArtifact(path)
	}
	plan, path, err := r.selectTextModel(ctx, model, optimization, hardware.AvailableMemory())
	if err != nil {
		return backend.TextResult{}, err
	}
	if report != nil {
		report(plan)
	}
	estimate := plan.Estimate
	if estimate.Fits != nil && !*estimate.Fits {
		available := *estimate.AvailableBytes
		if canEvict && resident.KeepArtifact("") {
			if free := hardware.AvailableMemory(); free != nil {
				available = *free
			}
		}
		if available < estimate.EstimatedBytes {
			return backend.TextResult{}, fmt.Errorf("%w (%d bytes estimated, %d available)", ErrMemory, estimate.EstimatedBytes, available)
		}
	}
	request.Artifact = path
	return r.worker.Generate(ctx, request)
}
