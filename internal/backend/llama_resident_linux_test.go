//go:build linux

package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestResidentLlamaLifecycle(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	executable := filepath.Join(t.TempDir(), "llama-server-fixture")
	script := "#!/bin/sh\nexec '" + strings.ReplaceAll(binary, "'", "'\"'\"'") + "' -test.run='^TestResidentLlamaChild$' -- \"$@\"\n"
	if err := os.WriteFile(executable, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TINYDOT_RESIDENT_TEST_SECRET", "worker must not inherit this")
	worker, closeWorker, err := NewResidentLlama(executable, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeWorker)
	l := worker.(*residentLlama)
	current := func() *residentProcess {
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.child
	}
	generate := func(artifact string) *residentProcess {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		result, err := l.Generate(ctx, TextRequest{Artifact: artifact, Prompt: "hello", MaxTokens: 8})
		if err != nil || result != (TextResult{Text: "This reply came from the fixture worker.", FinishReason: "stop"}) {
			t.Fatalf("generation: %+v, %v", result, err)
		}
		child := current()
		if child == nil {
			t.Fatal("worker exited after generation")
		}
		return child
	}
	assertReleased := func(child *residentProcess) {
		t.Helper()
		select {
		case <-child.done:
		case <-time.After(5 * time.Second):
			t.Fatal("worker was not reaped")
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		if _, err := os.Stat(child.dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("worker socket directory still exists: %v", err)
		}
	}
	first := generate("a.gguf")
	if generate("a.gguf") != first {
		t.Fatal("repeated inference did not reuse the loaded worker")
	}
	emptyCtx, cancelEmpty := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancelEmpty()
	_, err = l.Generate(emptyCtx, TextRequest{Artifact: "a.gguf", Prompt: "empty", MaxTokens: 8})
	if !errors.Is(err, errEmptyCompletion) || current() != first {
		t.Fatalf("empty completion should return an error and retain the worker: %v", err)
	}
	if generate("a.gguf") != first {
		t.Fatal("inference after an empty completion did not reuse the worker")
	}
	second := generate("b.gguf")
	if second == first {
		t.Fatal("artifact switch reused the wrong worker")
	}
	assertReleased(first)
	assertReleased(second)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	called := false
	_, err = l.Generate(ctx, TextRequest{Artifact: "b.gguf", Prompt: "block", MaxTokens: 8, OnDelta: func(string) {
		called = true
		cancel()
	}})
	if !called || !errors.Is(err, context.Canceled) || current() != nil {
		t.Fatalf("active cancellation did not release worker: delta=%t, err=%v", called, err)
	}
	last := generate("b.gguf")
	if l.UnloadArtifact("a.gguf") || current() != last || !l.UnloadArtifact("b.gguf") || l.UnloadArtifact("") {
		t.Fatal("explicit unload must affect only the matching loaded worker")
	}
	assertReleased(last)
	last = generate("b.gguf")
	closeWorker()
	assertReleased(last)
}

func TestResidentLlamaChild(t *testing.T) {
	if !slices.Contains(os.Args, "--host") {
		t.Skip("subprocess fixture")
	}
	if os.Getenv("TINYDOT_RESIDENT_TEST_SECRET") != "" {
		t.Fatal("worker inherited daemon environment")
	}
	listener, err := net.Listen("unix", "worker.sock")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if !r.Close {
			http.Error(w, "expected a single-use connection", http.StatusBadRequest)
		}
	})
	mux.HandleFunc("POST /completion", func(w http.ResponseWriter, r *http.Request) {
		if !r.Close {
			http.Error(w, "expected a single-use connection", http.StatusBadRequest)
			return
		}
		var req struct {
			Prompt      string `json:"prompt"`
			CachePrompt *bool  `json:"cache_prompt"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.CachePrompt == nil || *req.CachePrompt {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if req.Prompt != "empty" {
			fmt.Fprint(w, "data: {\"content\":\"  This reply came from the fixture worker.\",\"stop\":false}\n\n")
		}
		if req.Prompt == "block" {
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		io.WriteString(w, "data: {\"content\":\"\",\"stop\":true,\"stop_type\":\"eos\"}\n\n")
	})
	t.Fatal(http.Serve(listener, mux))
}
