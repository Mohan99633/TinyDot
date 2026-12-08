package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

type embeddingFixture func(context.Context, backend.EmbeddingRequest) ([][]float64, error)

func (f embeddingFixture) Embed(ctx context.Context, r backend.EmbeddingRequest) ([][]float64, error) {
	return f(ctx, r)
}

func TestEmbeddingEndpoint(t *testing.T) {
	runtime := streamingRuntime(t, unusedWorker{})
	model, payload := pullFixture()
	model.ID, model.Architecture, model.Task, model.ChatTemplate = "encoder", "bert", manifest.Embeddings, ""
	path := filepath.Join(t.TempDir(), "encoder.gguf")
	if err := os.WriteFile(path, payload, 0600); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Store.Install(t.Context(), model, path); err != nil {
		t.Fatal(err)
	}
	worker := embeddingFixture(func(ctx context.Context, r backend.EmbeddingRequest) ([][]float64, error) {
		if filepath.Base(r.Artifact) != model.Artifact.SHA256 {
			t.Fatalf("unexpected digest path: %s", r.Artifact)
		}
		vectors := make([][]float64, len(r.Inputs))
		for i, input := range r.Inputs {
			if input == "first" {
				vectors[i] = []float64{1, 0}
			} else if input == "second\nline" {
				vectors[i] = []float64{0, 1}
			} else {
				t.Fatalf("unexpected input: %q", input)
			}
		}
		return vectors, ctx.Err()
	})
	handler := Handler(runtime.WithEmbeddingWorker(worker), fstest.MapFS{}, Options{Host: "127.0.0.1"})
	for _, test := range []struct {
		path, body, want string
		status           int
	}{
		{"/v1/embeddings", `{"model":"encoder","input":"first"}`, `"index":0,"embedding":[1,0]`, 200},
		{"/v1/embeddings", `{"model":"encoder","input":["first","second\nline"],"encoding_format":"float"}`, `"index":1,"embedding":[0,1]`, 200},
		{"/v1/embeddings", `{"model":"encoder","input":[23]}`, "input must be a string", 400},
		{"/v1/embeddings", `{"model":"encoder","input":[null]}`, "nonempty UTF-8", 400},
		{"/v1/embeddings", `{"model":"encoder","input":"first","encoding_format":"base64"}`, `"embedding":"AACAPwAAAAA="`, 200},
		{"/v1/embeddings", `{"model":"encoder","input":"first","encoding_format":"binary"}`, "float or base64 encoding", 400},
		{"/v1/embeddings", `{"model":"pull-fixture","input":"first"}`, "embeddings model", 400},
		{"/v1/embeddings", `{"model":"missing","input":"first"}`, "model is not installed", 404},
		{"/api/v1/generate", `{"model":"encoder","prompt":"hello","maxTokens":8}`, "text-generation model", 400},
	} {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1"+test.path, strings.NewReader(test.body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != test.status || !strings.Contains(res.Body.String(), test.want) {
			t.Errorf("%s: status %d, body %s", test.body, res.Code, res.Body)
		}
	}
	t.Run("cancellation releases the shared CPU slot", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		started := make(chan struct{})
		blocking := embeddingFixture(func(ctx context.Context, _ backend.EmbeddingRequest) ([][]float64, error) {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		})
		blockedHandler := Handler(runtime.WithEmbeddingWorker(blocking), fstest.MapFS{}, Options{Host: "127.0.0.1"})
		request := func(ctx context.Context) *http.Request {
			req := httptest.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1/v1/embeddings", strings.NewReader(`{"model":"encoder","input":"first"}`))
			req.Header.Set("Content-Type", "application/json")
			return req
		}
		res := httptest.NewRecorder()
		finished := make(chan struct{})
		go func() {
			defer close(finished)
			blockedHandler.ServeHTTP(res, request(ctx))
		}()
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("embedding worker did not start")
		}
		cancel()
		select {
		case <-finished:
		case <-time.After(2 * time.Second):
			t.Fatal("embedding handler did not stop")
		}
		if res.Code != http.StatusGatewayTimeout {
			t.Fatalf("cancelled request returned %d", res.Code)
		}
		retryContext, cancelRetry := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancelRetry()
		retry := httptest.NewRecorder()
		handler.ServeHTTP(retry, request(retryContext))
		if retry.Code != http.StatusOK {
			t.Fatalf("retry returned %d, %s", retry.Code, retry.Body)
		}
	})
}
