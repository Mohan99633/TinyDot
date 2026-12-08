package core

import (
	"context"
	"fmt"
	"strings"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/hardware"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

type TextOptimization string

const (
	OptimizeExact     TextOptimization = "exact"
	OptimizeAuto      TextOptimization = "auto"
	OptimizeLowMemory TextOptimization = "low-memory"
)

func (o TextOptimization) Valid() bool {
	return o == OptimizeExact || o == OptimizeAuto || o == OptimizeLowMemory
}

type TextPlan struct {
	RequestedModel string             `json:"requestedModel"`
	Optimization   TextOptimization   `json:"optimization"`
	Quantization   string             `json:"quantization"`
	Source         string             `json:"source,omitempty"`
	Revision       string             `json:"revision,omitempty"`
	Reason         string             `json:"reason"`
	Estimate       TextMemoryEstimate `json:"estimate"`
}

func (r Runtime) PlanText(ctx context.Context, id string, optimization TextOptimization) (TextPlan, error) {
	model, err := r.Store.Model(ctx, id)
	if err != nil {
		return TextPlan{}, err
	}
	plan, _, err := r.selectTextModel(ctx, model, optimization, hardware.AvailableMemory())
	return plan, err
}

func (r Runtime) GenerateOptimizedText(ctx context.Context, id, prompt string, maxTokens int, optimization TextOptimization, report func(TextPlan)) (string, error) {
	model, err := r.Store.Model(ctx, id)
	if err != nil {
		return "", err
	}
	result, err := r.executeText(ctx, model, backend.TextRequest{Prompt: prompt, MaxTokens: maxTokens}, optimization, report)
	return result.Text, err
}

func (r Runtime) selectTextModel(ctx context.Context, model manifest.Manifest, optimization TextOptimization, available *uint64) (TextPlan, string, error) {
	if model.Task != manifest.TextGeneration {
		return TextPlan{}, "", fmt.Errorf("%w: model is not a text-generation model", backend.ErrInvalidRequest)
	}
	if !optimization.Valid() {
		return TextPlan{}, "", fmt.Errorf("unknown optimization profile %q", optimization)
	}
	path, err := r.Store.Blob(model.Artifact.SHA256)
	if err != nil {
		return TextPlan{}, "", err
	}
	estimate, err := estimateTextMemory(model, path, available)
	if err != nil {
		return TextPlan{}, "", err
	}
	plan := TextPlan{
		RequestedModel: model.ID, Optimization: optimization, Quantization: model.Quantization,
		Source: model.Source, Revision: model.Revision, Estimate: estimate,
	}
	switch {
	case optimization == OptimizeExact:
		plan.Reason = "exact model requested"
	case available == nil:
		plan.Reason = "available RAM is unknown"
	case optimization == OptimizeAuto && *estimate.Fits:
		plan.Reason = "requested variant fits the estimated budget"
	case model.VariantGroup == "":
		plan.Reason = "requested model has no declared variant group"
	case estimate.AttentionCacheBytes == nil:
		plan.Reason = "requested model has no supported attention-cache estimate"
	default:
		return r.selectTextVariant(ctx, model, plan, path)
	}
	return plan, path, nil
}

func (r Runtime) selectTextVariant(ctx context.Context, model manifest.Manifest, plan TextPlan, path string) (TextPlan, string, error) {
	models, err := r.Store.List(ctx)
	if err != nil {
		return TextPlan{}, "", err
	}
	original := plan.Estimate
	plan.Reason = "no lower-memory variant in the pinned group fits the estimated budget"
	for _, candidate := range models {
		if err := ctx.Err(); err != nil {
			return TextPlan{}, "", err
		}
		if !sameVariantGroup(model, candidate) || candidate.Artifact.Bytes >= model.Artifact.Bytes || candidate.Validate() != nil {
			continue
		}
		candidatePath, err := r.Store.Blob(candidate.Artifact.SHA256)
		if err != nil {
			continue
		}
		estimate, err := estimateTextMemory(candidate, candidatePath, original.AvailableBytes)
		if err != nil || estimate.AttentionCacheBytes == nil || *estimate.AttentionCacheBytes != *original.AttentionCacheBytes || !*estimate.Fits {
			continue
		}
		if plan.Estimate.Model != model.ID {
			larger := plan.Optimization == OptimizeAuto && estimate.EstimatedBytes > plan.Estimate.EstimatedBytes
			smaller := plan.Optimization == OptimizeLowMemory && estimate.EstimatedBytes < plan.Estimate.EstimatedBytes
			if !larger && !smaller {
				continue
			}
		}
		path = candidatePath
		plan.Estimate = estimate
		plan.Quantization = candidate.Quantization
		if plan.Optimization == OptimizeAuto {
			plan.Reason = "requested variant exceeds the budget, selected the largest fitting smaller variant"
		} else {
			plan.Reason = "selected the smallest fitting variant"
		}
	}
	return plan, path, nil
}

func sameVariantGroup(a, b manifest.Manifest) bool {
	return a.ID != b.ID && a.Artifact.SHA256 != b.Artifact.SHA256 && a.VariantGroup != "" && a.VariantGroup == b.VariantGroup &&
		strings.TrimSuffix(a.Source, "/") == strings.TrimSuffix(b.Source, "/") && a.Revision == b.Revision &&
		a.Publisher == b.Publisher && a.License == b.License && a.Architecture == b.Architecture && a.Backend == b.Backend &&
		a.Task == b.Task && a.ChatTemplate == b.ChatTemplate
}
