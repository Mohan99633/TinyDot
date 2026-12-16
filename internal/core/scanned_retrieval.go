package core

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/pipeline"
)

const maxScannedPages = 4

var ErrScansTooLarge = errors.New("scanned pages together exceed 8 MiB")

type ScannedRetrievalRun struct {
	RetrievalRun
	Documents []string `json:"documents"`
}

type ScanPageError struct {
	Page int
	Err  error
}

func (e *ScanPageError) Error() string { return fmt.Sprintf("page %d: %v", e.Page, e.Err) }
func (e *ScanPageError) Unwrap() error { return e.Err }

func (r Runtime) RunScannedRetrieval(ctx context.Context, definition pipeline.Definition, worker backend.OCRWorker,
	query string, pages []backend.OCRRequest) (ScannedRetrievalRun, error) {
	if worker == nil {
		return ScannedRetrievalRun{}, backend.ErrOCRUnavailable
	}
	if err := backend.ValidateRankingQuery(query); err != nil {
		return ScannedRetrievalRun{}, err
	}
	if len(pages) == 0 || len(pages) > maxScannedPages {
		return ScannedRetrievalRun{}, fmt.Errorf("%w: expected 1 to %d scanned pages", backend.ErrInvalidRequest, maxScannedPages)
	}
	total := 0
	for _, page := range pages {
		total += len(page.Image)
		if total > backend.MaxOCRImageBytes {
			return ScannedRetrievalRun{}, ErrScansTooLarge
		}
	}
	for i, page := range pages {
		if page.MediaType != "image/png" && page.MediaType != "image/jpeg" {
			return ScannedRetrievalRun{}, &ScanPageError{i + 1, fmt.Errorf("%w: expected PNG or JPEG", backend.ErrInvalidRequest)}
		}
		if err := page.Validate(); err != nil {
			return ScannedRetrievalRun{}, &ScanPageError{i + 1, err}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, retrievalTimeout)
	defer cancel()
	documents := make([]string, 0, len(pages))
	for i, page := range pages {
		if err := ctx.Err(); err != nil {
			return ScannedRetrievalRun{}, &ScanPageError{i + 1, err}
		}
		result, err := worker.Recognize(ctx, page)
		if err != nil {
			return ScannedRetrievalRun{}, &ScanPageError{i + 1, err}
		}
		document := strings.TrimSpace(result.Text)
		if err := backend.ValidateRankingDocument(document); err != nil {
			return ScannedRetrievalRun{}, &ScanPageError{i + 1, fmt.Errorf("%w: OCR must extract nonempty UTF-8 text up to 1536 bytes without NUL", backend.ErrInvalidRequest)}
		}
		documents = append(documents, document)
	}
	run, err := r.RunSavedRetrieval(ctx, definition, query, documents)
	if err != nil {
		return ScannedRetrievalRun{}, err
	}
	return ScannedRetrievalRun{RetrievalRun: run, Documents: documents}, nil
}
