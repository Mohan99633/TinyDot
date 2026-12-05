package server

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/core"
)

func TestOpenAIAudioSpeech(t *testing.T) {
	handler := Handler(core.Runtime{}, fstest.MapFS{}, Options{Host: "127.0.0.1", Speaker: speechFixture{}})
	for _, tt := range []struct {
		payload string
		status  int
	}{
		{`{"model":"espeak-ng","input":"Hello","voice":"en-us","response_format":"wav","speed":1}`, 200},
		{`{"model":"espeak-ng","input":"Hello","voice":"en-gb"}`, 200},
		{`{"model":"piper-amy","input":"Hello","voice":"amy"}`, 200},
		{`{"model":"piper-amy","input":"Hello","voice":"en-us"}`, 400},
		{`{"model":"tts-1","input":"Hello","voice":"en-us"}`, 400},
		{`{"model":"espeak-ng","input":"Hello","voice":"alloy"}`, 400},
		{`{"model":"espeak-ng","input":"Hello","voice":"en-us","speed":1.2}`, 400},
		{`{"model":"espeak-ng","input":"Hello","voice":"en-us","response_format":"ogg"}`, 400},
		{`{"model":"espeak-ng","input":"Hello","voice":"en-us","stream_format":"sse"}`, 400},
		{`{"model":"espeak-ng","input":"Hello","voice":"en-us"}{}`, 400},
		{`{"input":"` + strings.Repeat("x", 33<<10) + `"}`, 413},
	} {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/v1/audio/speech", strings.NewReader(tt.payload))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != tt.status {
			t.Fatalf("got %d, want %d: %s", res.Code, tt.status, res.Body)
		}
		if res.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("expected no-store for audio response")
		}
		if tt.status == 200 {
			if res.Header().Get("Content-Type") != "audio/wav" || res.Body.String() != "wave bytes" {
				t.Fatalf("unexpected audio response %q", res.Body)
			}
		} else {
			assertOpenAIError(t, res)
		}
	}
}

func TestOpenAITranscription(t *testing.T) {
	handler := Handler(core.Runtime{}, fstest.MapFS{}, Options{Host: "127.0.0.1", Transcribers: backend.TranscriptionModels{PocketSphinx: transcriberFixture{}, Whisper: transcriberFixture{}}})
	for _, tt := range []struct {
		format, model, language, file string
		duplicate                     bool
		status                        int
	}{
		{"json", "pocketsphinx", "en", "wav fixture", false, 200},
		{"json", "whisper-tiny-en", "en", "wav fixture", false, 200},
		{"text", "pocketsphinx", "", "wav fixture", false, 200},
		{"srt", "pocketsphinx", "", "wav fixture", false, 400},
		{"", "whisper-1", "", "wav fixture", false, 400},
		{"", "pocketsphinx", "fr", "wav fixture", false, 400},
		{"", "pocketsphinx", "", "", false, 400},
		{"", "pocketsphinx", "", "wav fixture", true, 400},
		{"", "pocketsphinx", "", "invalid audio", false, 400},
		{"", "pocketsphinx", "", strings.Repeat("x", backend.MaxTranscriptionBytes+1), false, 413},
	} {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		for key, value := range map[string]string{"language": tt.language, "response_format": tt.format, "model": tt.model} {
			if err := form.WriteField(key, value); err != nil {
				t.Fatal(err)
			}
		}
		if tt.file != "" {
			fileCount := 1
			if tt.duplicate {
				fileCount++
			}
			for i := 0; i < fileCount; i++ {
				part, err := form.CreateFormFile("file", "example.wav")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := io.WriteString(part, tt.file); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/v1/audio/transcriptions", &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != tt.status {
			t.Fatalf("got %d, want %d: %s", res.Code, tt.status, res.Body)
		}
		switch {
		case tt.status != 200:
			assertOpenAIError(t, res)
		case tt.format == "text":
			if res.Body.String() != "a transcript" || !strings.HasPrefix(res.Header().Get("Content-Type"), "text/plain") {
				t.Fatalf("unexpected text response: %q", res.Body)
			}
		default:
			if res.Body.String() != "{\"text\":\"a transcript\"}\n" {
				t.Fatalf("unexpected JSON response: %q", res.Body)
			}
		}
	}
}

func TestOpenAIBearerAuthIsScoped(t *testing.T) {
	const password = "a-long-test-password"
	h := protect(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }),
		Options{Host: "0.0.0.0", AllowedHost: "private.example", Password: password})
	for _, tt := range []struct {
		path, authorization, origin string
		status                      int
	}{
		{"/v1/audio/speech", "Bearer " + password, "", 204},
		{"/v1/audio/speech", "Bearer wrong", "", 401},
		{"/api/v1/audio/speech", "Bearer " + password, "", 401},
		{"/v1/audio/speech", "Bearer " + password, "https://other.example", 403},
	} {
		req := httptest.NewRequest(http.MethodPost, "https://private.example"+tt.path, nil)
		req.Header.Set("Authorization", tt.authorization)
		req.Header.Set("Origin", tt.origin)
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		if res.Code != tt.status {
			t.Errorf("%s: got %d, want %d", tt.path, res.Code, tt.status)
		}
	}
}

func assertOpenAIError(t *testing.T, res *httptest.ResponseRecorder) {
	t.Helper()
	var body struct {
		Error openAIError `json:"error"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil || body.Error.Message == "" || body.Error.Type == "" {
		t.Fatalf("expected an error envelope, got %q (%v)", res.Body, err)
	}
}
