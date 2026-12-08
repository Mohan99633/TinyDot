package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"

	"github.com/Mohan99633/TinyDot/internal/backend"
)

func runOCR(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("ocr", flag.ContinueOnError)
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("usage: tinydot ocr IMAGE")
	}
	worker := backend.NewTesseract(os.Getenv("TINYDOT_TESSERACT"))
	if !worker.Available() {
		return backend.ErrOCRUnavailable
	}
	path := flags.Arg(0)
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > backend.MaxOCRImageBytes {
		return errors.New("expected a regular image file up to 8 MiB")
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	image, err := io.ReadAll(io.LimitReader(file, backend.MaxOCRImageBytes+1))
	if err != nil {
		return err
	}
	result, err := worker.Recognize(ctx, backend.OCRRequest{Image: image})
	if err != nil {
		return err
	}
	return jsonOutput(result)
}
