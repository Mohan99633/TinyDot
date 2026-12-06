package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Mohan99633/TinyDot/internal/artifact"
	"github.com/Mohan99633/TinyDot/internal/core"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

func pullFixture() (manifest.Manifest, []byte) {
	payload := []byte("GGUF test artifact")
	m := manifest.Manifest{
		SchemaVersion: 1, ID: "pull-fixture", Name: "Pull fixture", Publisher: "TinyDot",
		Source: "https://huggingface.co/example/model", Revision: strings.Repeat("a", 40),
		Architecture: "llama", Task: "text-generation", Backend: "llama.cpp", License: "MIT", Quantization: "F32",
		Artifact: manifest.Artifact{Format: "gguf", SHA256: fmt.Sprintf("%x", sha256.Sum256(payload)), Bytes: int64(len(payload))},
	}
	m.Artifact.URL = m.Source + "/resolve/" + m.Revision + "/fixture.gguf"
	return m, payload
}

func pullJSON(t *testing.T, m manifest.Manifest) []byte {
	t.Helper()
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPullRejectsInvalidRequests(t *testing.T) {
	model, _ := pullFixture()
	model.Artifact.URL = ""
	handler := pullHandler(func(context.Context, manifest.Manifest, func(artifact.PullProgress)) error {
		t.Error("invalid request invoked pull")
		return nil
	})
	for _, tt := range []struct {
		body, media string
		want        int
	}{
		{"{}", "text/plain", 415},
		{"{}", "application/json", 400},
		{string(pullJSON(t, model)), "application/json", 400},
		{strings.Repeat(" ", manifest.MaxBytes+1), "application/json", 413},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/models/pull", strings.NewReader(tt.body))
		req.Header.Set("Content-Type", tt.media)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != tt.want {
			t.Errorf("got status %d, want %d: %s", res.Code, tt.want, res.Body)
		}
	}
}

func TestPullStreamsVerificationInstallationAndReuse(t *testing.T) {
	store, err := artifact.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	model, payload := pullFixture()
	path, err := store.Blob(model.Artifact.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".part", payload, 0600); err != nil {
		t.Fatal(err)
	}
	handler := Handler(core.Runtime{Store: store}, fstest.MapFS{}, Options{Host: "127.0.0.1"})
	for _, stage := range []string{"verifying", "cached"} {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/models/pull", bytes.NewReader(pullJSON(t, model)))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != 200 || res.Header().Get("Content-Type") != "application/x-ndjson" || res.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("response status %d, headers %v, body %s", res.Code, res.Header(), res.Body)
		}
		var stages []string
		stream := json.NewDecoder(res.Body)
		for {
			var event pullEvent
			err := stream.Decode(&event)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			if event.Model != model.ID {
				t.Fatalf("unexpected model: %v", event)
			}
			stages = append(stages, event.Stage)
		}
		if !slices.Equal(stages, []string{"starting", stage, "installed"}) {
			t.Fatalf("unexpected stages: %v", stages)
		}
		if _, err := store.Model(t.Context(), model.ID); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPullCancellationReleasesSingleActiveSlot(t *testing.T) {
	model, _ := pullFixture()
	stopped := make(chan struct{})
	finished := make(chan struct{})
	firstID := model.ID
	handler := pullHandler(func(ctx context.Context, m manifest.Manifest, report func(artifact.PullProgress)) error {
		if m.ID != firstID {
			return nil
		}
		report(artifact.PullProgress{Stage: artifact.PullDownloading, Received: 4, Total: m.Artifact.Bytes})
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(finished)
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL, bytes.NewReader(pullJSON(t, model)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	scanner := bufio.NewScanner(res.Body)
	if !scanner.Scan() || !strings.Contains(scanner.Text(), `"stage":"starting"`) {
		t.Fatalf("missing start event: %s", scanner.Text())
	}
	if !scanner.Scan() || !strings.Contains(scanner.Text(), `"received":4`) {
		t.Fatalf("missing progress event: %s", scanner.Text())
	}

	other := httptest.NewRequest(http.MethodPost, "/api/v1/models/pull", bytes.NewReader(pullJSON(t, model)))
	other.Header.Set("Content-Type", "application/json")
	denied := httptest.NewRecorder()
	handler.ServeHTTP(denied, other)
	if denied.Code != 429 {
		t.Fatalf("concurrent request returned %d: %s", denied.Code, denied.Body)
	}

	cancel()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("pull did not observe client cancellation")
	}
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("canceled handler did not return")
	}
	model.ID = "retry"
	retry := httptest.NewRequest(http.MethodPost, "/api/v1/models/pull", bytes.NewReader(pullJSON(t, model)))
	retry.Header.Set("Content-Type", "application/json")
	allowed := httptest.NewRecorder()
	handler.ServeHTTP(allowed, retry)
	if allowed.Code != 200 || !strings.Contains(allowed.Body.String(), `"stage":"installed"`) {
		t.Fatalf("slot was not released: %d %s", allowed.Code, allowed.Body)
	}
}

func TestPullFailureDoesNotReportInstallation(t *testing.T) {
	model, _ := pullFixture()
	handler := pullHandler(func(context.Context, manifest.Manifest, func(artifact.PullProgress)) error {
		return errors.New("fixture: internal storage path")
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/models/pull", bytes.NewReader(pullJSON(t, model)))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != 200 ||
		!strings.Contains(res.Body.String(), `"stage":"error"`) ||
		strings.Contains(res.Body.String(), `"stage":"installed"`) ||
		strings.Contains(res.Body.String(), "internal storage path") {
		t.Fatalf("unexpected failure stream: %d %s", res.Code, res.Body)
	}
}
