package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Mohan99633/TinyDot/internal/artifact"
	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/core"
)

type unusedWorker struct{}

func (unusedWorker) Generate(context.Context, backend.TextRequest) (backend.TextResult, error) {
	return backend.TextResult{}, errors.New("unexpected worker invocation")
}

func TestManagementContract(t *testing.T) {
	dir := t.TempDir()
	store, err := artifact.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	handler := Handler(core.NewRuntime(store, unusedWorker{}, dir),
		fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("TinyDot index")}}, Options{Host: "127.0.0.1", Version: "test"})
	tests := []struct {
		method, path, body, contains string
		status                       int
	}{
		{"GET", "/", "", "TinyDot index", 200},
		{"GET", "/api/v1/health", "", `"status":"ready"`, 200},
		{"GET", "/api/v1/hardware", "", `"logicalCpus"`, 200},
		{"GET", "/api/v1/models", "", "[]", 200},
		{"GET", "/api/v1/registry/search?q=a", "", "search requires", 400},
		{"POST", "/api/v1/generate", `{"model":"missing","prompt":"hello","maxTokens":4}`, "model is not installed", 404},
		{"POST", "/api/v1/generate", `{"model":"x","unknown":42}`, "invalid generation request", 400},
		{"GET", "/api/invalid", "", "unknown API route", 404},
	}
	for _, tt := range tests {
		req := httptest.NewRequest(tt.method, "http://127.0.0.1"+tt.path, strings.NewReader(tt.body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != tt.status || !strings.Contains(res.Body.String(), tt.contains) {
			t.Errorf("%s %s: status %d, body %s", tt.method, tt.path, res.Code, res.Body)
		}
	}
}

func TestHostOriginAndRemoteAuthentication(t *testing.T) {
	for _, tt := range []struct {
		host, origin, password string
		options                Options
		want                   int
	}{
		{"outside.test", "", "", Options{Host: "127.0.0.1"}, 403},
		{"localhost:8080", "https://outside.test", "", Options{Host: "127.0.0.1"}, 403},
		{"localhost:8080", "http://localhost:8080", "", Options{Host: "127.0.0.1"}, 204},
		{"preview.test", "", "", Options{Host: "0.0.0.0", AllowedHost: "preview.test", Password: "test-password-long"}, 401},
		{"preview.test", "https://preview.test", "test-password-long", Options{Host: "0.0.0.0", AllowedHost: "preview.test", Password: "test-password-long"}, 204},
	} {
		h := protect(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }), tt.options)
		req := httptest.NewRequest(http.MethodPost, "https://"+tt.host+"/api/v1/generate", nil)
		req.Header.Set("Origin", tt.origin)
		if tt.password != "" {
			req.SetBasicAuth("tinydot", tt.password)
		}
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		if res.Code != tt.want {
			t.Errorf("host %s, origin %s: got %d want %d", tt.host, tt.origin, res.Code, tt.want)
		}
	}
	if (Options{Host: "0.0.0.0"}).Validate() == nil {
		t.Fatal("unauthorized remote bind accepted")
	}
}
