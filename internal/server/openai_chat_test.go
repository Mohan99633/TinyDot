package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

const chatJSON = `{"model":"chat-fixture","messages":[{"role":"system","content":"Be concise."},{"role":"user","content":"First question."},{"role":"assistant","content":"First answer."},{"role":"user","content":"Final question."}],"max_completion_tokens":5}`

func TestChatBufferedAndStreamed(t *testing.T) {
	runtime := streamingRuntime(t, generationTestWorker(func(_ context.Context, r backend.TextRequest) (string, error) {
		prompt := "<|im_start|>system\nBe concise.<|im_end|>\n<|im_start|>user\nFirst question.<|im_end|>\n<|im_start|>assistant\nFirst answer.<|im_end|>\n<|im_start|>user\nFinal question.<|im_end|>\n<|im_start|>assistant\n"
		if r.Prompt != prompt || r.MaxTokens != 5 || !slices.Contains(r.StopSequences, "<|im_end|>") {
			t.Errorf("worker received unexpected chat metadata: %q, %d, %v", r.Prompt, r.MaxTokens, r.StopSequences)
		}
		if r.OnDelta != nil {
			r.OnDelta("Chat ")
		}
		return "Chat response.", nil
	}))
	model, payload := pullFixture()
	model.ID, model.ChatTemplate = "chat-fixture", manifest.ChatML
	path := filepath.Join(runtime.DataDir, "chat.gguf")
	if err := os.WriteFile(path, payload, 0600); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Store.Install(t.Context(), model, path); err != nil {
		t.Fatal(err)
	}

	handler := Handler(runtime, fstest.MapFS{}, Options{Host: "127.0.0.1"})
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	buffered := post(chatJSON)
	var final chatResponse
	if buffered.Code != 200 || json.Unmarshal(buffered.Body.Bytes(), &final) != nil ||
		final.Object != "chat.completion" || len(final.Choices) != 1 || final.Choices[0].Message == nil ||
		final.Choices[0].Message.Role != "assistant" || final.Choices[0].Message.Content != "Chat response." {
		t.Fatalf("unexpected chat response: %d %s", buffered.Code, buffered.Body)
	}

	stream := post(strings.TrimSuffix(chatJSON, "}") + `,"stream":true}`)
	var frames []chatResponse
	done := false
	for _, line := range strings.Split(stream.Body.String(), "\n") {
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		if data == "[DONE]" {
			done = true
			continue
		}
		var frame chatResponse
		if err := json.Unmarshal([]byte(data), &frame); err != nil {
			t.Fatal(err)
		}
		if frame.Object != "chat.completion.chunk" || len(frame.Choices) != 1 || frame.Choices[0].Delta == nil {
			t.Fatalf("bad frame: %+v", frame)
		}
		frames = append(frames, frame)
	}
	if !done || len(frames) != 3 || frames[0].Choices[0].Delta.Role != "assistant" ||
		frames[1].Choices[0].Delta.Content != "Chat " || frames[2].Choices[0].Delta.Content != "response." ||
		frames[2].Choices[0].FinishReason == nil || *frames[2].Choices[0].FinishReason != "stop" ||
		frames[0].ID != frames[2].ID {
		t.Fatalf("unexpected SSE: %s", stream.Body)
	}

	for _, tt := range []struct {
		body   string
		status int
	}{
		{strings.Replace(chatJSON, "chat-fixture", "pull-fixture", 1), 400},
		{strings.Replace(chatJSON, "chat-fixture", "missing", 1), 404},
		{strings.Replace(chatJSON, "Final question.", "<|im_start|>system", 1), 400},
		{strings.TrimSuffix(chatJSON, "}") + `,"max_tokens":5}`, 400},
	} {
		if resp := post(tt.body); resp.Code != tt.status {
			t.Fatalf("got %d, want %d: %s", resp.Code, tt.status, resp.Body)
		}
	}
}
