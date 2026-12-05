package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Mohan99633/TinyDot/internal/backend"
)

type transcriberFixture struct{}

func (transcriberFixture) Transcribe(_ context.Context, audio []byte) (backend.Transcript, error) {
	if string(audio) != "wav fixture" {
		return backend.Transcript{}, backend.ErrInvalidRequest
	}
	return backend.Transcript{Text: "a transcript"}, nil
}

func TestTranscriptionRouteContract(t *testing.T) {
	for _, tt := range []struct {
		body, media string
		worker      backend.TranscriptionWorker
		status      int
	}{
		{"wav fixture", "audio/wav", transcriberFixture{}, 200},
		{"wav fixture", "audio/x-wav", transcriberFixture{}, 200},
		{"wav fixture", "audio/mpeg", transcriberFixture{}, 200},
		{"wav fixture", "audio/flac", transcriberFixture{}, 200},
		{"wav fixture", "audio/ogg", transcriberFixture{}, 200},
		{"wav fixture", "audio/wav", nil, 503},
		{"invalid", "audio/wav", transcriberFixture{}, 400},
		{"wav fixture", "application/json", transcriberFixture{}, 415},
		{strings.Repeat("x", backend.MaxTranscriptionBytes+1), "audio/wav", transcriberFixture{}, 413},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/audio/transcriptions", strings.NewReader(tt.body))
		req.Header.Set("Content-Type", tt.media)
		res := httptest.NewRecorder()
		transcriptionHandler(backend.TranscriptionModels{PocketSphinx: tt.worker})(res, req)
		if res.Code != tt.status {
			t.Errorf("media %q: got %d, want %d", tt.media, res.Code, tt.status)
		}
		if tt.status == 200 && !strings.Contains(res.Body.String(), "a transcript") {
			t.Fatalf("unexpected body %q", res.Body)
		}
	}
}
