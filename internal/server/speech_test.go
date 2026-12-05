package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Mohan99633/TinyDot/internal/backend"
)

type speechFixture struct{}

func (speechFixture) Synthesize(_ context.Context, request backend.SpeechRequest) ([]byte, error) {
	if request.Text == "" {
		return nil, backend.ErrInvalidRequest
	}
	switch request.Format {
	case backend.SpeechMP3, backend.SpeechFLAC:
		if request.Text == "encoder missing" {
			return nil, backend.ErrSpeechEncoderUnavailable
		}
		return []byte(request.Format), nil
	default:
		return []byte("wave bytes"), nil
	}
}

func TestSpeechRouteContract(t *testing.T) {
	for _, tt := range []struct {
		body, mediaType string
		speaker         backend.SpeechWorker
		want            int
	}{
		{`{"text":"hello","voice":"en-gb"}`, "application/json", speechFixture{}, 200},
		{`{"text":""}`, "application/json", speechFixture{}, 400},
		{`{"text":"hello","unknown":true}`, "application/json", speechFixture{}, 400},
		{`{"text":"hello"}{}`, "application/json", speechFixture{}, 400},
		{`{"text":"hello"}`, "text/plain", speechFixture{}, 415},
		{`{"text":"hello"}`, "application/json", nil, 503},
	} {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/audio/speech", strings.NewReader(tt.body))
		request.Header.Set("Content-Type", tt.mediaType)
		reply := httptest.NewRecorder()
		speechHandler(tt.speaker)(reply, request)
		if reply.Code != tt.want {
			t.Errorf("body %s: got %d, want %d", tt.body, reply.Code, tt.want)
		}
		if tt.want == 200 && (reply.Header().Get("Content-Type") != "audio/wav" || reply.Body.String() != "wave bytes") {
			t.Fatalf("unexpected audio response: %v %q", reply.Header(), reply.Body)
		}
	}
}

func TestCompressedSpeechRoutes(t *testing.T) {
	for _, tt := range []struct {
		format, mediaType string
	}{
		{"mp3", "audio/mpeg"},
		{"flac", "audio/flac"},
	} {
		for _, route := range []struct {
			path, payload string
			handler       http.HandlerFunc
		}{
			{"/api/v1/audio/speech", `{"text":"hello","format":"` + tt.format + `"}`, speechHandler(speechFixture{})},
			{"/v1/audio/speech", `{"input":"hello","model":"espeak-ng","voice":"en-us","response_format":"` + tt.format + `"}`, openAISpeech(speechFixture{})},
		} {
			req := httptest.NewRequest(http.MethodPost, route.path, strings.NewReader(route.payload))
			req.Header.Set("Content-Type", "application/json")
			res := httptest.NewRecorder()
			route.handler.ServeHTTP(res, req)
			if res.Code != 200 || res.Header().Get("Content-Type") != tt.mediaType || res.Body.String() != tt.format {
				t.Fatalf("%s %s: status %d, media type %q and body %q", route.path, tt.format, res.Code, res.Header().Get("Content-Type"), res.Body)
			}
			req = httptest.NewRequest(http.MethodPost, route.path, strings.NewReader(strings.Replace(route.payload, "hello", "encoder missing", 1)))
			req.Header.Set("Content-Type", "application/json")
			res = httptest.NewRecorder()
			route.handler.ServeHTTP(res, req)
			if res.Code != 503 {
				t.Fatalf("%s: expected unavailable encoder, got %d", route.path, res.Code)
			}
		}
	}
}
