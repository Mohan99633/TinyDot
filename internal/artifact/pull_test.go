package artifact

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCanceledTransferResumesWithProgress(t *testing.T) {
	const payload = "GGUF123456"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Range") {
		case "":
			w.Header().Set("Content-Length", "10")
			_, _ = w.Write([]byte(payload[:6]))
			if err := http.NewResponseController(w).Flush(); err != nil {
				return
			}
			<-r.Context().Done()
		case "bytes=6-":
			w.Header().Set("Content-Range", "bytes 6-9/10")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte(payload[6:]))
		default:
			t.Errorf("unexpected range: %q", r.Header.Get("Range"))
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	file := filepath.Join(t.TempDir(), "artifact.part")
	a := sample([]byte(payload)).Artifact
	a.URL = server.URL
	var first []PullProgress
	err := fetch(ctx, server.Client(), a, file, func(p PullProgress) {
		first = append(first, p)
		if p.Received == 6 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled transfer, got %v", err)
	}
	partial, err := os.ReadFile(file)
	if err != nil || string(partial) != payload[:6] {
		t.Fatalf("partial data = %q; %v", partial, err)
	}
	if len(first) < 2 || first[0] != (PullProgress{Stage: PullDownloading, Received: 0, Total: 10}) || first[len(first)-1].Received != 6 {
		t.Fatalf("unexpected first transfer progress: %v", first)
	}
	var resumed []PullProgress
	if err := fetch(t.Context(), server.Client(), a, file, func(p PullProgress) { resumed = append(resumed, p) }); err != nil {
		t.Fatal(err)
	}
	if len(resumed) < 2 || resumed[0] != (PullProgress{Stage: PullDownloading, Received: 6, Total: 10}) || resumed[len(resumed)-1].Received != 10 {
		t.Fatalf("unexpected resumed progress: %v", resumed)
	}
	if err := verify(t.Context(), file, a); err != nil {
		t.Fatal(err)
	}
}

func TestProgressStartsAtZeroWhenServerIgnoresRange(t *testing.T) {
	const payload = "GGUF123456"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Range"); got != "bytes=6-" {
			t.Errorf("range = %q", got)
		}
		_, _ = w.Write([]byte(payload))
	}))
	defer server.Close()
	file := filepath.Join(t.TempDir(), "artifact.part")
	if err := os.WriteFile(file, []byte(payload[:6]), 0600); err != nil {
		t.Fatal(err)
	}
	a := sample([]byte(payload)).Artifact
	a.URL = server.URL
	var updates []PullProgress
	if err := fetch(t.Context(), server.Client(), a, file, func(p PullProgress) { updates = append(updates, p) }); err != nil {
		t.Fatal(err)
	}
	if len(updates) < 2 || updates[0].Received != 0 || updates[len(updates)-1].Received != 10 {
		t.Fatalf("unexpected progress: %v", updates)
	}
	if err := verify(t.Context(), file, a); err != nil {
		t.Fatal(err)
	}
}

func TestPullReportsVerificationBeforePublishingAndCacheReuse(t *testing.T) {
	ctx := t.Context()
	const payload = "GGUF123456"
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m := sample([]byte(payload))
	m.Source = "https://huggingface.co/example/model"
	m.Revision = strings.Repeat("a", 40)
	m.Artifact.URL = m.Source + "/resolve/" + m.Revision + "/test.gguf"
	blob, err := s.Blob(m.Artifact.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blob+".part", []byte(payload), 0600); err != nil {
		t.Fatal(err)
	}

	var updates []PullStage
	note := func(p PullProgress) {
		updates = append(updates, p.Stage)
		if p.Stage == PullVerifying {
			if _, err := os.Stat(blob); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("artifact was published before verification: %v", err)
			}
			if _, err := s.Model(ctx, m.ID); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("model was registered before verification: %v", err)
			}
		}
	}
	if err := s.Pull(ctx, m, note); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Model(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Pull(ctx, m, note); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(updates, []PullStage{PullVerifying, PullCached}) {
		t.Fatalf("unexpected stages: %v", updates)
	}
	if err := os.WriteFile(blob, []byte("GGUF"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blob+".part", []byte(payload), 0600); err != nil {
		t.Fatal(err)
	}
	var stages []PullStage
	if err := s.Pull(ctx, m, func(p PullProgress) { stages = append(stages, p.Stage) }); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(stages, []PullStage{PullVerifying}) {
		t.Fatalf("unexpected repair stages: %v", stages)
	}
	if err := verify(ctx, blob, m.Artifact); err != nil {
		t.Fatal(err)
	}
}
