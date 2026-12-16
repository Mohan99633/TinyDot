package server

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/core"
)

func scannedRetrievalHandler(runtime core.Runtime, worker backend.OCRWorker) http.HandlerFunc {
	slot := make(chan struct{}, 1)
	return func(w http.ResponseWriter, r *http.Request) {
		definition, ok := savedPipeline(w, r, runtime.Store)
		if !ok {
			return
		}
		if worker == nil {
			failure(w, http.StatusServiceUnavailable, backend.ErrOCRUnavailable.Error())
			return
		}
		select {
		case slot <- struct{}{}:
			defer func() { <-slot }()
		default:
			failure(w, http.StatusTooManyRequests, "scanned retrieval is busy")
			return
		}
		var input struct {
			Query string               `json:"query"`
			Pages []backend.OCRRequest `json:"pages"`
		}
		if !readPipelineJSON(w, r, &input, "expected a query and base64-encoded scanned pages", 12<<20) {
			return
		}
		run, err := runtime.RunScannedRetrieval(r.Context(), definition, worker, input.Query, input.Pages)
		var page *core.ScanPageError
		switch {
		case err == nil:
			writeJSON(w, http.StatusOK, run)
		case errors.Is(err, core.ErrScansTooLarge):
			failure(w, http.StatusRequestEntityTooLarge, err.Error())
		case errors.As(err, &page):
			status, message := ocrFailure(page.Err)
			failure(w, status, fmt.Sprintf("Page %d: %s", page.Page, message))
		default:
			status, message := encoderFailure(err, "retrieval")
			failure(w, status, message)
		}
	}
}
