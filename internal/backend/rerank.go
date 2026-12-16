package backend

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

var ErrRerankerUnavailable = errors.New("reranking is unavailable; set TINYDOT_LLAMA_EMBEDDING to a trusted CPU llama-embedding build")

type RerankRequest struct {
	Artifact  string
	Query     string
	Documents []string
}

func (r RerankRequest) Validate() error {
	if err := ValidateRankingQuery(r.Query); err != nil {
		return err
	}
	if len(r.Documents) < 1 || len(r.Documents) > 16 {
		return fmt.Errorf("%w: expected 1–16 documents", ErrInvalidRequest)
	}
	for _, document := range r.Documents {
		if err := ValidateRankingDocument(document); err != nil {
			return err
		}
	}
	return nil
}

func ValidateRankingQuery(query string) error {
	if !validRankingText(query, 512) {
		return fmt.Errorf("%w: query must be nonempty UTF-8 text up to 512 bytes without NUL", ErrInvalidRequest)
	}
	return nil
}

func ValidateRankingDocument(document string) error {
	if !validRankingText(document, 1536) {
		return fmt.Errorf("%w: each document must be nonempty UTF-8 text up to 1536 bytes without NUL", ErrInvalidRequest)
	}
	return nil
}

func validRankingText(text string, maximum int) bool {
	return len(text) <= maximum && strings.TrimSpace(text) != "" && utf8.ValidString(text) && !strings.ContainsRune(text, 0)
}

type RerankWorker interface {
	Rerank(context.Context, RerankRequest) ([]float64, error)
}

func (w *LlamaEmbedding) Rerank(ctx context.Context, request RerankRequest) ([]float64, error) {
	if err := request.Validate(); err != nil {
		return nil, err
	}
	if !w.Available() {
		return nil, ErrRerankerUnavailable
	}
	separator := encoderSeparator(append([]string{request.Query}, request.Documents...))
	pairs := make([]string, len(request.Documents))
	for i, document := range request.Documents {
		pairs[i] = request.Query + separator + document
	}
	output, err := w.encode(ctx, request.Artifact, pairs, "--pooling", "rank", "--embd-normalize", "-1",
		"--embd-output-format", "raw", "--cls-separator", separator)
	if err != nil {
		return nil, err
	}
	return decodeRankScores(output, len(pairs))
}

func decodeRankScores(output []byte, count int) ([]float64, error) {
	// The pinned worker prints one scalar per line for a single-label ranker.
	rows := bytes.Split(bytes.TrimSpace(output), []byte{'\n'})
	if len(rows) != count {
		return nil, fmt.Errorf("llama.cpp returned %d score rows for %d documents", len(rows), count)
	}
	scores := make([]float64, count)
	for i, row := range rows {
		score, err := strconv.ParseFloat(string(bytes.TrimSpace(row)), 64)
		if err != nil || math.IsNaN(score) || math.IsInf(score, 0) {
			return nil, errors.New("llama.cpp returned an invalid relevance score")
		}
		scores[i] = score
	}
	return scores, nil
}
