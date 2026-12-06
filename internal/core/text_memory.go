package core

import (
	"context"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

const textMemoryReserve = 512 << 20

type TextMemoryEstimate struct {
	Model               string  `json:"model"`
	ContextTokens       int     `json:"contextTokens"`
	ArtifactBytes       uint64  `json:"artifactBytes"`
	AttentionCacheBytes *uint64 `json:"attentionCacheBytes,omitempty"`
	ReserveBytes        uint64  `json:"reserveBytes"`
	EstimatedBytes      uint64  `json:"estimatedBytes"`
	AvailableBytes      *uint64 `json:"availableBytes,omitempty"`
	Fits                *bool   `json:"fits,omitempty"`
}

// EstimateText reports the same memory budget used for CPU admission.
func (r Runtime) EstimateText(ctx context.Context, id string) (TextMemoryEstimate, error) {
	plan, err := r.PlanText(ctx, id, OptimizeExact)
	return plan.Estimate, err
}

func estimateTextMemory(model manifest.Manifest, path string, available *uint64) (TextMemoryEstimate, error) {
	cache, err := backend.LlamaCacheBytes(path)
	if err != nil {
		return TextMemoryEstimate{}, err
	}
	estimate := TextMemoryEstimate{
		Model:               model.ID,
		ContextTokens:       backend.LlamaContextTokens,
		ArtifactBytes:       uint64(model.Artifact.Bytes),
		AttentionCacheBytes: cache,
		ReserveBytes:        textMemoryReserve,
		AvailableBytes:      available,
	}
	estimate.EstimatedBytes = estimate.ArtifactBytes + estimate.ReserveBytes
	if cache != nil {
		estimate.EstimatedBytes += *cache
	}
	if estimate.AvailableBytes != nil {
		fits := estimate.EstimatedBytes <= *estimate.AvailableBytes
		estimate.Fits = &fits
	}
	return estimate, nil
}
