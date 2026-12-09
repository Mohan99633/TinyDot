package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/manifest"
	"github.com/Mohan99633/TinyDot/internal/pipeline"
)

const retrievalTimeout = 2 * time.Minute

type RetrievalRequest struct {
	EmbeddingModel string   `json:"embeddingModel"`
	RerankingModel string   `json:"rerankingModel"`
	Query          string   `json:"query"`
	Documents      []string `json:"documents"`
	CandidateCount *int     `json:"candidateCount,omitempty"`
	TopN           *int     `json:"topN,omitempty"`
}

type RetrievalResult struct {
	Index          int     `json:"index"`
	EmbeddingScore float64 `json:"embeddingScore"`
	RelevanceScore float64 `json:"relevanceScore"`
}

func (r Runtime) Retrieve(ctx context.Context, request RetrievalRequest) ([]RetrievalResult, error) {
	rank := backend.RerankRequest{Query: request.Query, Documents: request.Documents}
	if err := rank.Validate(); err != nil {
		return nil, err
	}
	if len(request.Documents) > pipeline.MaxDocuments {
		return nil, fmt.Errorf("%w: retrieval accepts at most %d documents", backend.ErrInvalidRequest, pipeline.MaxDocuments)
	}
	if !manifest.ValidID(request.EmbeddingModel) || !manifest.ValidID(request.RerankingModel) {
		return nil, fmt.Errorf("%w: provide valid embedding and reranking model IDs", backend.ErrInvalidRequest)
	}
	candidates := min(8, len(request.Documents))
	if request.CandidateCount != nil {
		candidates = *request.CandidateCount
	}
	if candidates < 1 || candidates > len(request.Documents) {
		return nil, fmt.Errorf("%w: candidateCount must be between 1 and the number of documents", backend.ErrInvalidRequest)
	}
	top := min(3, candidates)
	if request.TopN != nil {
		top = *request.TopN
	}
	if top < 1 || top > candidates {
		return nil, fmt.Errorf("%w: topN must be between 1 and candidateCount", backend.ErrInvalidRequest)
	}

	ctx, cancel := context.WithTimeout(ctx, retrievalTimeout)
	defer cancel()
	rankingModel, err := r.rankingModel(ctx, request.RerankingModel)
	if err != nil {
		return nil, err
	}
	inputs := append([]string{request.Query}, request.Documents...)
	vectors, err := r.Embed(ctx, request.EmbeddingModel, inputs)
	if err != nil {
		return nil, err
	}
	results, err := shortlist(vectors, len(inputs))
	if err != nil {
		return nil, err
	}
	results = results[:candidates]
	rank.Documents = make([]string, candidates)
	for i, result := range results {
		rank.Documents[i] = request.Documents[result.Index]
	}
	scores, err := r.rankDocuments(ctx, rankingModel, rank)
	if err != nil {
		return nil, err
	}
	if len(scores) != candidates {
		return nil, errors.New("retrieval reranking worker returned an unexpected score count")
	}
	for i, score := range scores {
		if math.IsNaN(score) || math.IsInf(score, 0) {
			return nil, errors.New("retrieval reranking worker returned a nonfinite score")
		}
		results[i].RelevanceScore = score
	}
	slices.SortStableFunc(results, func(a, b RetrievalResult) int { return cmp.Compare(b.RelevanceScore, a.RelevanceScore) })
	return results[:top], nil
}

func shortlist(vectors [][]float64, count int) ([]RetrievalResult, error) {
	if count < 2 || len(vectors) != count || len(vectors[0]) == 0 {
		return nil, errors.New("retrieval embedding worker returned an unexpected vector shape")
	}
	results := make([]RetrievalResult, count-1)
	for i, vector := range vectors[1:] {
		if len(vector) != len(vectors[0]) {
			return nil, errors.New("retrieval embedding worker returned inconsistent vector widths")
		}
		var score float64
		for j, component := range vector {
			score += component * vectors[0][j]
		}
		if math.IsNaN(score) || math.IsInf(score, 0) {
			return nil, errors.New("retrieval embedding worker returned a nonfinite similarity")
		}
		results[i] = RetrievalResult{Index: i, EmbeddingScore: score}
	}
	slices.SortStableFunc(results, func(a, b RetrievalResult) int { return cmp.Compare(b.EmbeddingScore, a.EmbeddingScore) })
	return results, nil
}
