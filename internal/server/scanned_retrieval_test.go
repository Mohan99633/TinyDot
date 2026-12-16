package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/pipeline"
)

func TestScannedRetrievalRejectsInvalidPagesBeforeInference(t *testing.T) {
	runtime := streamingRuntime(t, nil)
	definition := pipeline.Definition{SchemaVersion: 1, ID: "scans", Task: "retrieval",
		EmbeddingModel: "missing-embed", RerankingModel: "missing-rank", CandidateCount: 2, TopN: 1}
	if err := runtime.Store.SavePipeline(t.Context(), definition); err != nil {
		t.Fatal(err)
	}
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRdsAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	page := backend.OCRRequest{Image: png, MediaType: "image/png"}
	for _, tc := range []struct {
		name, query, text, want string
		pages                   []backend.OCRRequest
		workerErr               error
		status, calls           int
	}{
		{name: "blank query", query: " ", pages: []backend.OCRRequest{page}, status: 400, want: "query must be nonempty"},
		{name: "empty scan", query: "compass", status: 400, want: "1 to 4 scanned pages"},
		{name: "invalid second page", query: "compass",
			pages: []backend.OCRRequest{page, {Image: png, MediaType: "image/jpeg"}}, status: 400, want: "Page 2"},
		{name: "combined size", query: "compass",
			pages:  []backend.OCRRequest{page, {Image: make([]byte, backend.MaxOCRImageBytes), MediaType: "image/png"}},
			status: 413, want: "together exceed 8 MiB"},
		{name: "blank extraction", query: "compass", pages: []backend.OCRRequest{page, page},
			status: 400, want: "Page 1", calls: 1},
		{name: "long extraction", query: "compass", pages: []backend.OCRRequest{page},
			text: strings.Repeat("é", 769), status: 400, want: "1536 bytes", calls: 1},
		{name: "worker busy", query: "compass", pages: []backend.OCRRequest{page, page},
			workerErr: backend.ErrBusy, status: 429, want: "Page 1", calls: 1},
		{name: "worker canceled", query: "compass", pages: []backend.OCRRequest{page, page},
			workerErr: context.Canceled, status: 504, want: "Page 1: OCR cancelled", calls: 1},
		{name: "starts retrieval after OCR", query: "compass", pages: []backend.OCRRequest{page, page},
			text: "North", status: 404, want: "model is not installed", calls: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			worker := ocrFixture(func(ctx context.Context, _ backend.OCRRequest) (backend.OCRResult, error) {
				if _, ok := ctx.Deadline(); !ok {
					t.Error("scan stage has no deadline")
				}
				calls++
				return backend.OCRResult{Text: tc.text}, tc.workerErr
			})
			input := map[string]any{"query": tc.query, "pages": tc.pages}
			body, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/pipelines/scans/scan", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			res := httptest.NewRecorder()
			Handler(runtime, fstest.MapFS{}, Options{Host: "127.0.0.1", OCR: worker}).ServeHTTP(res, req)
			if res.Code != tc.status || !strings.Contains(res.Body.String(), tc.want) || calls != tc.calls {
				t.Fatalf("HTTP %d with %d OCR calls: %s", res.Code, calls, res.Body.String())
			}
		})
	}
}
