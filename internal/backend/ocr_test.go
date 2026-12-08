package backend

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"testing"
)

func TestOCRImageValidation(t *testing.T) {
	pngBytes := func(width int) []byte {
		t.Helper()
		var target bytes.Buffer
		if err := png.Encode(&target, image.NewGray(image.Rect(0, 0, width, 1))); err != nil {
			t.Fatal(err)
		}
		return target.Bytes()
	}
	valid := pngBytes(8)
	for _, test := range []struct {
		name string
		OCRRequest
		ok bool
	}{
		{"PNG", OCRRequest{Image: valid, MediaType: "image/png"}, true},
		{"mismatched media type", OCRRequest{Image: valid, MediaType: "image/jpeg"}, false},
		{"corrupt header", OCRRequest{Image: []byte("not an image")}, false},
		{"oversized width", OCRRequest{Image: pngBytes(4097)}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := test.OCRRequest.validate()
			if test.ok && err != nil || !test.ok && !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("unexpected validation result: %v", err)
			}
		})
	}
}
