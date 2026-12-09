package pipeline

import (
	"errors"

	"github.com/Mohan99633/TinyDot/internal/manifest"
)

const MaxDocuments = 15

// Definition contains only the configuration needed to reuse a retrieval pipeline.
type Definition struct {
	SchemaVersion  int    `json:"schemaVersion"`
	ID             string `json:"id"`
	Task           string `json:"task"`
	EmbeddingModel string `json:"embeddingModel"`
	RerankingModel string `json:"rerankingModel"`
	CandidateCount int    `json:"candidateCount"`
	TopN           int    `json:"topN"`
	AnswerModel    string `json:"answerModel,omitempty"`
}

func (d Definition) Validate() error {
	if d.SchemaVersion != 1 || d.Task != "retrieval" || !manifest.ValidID(d.ID) {
		return errors.New("expected a version 1 retrieval pipeline and a valid pipeline ID")
	}
	if !manifest.ValidID(d.EmbeddingModel) || !manifest.ValidID(d.RerankingModel) || d.EmbeddingModel == d.RerankingModel {
		return errors.New("provide distinct valid embedding and reranking model IDs")
	}
	if d.CandidateCount < 1 || d.CandidateCount > MaxDocuments || d.TopN < 1 || d.TopN > d.CandidateCount {
		return errors.New("candidateCount must be between 1 and 15 and topN between 1 and candidateCount")
	}
	if d.AnswerModel != "" && (!manifest.ValidID(d.AnswerModel) || d.AnswerModel == d.EmbeddingModel || d.AnswerModel == d.RerankingModel) {
		return errors.New("answerModel must be a distinct valid model ID")
	}
	return nil
}
