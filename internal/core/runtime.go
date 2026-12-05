package core

import (
	"context"
	"errors"
	"fmt"

	"github.com/Mohan99633/TinyDot/internal/artifact"
	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/hardware"
)

var ErrMemory = errors.New("available memory is below the preliminary CPU admission estimate")

type Runtime struct {
	Store   *artifact.Store
	Worker  backend.TextWorker
	DataDir string
}

func (r Runtime) Generate(ctx context.Context, id, prompt string, maxTokens int) (string, error) {
	model, err := r.Store.Model(ctx, id)
	if err != nil {
		return "", err
	}
	profile := hardware.Detect(r.DataDir)
	// Initial safety margin only. Actual context and tensor allocation are backend-specific.
	minimum := uint64(model.Artifact.Bytes) + 512<<20
	if profile.MemoryAvailable != nil && *profile.MemoryAvailable < minimum {
		return "", fmt.Errorf("%w (%d bytes needed, %d available)", ErrMemory, minimum, *profile.MemoryAvailable)
	}
	path, err := r.Store.Blob(model.Artifact.SHA256)
	if err != nil {
		return "", err
	}
	return r.Worker.Generate(ctx, backend.TextRequest{Artifact: path, Prompt: prompt, MaxTokens: maxTokens})
}
