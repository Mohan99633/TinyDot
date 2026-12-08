package backend

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"
)

const MaxOCRImageBytes = 8 << 20
const maxOCRDimension = 4096

var ErrOCRUnavailable = errors.New("OCR is unavailable; configure TINYDOT_TESSERACT with English language data installed")

type OCRRequest struct {
	Image     []byte
	MediaType string
}

type OCRResult struct {
	Text string `json:"text"`
}

type OCRWorker interface {
	Recognize(context.Context, OCRRequest) (OCRResult, error)
}

type Tesseract struct {
	executable string
	slot       chan struct{}
}

func NewTesseract(executable string) *Tesseract {
	return &Tesseract{executable: resolveWorkerExecutable(executable), slot: make(chan struct{}, 1)}
}

func (t *Tesseract) Available() bool { return t.executable != "" }

func (r OCRRequest) validate() error {
	if len(r.Image) == 0 || len(r.Image) > MaxOCRImageBytes {
		return fmt.Errorf("%w: expected an image up to 8 MiB", ErrInvalidRequest)
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(r.Image))
	if err != nil || (format != "png" && format != "jpeg") {
		return fmt.Errorf("%w: expected a valid PNG or JPEG image", ErrInvalidRequest)
	}
	if r.MediaType != "" && r.MediaType != "image/"+format {
		return fmt.Errorf("%w: image data does not match its Content-Type", ErrInvalidRequest)
	}
	if config.Width < 1 || config.Height < 1 || config.Width > maxOCRDimension || config.Height > maxOCRDimension {
		return fmt.Errorf("%w: image dimensions must be between 1 and 4096 pixels per side", ErrInvalidRequest)
	}
	return nil
}

func (t *Tesseract) Recognize(ctx context.Context, request OCRRequest) (OCRResult, error) {
	if !t.Available() {
		return OCRResult{}, ErrOCRUnavailable
	}
	if err := request.validate(); err != nil {
		return OCRResult{}, err
	}
	select {
	case t.slot <- struct{}{}:
		defer func() { <-t.slot }()
	default:
		return OCRResult{}, ErrBusy
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "tinydot-ocr-")
	if err != nil {
		return OCRResult{}, err
	}
	defer os.RemoveAll(dir)
	cmd := exec.CommandContext(ctx, t.executable, "stdin", "stdout", "-l", "eng", "--dpi", "300")
	cmd.Dir = dir
	cmd.Env = append(workerEnv(), "OMP_THREAD_LIMIT=4")
	cmd.Stdin = bytes.NewReader(request.Image)
	cmd.WaitDelay = 2 * time.Second
	stdout := &boundedOutput{limit: 64 << 10}
	cmd.Stdout, cmd.Stderr = stdout, io.Discard
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return OCRResult{}, ctx.Err()
		}
		return OCRResult{}, fmt.Errorf("Tesseract OCR failed: %w", err)
	}
	if !utf8.Valid(stdout.Bytes()) {
		return OCRResult{}, errors.New("Tesseract returned invalid UTF-8")
	}
	return OCRResult{Text: strings.TrimSpace(stdout.String())}, nil
}
