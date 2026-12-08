package core

import (
	"context"
	"fmt"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

func (r Runtime) WithVisionWorker(worker backend.VisionWorker) Runtime {
	r.vision = worker
	return r
}

func (r Runtime) VisionAvailable() bool { return r.vision != nil }

func (r Runtime) DescribeImage(ctx context.Context, id string, request backend.VisionRequest) (string, error) {
	if err := request.Validate(); err != nil {
		return "", err
	}
	model, err := r.Store.Model(ctx, id)
	if err != nil {
		return "", err
	}
	if model.Task != manifest.VisionLanguage {
		return "", fmt.Errorf("%w: model is not a vision-language model", backend.ErrInvalidRequest)
	}
	if !r.VisionAvailable() {
		return "", backend.ErrVisionUnavailable
	}
	request.Artifact, err = r.Store.Blob(model.Artifact.SHA256)
	if err != nil {
		return "", err
	}
	request.Projector, err = r.Store.Blob(model.Projector.SHA256)
	if err != nil {
		return "", err
	}
	if err := r.acquireEncoder(ctx, model); err != nil {
		return "", err
	}
	defer r.text.release()
	return r.vision.Describe(ctx, request)
}
