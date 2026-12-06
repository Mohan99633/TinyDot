package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Mohan99633/TinyDot/internal/backend"
)

func TestOpenAITextModelsAndCompletion(t *testing.T) {
	runtime := streamingRuntime(t, generationTestWorker(func(_ context.Context, request backend.TextRequest) (string, error) {
		if request.MaxTokens != 7 || request.Prompt != "hello" {
			t.Errorf("unexpected request: %+v", request)
		}
		return "a completed answer", nil
	}))
	handler := Handler(runtime, fstest.MapFS{}, Options{Host: "127.0.0.1"})
	for _, tt := range []struct {
		method, path, body, fragment string
		code                         int
	}{
		{"GET", "/v1/models", "", `"data":[{"id":"pull-fixture","object":"model"`, 200},
		{"GET", "/v1/models/pull-fixture", "", `"owned_by":"TinyDot"`, 200},
		{"GET", "/v1/models/missing", "", `"message":"model is not installed"`, 404},
		{"POST", "/v1/completions", `{"model":"pull-fixture","prompt":"hello","max_tokens":7,"n":1}`, `"text":"a completed answer","logprobs":null,"finish_reason":"stop"`, 200},
		{"POST", "/v1/completions", `{"model":"missing","prompt":"hello"}`, `"error":{"message"`, 404},
		{"POST", "/v1/completions", `{"model":"pull-fixture","prompt":["hello"]}`, `"error":{"message"`, 400},
		{"POST", "/v1/completions", `{"model":"pull-fixture","prompt":"hello","n":2}`, `"error":{"message"`, 400},
		{"POST", "/v1/completions", `{"model":"pull-fixture","prompt":"hello","max_tokens":0}`, `"error":{"message"`, 400},
		{"POST", "/v1/completions", `{"model":"pull-fixture","prompt":"hello","temperature":0.2}`, `"error":{"message"`, 400},
	} {
		req := httptest.NewRequest(tt.method, "http://127.0.0.1"+tt.path, strings.NewReader(tt.body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != tt.code || !strings.Contains(res.Body.String(), tt.fragment) {
			t.Errorf("%s %s: got %d %s, want %d including %q", tt.method, tt.path, res.Code, res.Body, tt.code, tt.fragment)
		}
	}
}

func TestOpenAICompletionSSEIncludesTailAndFinish(t *testing.T) {
	runtime := streamingRuntime(t, generationTestWorker(func(_ context.Context, r backend.TextRequest) (string, error) {
		r.OnDelta("first ")
		r.OnDelta("second")
		return "first second and final", nil
	}))
	req := httptest.NewRequest(http.MethodPost, "/v1/completions", strings.NewReader(`{"model":"pull-fixture","prompt":"hello","stream":true}`))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	openAICompletions(runtime).ServeHTTP(res, req)
	if res.Code != 200 || res.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("unexpected stream response: %d %v", res.Code, res.Header())
	}
	var textPieces []string
	var id string
	finished, done := false, false
	for _, line := range strings.Split(res.Body.String(), "\n") {
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		if data == "[DONE]" {
			done = true
			continue
		}
		var event completionResponse
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			t.Fatal(err)
		}
		if id == "" {
			id = event.ID
		}
		if event.ID == "" || event.ID != id || event.Model != "pull-fixture" || event.Object != "text_completion" || len(event.Choices) != 1 {
			t.Fatalf("unexpected completion frame: %+v", event)
		}
		choice := event.Choices[0]
		textPieces = append(textPieces, choice.Text)
		if choice.FinishReason != nil {
			finished = *choice.FinishReason == "stop"
		}
	}
	if !done || !finished || !slices.Equal(textPieces, []string{"first ", "second", " and final"}) {
		t.Fatalf("unexpected stream: %s", res.Body)
	}
}
