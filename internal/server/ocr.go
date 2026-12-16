package server

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/Mohan99633/TinyDot/internal/backend"
)

func ocrHandler(worker backend.OCRWorker) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || (mediaType != "image/png" && mediaType != "image/jpeg") {
			failure(w, http.StatusUnsupportedMediaType, "expected a raw PNG or JPEG image")
			return
		}
		if worker == nil {
			failure(w, http.StatusServiceUnavailable, backend.ErrOCRUnavailable.Error())
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, backend.MaxOCRImageBytes)
		image, err := io.ReadAll(r.Body)
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				failure(w, http.StatusRequestEntityTooLarge, "image exceeds 8 MiB")
			} else {
				failure(w, http.StatusBadRequest, "could not read image")
			}
			return
		}
		result, err := worker.Recognize(r.Context(), backend.OCRRequest{Image: image, MediaType: mediaType})
		if err == nil {
			writeJSON(w, http.StatusOK, result)
			return
		}
		status, message := ocrFailure(err)
		failure(w, status, message)
	}
}

func ocrFailure(err error) (int, string) {
	switch {
	case errors.Is(err, backend.ErrInvalidRequest):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, backend.ErrBusy):
		return http.StatusTooManyRequests, err.Error()
	case errors.Is(err, backend.ErrOCRUnavailable):
		return http.StatusServiceUnavailable, err.Error()
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout, "OCR cancelled or timed out"
	default:
		return http.StatusBadGateway, "OCR worker failed; check the image and installed English language data"
	}
}
