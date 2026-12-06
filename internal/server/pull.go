package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"

	"github.com/Mohan99633/TinyDot/internal/artifact"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

type pullEvent struct {
	Stage    string `json:"stage"`
	Model    string `json:"model,omitempty"`
	Received int64  `json:"received"`
	Total    int64  `json:"total"`
	Error    string `json:"error,omitempty"`
}

type pullModel func(context.Context, manifest.Manifest, func(artifact.PullProgress)) error

func pullHandler(pull pullModel) http.HandlerFunc {
	slot := make(chan struct{}, 1)
	return func(w http.ResponseWriter, r *http.Request) {
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/json" {
			failure(w, 415, "expected application/json")
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, manifest.MaxBytes))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				failure(w, 413, "manifest exceeds 64 KiB")
			} else {
				failure(w, 400, "could not read manifest")
			}
			return
		}
		model, err := manifest.Read(bytes.NewReader(body))
		if err != nil {
			failure(w, 400, err.Error())
			return
		}
		if model.Artifact.URL == "" {
			failure(w, 400, "manifest requires a pinned artifact URL")
			return
		}
		select {
		case slot <- struct{}{}:
			defer func() { <-slot }()
		default:
			failure(w, 429, "a model pull is already running")
			return
		}

		serveEvents(w, r, pullEvent{Stage: "starting", Model: model.ID, Total: model.Artifact.Bytes}, pullEvent{Stage: "heartbeat"}, func(ctx context.Context, emit func(any)) {
			streamPull(ctx, pull, model, emit)
		})
	}
}

func streamPull(ctx context.Context, pull pullModel, model manifest.Manifest, emit func(any)) {
	lastPercent := int64(-1)
	err := pull(ctx, model, func(p artifact.PullProgress) {
		if p.Stage == artifact.PullDownloading {
			percent := p.Received * 100 / p.Total
			if percent == lastPercent {
				return
			}
			lastPercent = percent
		}
		emit(pullEvent{Stage: string(p.Stage), Model: model.ID, Received: p.Received, Total: p.Total})
	})
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		slog.Warn("model pull failed", "model", model.ID, "error", err)
		emit(pullEvent{Stage: "error", Model: model.ID, Error: "Model pull failed. Check artifact access, available storage, and the manifest checksum."})
		return
	}
	emit(pullEvent{Stage: "installed", Model: model.ID, Received: model.Artifact.Bytes, Total: model.Artifact.Bytes})
}
