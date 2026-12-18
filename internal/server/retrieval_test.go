package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Mohan99633/TinyDot/internal/artifact"
	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/core"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

type retrievalEmbedder func(context.Context, backend.EmbeddingRequest) ([][]float64, error)

func (f retrievalEmbedder) Embed(ctx context.Context, request backend.EmbeddingRequest) ([][]float64, error) {
	return f(ctx, request)
}

func TestRetrievalPipelineHTTP(t *testing.T) {
	var answerText string
	answerWorker := generationTestWorker(func(_ context.Context, request backend.TextRequest) (string, error) {
		if !strings.Contains(request.Grammar, `citation ::= "[3]" | "[4]"`) || strings.Contains(request.Grammar, "navigation") {
			t.Fatalf("expected only the supplied passage labels in the grammar: %q", request.Grammar)
		}
		if !strings.Contains(request.Prompt, "[3]\nnavigation") ||
			!strings.Contains(request.Prompt, "[4]\nsail") ||
			strings.Contains(request.Prompt, "bread") || strings.Contains(request.Prompt, "[2]\nnorth") {
			t.Fatalf("answer prompt contains the wrong passages: %q", request.Prompt)
		}
		return answerText, nil
	})
	runtime := streamingRuntime(t, answerWorker)
	chat, chatPayload := pullFixture()
	chat.ID, chat.ChatTemplate = "answer", manifest.ChatML
	chatPath := filepath.Join(t.TempDir(), "answer.gguf")
	if err := os.WriteFile(chatPath, chatPayload, 0600); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Store.Install(t.Context(), chat, chatPath); err != nil {
		t.Fatal(err)
	}
	for i, task := range []string{manifest.Embeddings, manifest.Reranking} {
		model, payload := pullFixture()
		payload = append(payload, byte(i))
		model.ID, model.Task, model.ChatTemplate = task, task, ""
		model.Architecture = []string{"bert", "jina-bert-v2"}[i]
		model.Artifact.URL = ""
		model.Artifact.Bytes = int64(len(payload))
		model.Artifact.SHA256 = fmt.Sprintf("%x", sha256.Sum256(payload))
		path := filepath.Join(t.TempDir(), "pipeline.gguf")
		if err := os.WriteFile(path, payload, 0600); err != nil {
			t.Fatal(err)
		}
		if err := runtime.Store.Install(t.Context(), model, path); err != nil {
			t.Fatal(err)
		}
	}

	var embedded, ranked int
	embed := retrievalEmbedder(func(_ context.Context, request backend.EmbeddingRequest) ([][]float64, error) {
		embedded++
		if !slices.Equal(request.Inputs, []string{"compass", "bread", "north", "navigation", "sail"}) {
			t.Fatalf("embedding inputs: %v", request.Inputs)
		}
		return [][]float64{{1, 0}, {0, 1}, {1, 0}, {0.6, 0.8}, {0.6, -0.8}}, nil
	})
	ranker := rerankFixture(func(_ context.Context, request backend.RerankRequest) ([]float64, error) {
		ranked++
		if request.Query != "compass" || !slices.Equal(request.Documents, []string{"north", "navigation", "sail"}) {
			t.Fatalf("ranking input: %+v", request)
		}
		return []float64{0.3, 0.8, 0.8}, nil
	})
	handler := Handler(runtime.WithEmbeddingWorker(embed).WithRerankWorker(ranker), fstest.MapFS{}, Options{Host: "127.0.0.1"})
	valid := `{"embeddingModel":"embeddings","rerankingModel":"reranking","query":"compass","documents":["bread","north","navigation","sail"],"candidateCount":3,"topN":2}`
	for _, test := range []struct {
		body   string
		status int
		needle string
	}{
		{strings.Replace(valid, `"candidateCount":3`, `"candidateCount":5`, 1), 400, "candidateCount"},
		{strings.Replace(valid, `"topN":2`, `"topN":4`, 1), 400, "topN"},
		{strings.Replace(valid, `"rerankingModel":"reranking"`, `"rerankingModel":"missing"`, 1), 404, "model is not installed"},
		{strings.Replace(valid, `"rerankingModel":"reranking"`, `"rerankingModel":"embeddings"`, 1), 400, "not a reranking model"},
		{strings.Replace(valid, `"topN":2`, `"remoteEndpoint":"https://example.org"`, 1), 400, "expected one retrieval request"},
		{valid, 200, `"results":[{"index":2,"embeddingScore":0.6,"relevanceScore":0.8},{"index":3,"embeddingScore":0.6,"relevanceScore":0.8}]`},
	} {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/pipelines/retrieval", strings.NewReader(test.body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != test.status || !strings.Contains(res.Body.String(), test.needle) {
			t.Errorf("status %d, body %s", res.Code, res.Body)
		}
	}
	if embedded != 1 || ranked != 1 {
		t.Fatalf("worker calls: embeddings=%d, reranking=%d", embedded, ranked)
	}
	saved := `{"schemaVersion":1,"id":"search","task":"retrieval","embeddingModel":"embeddings","rerankingModel":"reranking","candidateCount":3,"topN":2}`
	updated := strings.Replace(saved, `"topN":2`, `"topN":1`, 1)
	update := `{"expected":` + saved + `,"definition":` + updated + `}`
	for _, test := range []struct {
		method, path, body string
		status             int
		needle             string
	}{
		{"GET", "", "", 200, "[]"},
		{"POST", "", saved, 200, `"id":"search"`},
		{"POST", "", saved, 200, `"id":"search"`},
		{"POST", "", strings.Replace(saved, `"topN":2`, `"topN":1`, 1), 409, "different definition"},
		{"GET", "/search", "", 200, saved},
		{"GET", "", "", 200, saved},
		{"POST", "/search/run", `{"query":"compass","documents":["bread","north","navigation","sail"],"embeddingModel":"other"}`, 400, "expected one pipeline run"},
		{"POST", "/search/run", `{"query":"compass","documents":["bread","north","navigation","sail"]}`, 200, `"results":[{"index":2`},
		{"PUT", "/search", saved, 400, "expected original"},
		{"PUT", "/other", update, 400, "match the pipeline ID"},
		{"PUT", "/search", strings.Replace(update, `"topN":1`, `"topN":5`, 1), 400, "topN"},
		{"PUT", "/search", update, 200, updated},
		{"PUT", "/search", update, 409, "changed or was deleted"},
		{"GET", "/search", "", 200, updated},
		{"DELETE", "/search", "", 204, ""},
		{"PUT", "/search", update, 409, "changed or was deleted"},
		{"DELETE", "/search", "", 204, ""},
		{"GET", "/search", "", 404, "pipeline is not saved"},
	} {
		req := httptest.NewRequest(test.method, "http://127.0.0.1/api/v1/pipelines"+test.path, strings.NewReader(test.body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != test.status || !strings.Contains(res.Body.String(), test.needle) {
			t.Errorf("%s %s: status %d, body %s", test.method, test.path, res.Code, res.Body)
		}
	}
	if embedded != 2 || ranked != 2 {
		t.Fatalf("saved run worker calls: embeddings=%d, reranking=%d", embedded, ranked)
	}
	withAnswer := strings.Replace(saved, `"id":"search"`, `"id":"answers","answerModel":"answer"`, 1)
	create := httptest.NewRequest("POST", "http://127.0.0.1/api/v1/pipelines", strings.NewReader(withAnswer))
	create.Header.Set("Content-Type", "application/json")
	created := httptest.NewRecorder()
	handler.ServeHTTP(created, create)
	if created.Code != 200 {
		t.Fatalf("save answer pipeline: %d %s", created.Code, created.Body.String())
	}
	for _, tc := range []struct {
		workerText, status string
		citations          []int
	}{
		{"Use a compass for navigation [3]. A sailor may need one [4] [3].", "cited", []int{2, 3}},
		{"Wrong passage [2].", "unverified", nil},
		{"An answer without a citation.", "unverified", nil},
		{"[3] [4]", "unverified", nil},
		{"Insufficient context.", "insufficient_context", nil},
	} {
		answerText = tc.workerText
		req := httptest.NewRequest("POST", "http://127.0.0.1/api/v1/pipelines/answers/run",
			strings.NewReader(`{"query":"compass","documents":["bread","north","navigation","sail"]}`))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		var run core.RetrievalRun
		if err := json.Unmarshal(res.Body.Bytes(), &run); err != nil || res.Code != 200 || run.Answer == nil ||
			run.Answer.Status != tc.status || !slices.Equal(run.Answer.Citations, tc.citations) ||
			(run.Answer.Text != "") != (tc.status == "cited") {
			t.Fatalf("answer %q returned %d %s", tc.workerText, res.Code, res.Body.String())
		}
	}

}

func TestRealRetrievalService(t *testing.T) {
	tool, root := os.Getenv("TINYDOT_TEST_RERANK_WORKER"), os.Getenv("TINYDOT_TEST_RERANK_STORE")
	if tool == "" || root == "" || os.Getenv("TINYDOT_TEST_RETRIEVAL") != "1" {
		t.Skip("enable with the pinned BGE and Jina models in the test store")
	}
	store, err := artifact.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	worker := backend.NewLlamaEmbedding(tool)
	answerTool := os.Getenv("TINYDOT_TEST_ANSWER_WORKER")
	var answerWorker backend.TextWorker
	if answerTool != "" {
		llama := backend.NewLlama(answerTool)
		if !llama.Available() {
			t.Fatal("answer worker unavailable")
		}
		answerWorker = llama
	}
	runtime := core.NewRuntime(store, answerWorker, root).WithEmbeddingWorker(worker).WithRerankWorker(worker)
	server := httptest.NewServer(Handler(runtime, fstest.MapFS{}, Options{Host: "127.0.0.1"}))
	defer server.Close()

	candidates, top := 2, 1
	request := core.RetrievalRequest{
		EmbeddingModel: "bge-small-en-v1.5:q4_k_m",
		RerankingModel: "jina-reranker-v1-tiny-en:q4_k_m",
		Query:          "How does a compass find north?",
		Documents: []string{
			"Let the bread dough rise somewhere warm.",
			"A compass needle aligns with the Earth's magnetic field and points north.",
			"Oceans cover most of the Earth.",
		},
		CandidateCount: &candidates, TopN: &top,
	}
	data, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	client := server.Client()
	client.Timeout = 60 * time.Second
	resp, err := client.Post(server.URL+"/api/v1/pipelines/retrieval", "application/json", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		t.Fatalf("HTTP %d: %s", resp.StatusCode, detail)
	}
	var response struct {
		EmbeddingModel string
		RerankingModel string
		Results        []core.RetrievalResult
	}
	if err := json.NewDecoder(resp.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	if response.EmbeddingModel != request.EmbeddingModel || response.RerankingModel != request.RerankingModel ||
		len(response.Results) != 1 || response.Results[0].Index != 1 || response.Results[0].EmbeddingScore <= 0 {
		t.Fatalf("expected the compass passage to lead the retrieval results: %+v", response)
	}
	t.Logf("BGE shortlisted and Jina ranked the relevant passage first: %+v", response.Results[0])
	definition := `{"schemaVersion":1,"id":"real-retrieval","task":"retrieval","embeddingModel":"bge-small-en-v1.5:q4_k_m","rerankingModel":"jina-reranker-v1-tiny-en:q4_k_m","candidateCount":8,"topN":1}`
	if answerTool != "" {
		definition = strings.TrimSuffix(definition, "}") + `,"answerModel":"smollm2-135m-instruct:q4_0"}`
	}
	resp, err = client.Post(server.URL+"/api/v1/pipelines", "application/json", strings.NewReader(definition))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("save pipeline returned HTTP %d", resp.StatusCode)
	}
	inputs := `{"query":"How does a compass find north?","documents":["A compass needle follows the Earth's magnetic field."]}`
	resp, err = client.Post(server.URL+"/api/v1/pipelines/real-retrieval/run", "application/json", strings.NewReader(inputs))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("run saved pipeline returned HTTP %d", resp.StatusCode)
	}
	var saved core.RetrievalRun
	if err := json.NewDecoder(resp.Body).Decode(&saved); err != nil || len(saved.Results) != 1 || saved.Results[0].Index != 0 {
		t.Fatalf("expected saved pipeline to return the only passage: %+v, %v", saved, err)
	}
	if answerTool == "" {
		return
	}
	if saved.Answer == nil || saved.Answer.Model != "smollm2-135m-instruct:q4_0" {
		t.Fatalf("answer stage did not return its model identity: %+v", saved.Answer)
	}
	switch saved.Answer.Status {
	case "cited":
		if saved.Answer.Text == "" || !slices.Equal(saved.Answer.Citations, []int{0}) {
			t.Fatalf("unexpected cited answer: %+v", saved.Answer)
		}
	case "insufficient_context", "unverified":
		if saved.Answer.Text != "" || len(saved.Answer.Citations) != 0 {
			t.Fatalf("unexpected text from an answer without validated citations: %+v", saved.Answer)
		}
	default:
		t.Fatalf("unknown answer status %q", saved.Answer.Status)
	}
	t.Logf("Real answer stage outcome: %s", saved.Answer.Status)
}
