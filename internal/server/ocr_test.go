package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Mohan99633/TinyDot/internal/backend"
)

type ocrFixture func(context.Context, backend.OCRRequest) (backend.OCRResult, error)

func (f ocrFixture) Recognize(ctx context.Context, request backend.OCRRequest) (backend.OCRResult, error) {
	return f(ctx, request)
}

func TestOCRHTTPContract(t *testing.T) {
	worker := ocrFixture(func(_ context.Context, r backend.OCRRequest) (backend.OCRResult, error) {
		if string(r.Image) != "fixture bytes" || r.MediaType != "image/png" {
			t.Fatal("unexpected worker input")
		}
		return backend.OCRResult{Text: "Recognized fixture"}, nil
	})
	for _, test := range []struct {
		mediaType string
		body      string
		worker    backend.OCRWorker
		status    int
		contains  string
	}{
		{"image/png", "fixture bytes", worker, 200, `"text":"Recognized fixture"`},
		{"image/png", "fixture bytes", nil, 503, "TINYDOT_TESSERACT"},
		{"image/svg+xml", "fixture bytes", worker, 415, "PNG or JPEG"},
		{"image/png", strings.Repeat("x", backend.MaxOCRImageBytes+1), worker, 413, "exceeds 8 MiB"},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/ocr", strings.NewReader(test.body))
		req.Header.Set("Content-Type", test.mediaType)
		response := httptest.NewRecorder()
		ocrHandler(test.worker).ServeHTTP(response, req)
		if response.Code != test.status || !strings.Contains(response.Body.String(), test.contains) {
			t.Errorf("%s: got status %d and body %s", test.mediaType, response.Code, response.Body)
		}
	}
}
