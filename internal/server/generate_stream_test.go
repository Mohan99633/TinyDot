package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mohan99633/TinyDot/internal/artifact"
	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/core"
)

type generationTestWorker func(context.Context, backend.TextRequest) (string, error)

func (f generationTestWorker) Generate(ctx context.Context, r backend.TextRequest) (backend.TextResult, error) {
	value, err := f(ctx, r)
	return backend.TextResult{Text: value, FinishReason: "stop"}, err
}

func streamingRuntime(t *testing.T, worker backend.TextWorker) core.Runtime {
	t.Helper()
	dir := t.TempDir()
	store, err := artifact.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	model, payload := pullFixture()
	local := filepath.Join(dir, "fixture.gguf")
	if err := os.WriteFile(local, payload, 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.Install(t.Context(), model, local); err != nil {
		t.Fatal(err)
	}
	return core.NewRuntime(store, worker, dir)
}

func readGenerationEvent(t *testing.T, d *json.Decoder, stage string) generationEvent {
	t.Helper()
	var event generationEvent
	if err := d.Decode(&event); err != nil || event.Stage != stage {
		t.Fatalf("read stage %q: %+v (%v)", stage, event, err)
	}
	return event
}

func TestGenerationFlushesBeforeWorkerFinishes(t *testing.T) {
	release := make(chan struct{})
	runtime := streamingRuntime(t, generationTestWorker(func(ctx context.Context, r backend.TextRequest) (string, error) {
		r.OnDelta("Provisional café")
		select {
		case <-release:
			return "Provisional café, with a final tail.", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}))
	server := httptest.NewServer(streamGenerationHandler(runtime))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL, strings.NewReader(`{"model":"pull-fixture","prompt":"hello","maxTokens":8}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Type") != "application/x-ndjson" {
		t.Fatal("missing NDJSON response type")
	}
	stream := json.NewDecoder(resp.Body)
	readGenerationEvent(t, stream, "starting")
	if got := readGenerationEvent(t, stream, "delta").Text; got != "Provisional café" {
		t.Fatalf("delta = %q", got)
	}
	close(release)
	if got := readGenerationEvent(t, stream, "completed").Text; got != "Provisional café, with a final tail." {
		t.Fatalf("final response = %q", got)
	}
}

func TestGenerationDisconnectCancelsWorker(t *testing.T) {
	stopped := make(chan error, 1)
	runtime := streamingRuntime(t, generationTestWorker(func(ctx context.Context, r backend.TextRequest) (string, error) {
		r.OnDelta("Partial")
		<-ctx.Done()
		stopped <- ctx.Err()
		return "", ctx.Err()
	}))
	server := httptest.NewServer(streamGenerationHandler(runtime))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL, strings.NewReader(`{"model":"pull-fixture","prompt":"hello","maxTokens":8}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	stream := json.NewDecoder(resp.Body)
	readGenerationEvent(t, stream, "starting")
	readGenerationEvent(t, stream, "delta")
	cancel()
	select {
	case err := <-stopped:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("worker stopped with %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not stop after disconnect")
	}
}

func TestGenerationReportsMissingModelAsTerminalError(t *testing.T) {
	runtime := streamingRuntime(t, generationTestWorker(func(context.Context, backend.TextRequest) (string, error) {
		t.Error("missing model reached worker")
		return "", nil
	}))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/generate/stream", strings.NewReader(`{"model":"missing","prompt":"hello","maxTokens":8}`))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	streamGenerationHandler(runtime).ServeHTTP(resp, req)
	stream := json.NewDecoder(resp.Body)
	readGenerationEvent(t, stream, "starting")
	failure := readGenerationEvent(t, stream, "error")
	if failure.Status != 404 || failure.Error == "" {
		t.Fatalf("unexpected stream error %+v", failure)
	}
}
