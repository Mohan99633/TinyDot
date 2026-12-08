package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Mohan99633/TinyDot/internal/artifact"
	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/core"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

type rerankFixture func(context.Context, backend.RerankRequest) ([]float64, error)

func (f rerankFixture) Rerank(ctx context.Context, r backend.RerankRequest) ([]float64, error) {
	return f(ctx, r)
}

func TestRerankEndpoint(t *testing.T) {
	runtime := streamingRuntime(t, unusedWorker{})
	model, payload := pullFixture()
	model.ID, model.Architecture, model.Task, model.ChatTemplate = "ranker", "jina-bert-v2", manifest.Reranking, ""
	path := filepath.Join(t.TempDir(), "ranker.gguf")
	if err := os.WriteFile(path, payload, 0600); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Store.Install(t.Context(), model, path); err != nil {
		t.Fatal(err)
	}
	worker := rerankFixture(func(_ context.Context, r backend.RerankRequest) ([]float64, error) {
		if r.Query != "compass" || len(r.Documents) != 3 || filepath.Base(r.Artifact) != model.Artifact.SHA256 {
			t.Fatalf("unexpected rerank input: %+v", r)
		}
		return []float64{.1, .8, .8}, nil
	})
	handler := Handler(runtime.WithRerankWorker(worker), fstest.MapFS{}, Options{Host: "127.0.0.1"})
	for _, test := range []struct {
		body, expected string
		status         int
	}{
		{`{"model":"ranker","query":"compass","documents":["bread","magnetic north","navigation"],"top_n":2}`, `"results":[{"index":1,"relevance_score":0.8},{"index":2,"relevance_score":0.8}]`, 200},
		{`{"model":"ranker","query":"compass","documents":["navigation"],"top_n":2}`, "top_n between one", 400},
		{`{"model":"ranker","query":" ","documents":["navigation"]}`, "query must be nonempty", 400},
		{`{"model":"pull-fixture","query":"compass","documents":["navigation"]}`, "not a reranking model", 400},
		{`{"model":"missing","query":"compass","documents":["navigation"]}`, "model is not installed", 404},
	} {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/v1/rerank", strings.NewReader(test.body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != test.status || !strings.Contains(res.Body.String(), test.expected) {
			t.Errorf("status %d, body %s", res.Code, res.Body)
		}
	}
}

func TestRealRerankerService(t *testing.T) {
	tool, root := os.Getenv("TINYDOT_TEST_RERANK_WORKER"), os.Getenv("TINYDOT_TEST_RERANK_STORE")
	if tool == "" || root == "" {
		t.Skip("set TINYDOT_TEST_RERANK_WORKER and TINYDOT_TEST_RERANK_STORE for the installed Jina model")
	}
	store, err := artifact.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const id = "jina-reranker-v1-tiny-en:q4_k_m"
	model, err := store.Model(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	path, err := store.Blob(model.Artifact.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	digest := sha256.New()
	size, err := io.Copy(digest, file)
	if err != nil || size != model.Artifact.Bytes || fmt.Sprintf("%x", digest.Sum(nil)) != model.Artifact.SHA256 {
		t.Fatalf("reranker artifact verification failed: %v", err)
	}
	worker := backend.NewLlamaEmbedding(tool)
	if !worker.Available() {
		t.Fatal("reranker worker is unavailable")
	}
	runtime := core.NewRuntime(store, nil, root).WithRerankWorker(worker)
	server := httptest.NewServer(Handler(runtime, fstest.MapFS{}, Options{Host: "127.0.0.1"}))
	defer server.Close()
	client := server.Client()
	client.Timeout = 30 * time.Second
	body := `{"model":"` + id + `","query":"How does a compass find north?","documents":["Let the bread dough rise in a warm place.","A compass needle aligns with the Earth's magnetic field and points north.","Oceans cover most of the Earth."]}`
	resp, err := client.Post(server.URL+"/v1/rerank", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		t.Fatalf("HTTP %d: %s", resp.StatusCode, detail)
	}
	var response struct {
		Model   string
		Results []rerankResult
	}
	if err := json.NewDecoder(resp.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	if response.Model != id || len(response.Results) != 3 || response.Results[0].Index != 1 ||
		response.Results[0].Score <= response.Results[1].Score {
		t.Fatalf("expected the compass passage to rank first: %+v", response)
	}
	t.Logf("verified %d bytes and relevance ordering through HTTP", size)
}
