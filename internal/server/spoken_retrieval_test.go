package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/pipeline"
)

type spokenTranscriber func(context.Context, []byte) (backend.Transcript, error)

func (transcribe spokenTranscriber) Transcribe(ctx context.Context, audio []byte) (backend.Transcript, error) {
	return transcribe(ctx, audio)
}

func TestSpokenRetrievalValidatesBeforeRanking(t *testing.T) {
	runtime := streamingRuntime(t, nil)
	definition := pipeline.Definition{SchemaVersion: 1, ID: "voice", Task: "retrieval",
		EmbeddingModel: "missing-embed", RerankingModel: "missing-rank", CandidateCount: 2, TopN: 1}
	if err := runtime.Store.SavePipeline(t.Context(), definition); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, model, transcript, want string
		audio                         []byte
		documents                     []string
		transcriptionError            error
		status, calls                 int
	}{
		{name: "empty audio", documents: []string{"north"}, status: 400, want: "provide an audio recording"},
		{name: "oversized audio", audio: make([]byte, backend.MaxTranscriptionBytes+1),
			documents: []string{"north"}, status: 413, want: "12 MiB"},
		{name: "empty documents", audio: []byte("audio"), status: 400, want: "1 to 15 documents"},
		{name: "invalid documents", audio: []byte("audio"), documents: []string{" "}, status: 400, want: "each document"},
		{name: "unavailable model", model: "whisper-tiny-en", audio: []byte("audio"), documents: []string{"north"},
			status: 503, want: "Whisper tiny.en is unavailable"},
		{name: "blank transcript", audio: []byte("audio"), documents: []string{"north"}, status: 400, want: "nonempty", calls: 1},
		{name: "overlong transcript", audio: []byte("audio"), documents: []string{"north"},
			transcript: strings.Repeat("é", 257), status: 400, want: "512 bytes", calls: 1},
		{name: "canceled transcription", audio: []byte("audio"), documents: []string{"north"},
			transcriptionError: context.Canceled, status: 504, want: "transcription cancelled", calls: 1},
		{name: "retrieval begins after transcription", audio: []byte("audio"), documents: []string{"north"},
			transcript: "compass", status: 404, want: "model is not installed", calls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			transcriber := spokenTranscriber(func(ctx context.Context, audio []byte) (backend.Transcript, error) {
				calls++
				if _, ok := ctx.Deadline(); !ok || string(audio) != "audio" {
					t.Error("invalid transcription input or context")
				}
				return backend.Transcript{Text: tc.transcript}, tc.transcriptionError
			})
			body, err := json.Marshal(map[string]any{"audio": tc.audio, "documents": tc.documents, "transcriptionModel": tc.model})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/pipelines/voice/voice", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			res := httptest.NewRecorder()
			Handler(runtime, fstest.MapFS{}, Options{Host: "127.0.0.1", Transcribers: backend.TranscriptionModels{PocketSphinx: transcriber}}).ServeHTTP(res, req)
			if res.Code != tc.status || !strings.Contains(res.Body.String(), tc.want) || calls != tc.calls {
				t.Fatalf("HTTP %d with %d transcriptions: %s", res.Code, calls, res.Body.String())
			}
		})
	}
}

func TestSpokenRetrievalCancelsActiveTranscription(t *testing.T) {
	runtime := streamingRuntime(t, nil)
	definition := pipeline.Definition{SchemaVersion: 1, ID: "speech", Task: "retrieval",
		EmbeddingModel: "missing-embed", RerankingModel: "missing-rank", CandidateCount: 1, TopN: 1}
	if err := runtime.Store.SavePipeline(t.Context(), definition); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	transcriber := spokenTranscriber(func(ctx context.Context, _ []byte) (backend.Transcript, error) {
		select {
		case <-started:
			return backend.Transcript{}, backend.ErrInvalidRequest
		default:
			close(started)
		}
		<-ctx.Done()
		return backend.Transcript{}, ctx.Err()
	})
	handler := Handler(runtime, fstest.MapFS{}, Options{Host: "127.0.0.1", Transcribers: backend.TranscriptionModels{PocketSphinx: transcriber}})
	request := func(ctx context.Context) *http.Request {
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1/api/v1/pipelines/speech/voice",
			strings.NewReader(`{"audio":"YXVkaW8=","documents":["north"]}`))
		req.Header.Set("Content-Type", "application/json")
		return req
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan int, 1)
	go func() {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, request(ctx))
		done <- res.Code
	}()
	select {
	case <-started:
	case status := <-done:
		t.Fatalf("transcription did not start, HTTP %d", status)
	case <-ctx.Done():
		t.Fatalf("transcription did not start: %v", ctx.Err())
	}
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, request(t.Context()))
	if res.Code != 429 {
		t.Fatalf("concurrent response was HTTP %d", res.Code)
	}
	cancel()
	if status := <-done; status != 504 {
		t.Fatalf("canceled response was HTTP %d", status)
	}
}
