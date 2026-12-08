package server

import (
	"cmp"
	"net/http"
	"slices"

	"github.com/Mohan99633/TinyDot/internal/core"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

type rerankResult struct {
	Index int     `json:"index"`
	Score float64 `json:"relevance_score"`
}

func rerankHandler(runtime core.Runtime) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Model     string   `json:"model"`
			Query     string   `json:"query"`
			Documents []string `json:"documents"`
			TopN      *int     `json:"top_n"`
		}
		if !readOpenAIJSON(w, r, &request, "expected a reranking request with model, query, and text documents") {
			return
		}
		count := len(request.Documents)
		if !manifest.ValidID(request.Model) || (request.TopN != nil && (*request.TopN < 1 || *request.TopN > count)) {
			openAIFailure(w, 400, "expected an installed model ID and top_n between one and the number of documents")
			return
		}
		scores, err := runtime.Rerank(r.Context(), request.Model, request.Query, request.Documents)
		if err != nil {
			status, message := encoderFailure(err, "reranking")
			openAIFailure(w, status, message)
			return
		}
		if len(scores) != count {
			openAIFailure(w, 502, "reranking worker returned an unexpected number of scores")
			return
		}
		results := make([]rerankResult, count)
		for i, score := range scores {
			results[i] = rerankResult{Index: i, Score: score}
		}
		slices.SortStableFunc(results, func(a, b rerankResult) int { return cmp.Compare(b.Score, a.Score) })
		if request.TopN != nil {
			results = results[:*request.TopN]
		}
		writeJSON(w, 200, struct {
			Model   string         `json:"model"`
			Results []rerankResult `json:"results"`
		}{Model: request.Model, Results: results})
	}
}
