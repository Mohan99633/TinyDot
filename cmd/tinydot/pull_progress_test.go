package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Mohan99633/TinyDot/internal/artifact"
)

func TestPullReporterShowsResumeAndFinalVerification(t *testing.T) {
	var stderr bytes.Buffer
	report := pullReporter(&stderr)
	for _, count := range []int64{31, 32, 34, 35, 100} {
		report(artifact.PullProgress{Stage: artifact.PullDownloading, Received: count, Total: 100})
	}
	report(artifact.PullProgress{Stage: artifact.PullVerifying})
	want := strings.Join([]string{
		"Resuming at 31 / 100 bytes (31%)",
		"Downloading 35 / 100 bytes (35%)",
		"Downloading 100 / 100 bytes (100%)",
		"Verifying artifact SHA-256",
		"",
	}, "\n")
	if stderr.String() != want {
		t.Fatalf("got %q, want %q", stderr.String(), want)
	}
}
