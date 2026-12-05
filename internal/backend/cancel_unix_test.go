//go:build !windows

package backend

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWorkerCancellationStopsProcess(t *testing.T) {
	executable := filepath.Join(t.TempDir(), "wait-worker")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nexec /bin/sleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	worker := NewLlama(executable)
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := worker.Generate(ctx, TextRequest{Prompt: "test cancellation", MaxTokens: 2})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected worker deadline, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("worker cancellation took %s", elapsed)
	}
	if len(worker.slot) != 0 {
		t.Fatal("worker slot was not released")
	}
}
