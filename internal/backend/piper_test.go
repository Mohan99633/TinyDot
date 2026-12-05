package backend

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type modelTestWorker string

func (m modelTestWorker) Synthesize(context.Context, SpeechRequest) ([]byte, error) {
	return []byte(m), nil
}

func TestSpeechModelSelection(t *testing.T) {
	models := SpeechModels{ESpeak: modelTestWorker("espeak"), Piper: modelTestWorker("piper")}
	for _, tt := range []struct{ id, want string }{
		{"", "espeak"},
		{ESpeakModel, "espeak"},
		{PiperAmyModel, "piper"},
	} {
		got, err := models.Synthesize(t.Context(), SpeechRequest{Model: tt.id})
		if err != nil || string(got) != tt.want {
			t.Fatalf("model %q: got %q (%v), want %q", tt.id, got, err, tt.want)
		}
	}
	if _, err := models.Synthesize(t.Context(), SpeechRequest{Model: "unknown"}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected invalid model, got %v", err)
	}
	models.Piper = nil
	if _, err := models.Synthesize(t.Context(), SpeechRequest{Model: PiperAmyModel}); !errors.Is(err, ErrPiperUnavailable) {
		t.Fatalf("expected unavailable neural model, got %v", err)
	}
}

func TestPiperRejectsUnexpectedModelBytes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tokens.txt")
	if err := os.WriteFile(path, make([]byte, amyTokenBytes), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyPinnedFile(t.Context(), path, amyTokenBytes, amyTokensSHA, ErrPiperUnavailable); !errors.Is(err, ErrPiperUnavailable) {
		t.Fatalf("expected checksum mismatch, got %v", err)
	}
}

func TestRealPiperSpeech(t *testing.T) {
	python, model := os.Getenv("TINYDOT_TEST_PIPER_PYTHON"), os.Getenv("TINYDOT_TEST_PIPER_MODEL_DIR")
	if python == "" || model == "" {
		t.Skip("set TINYDOT_TEST_PIPER_PYTHON and TINYDOT_TEST_PIPER_MODEL_DIR for neural speech")
	}
	p := NewPiper(python, model, os.Getenv("TINYDOT_TEST_FFMPEG"))
	audio, err := p.Synthesize(t.Context(), SpeechRequest{Text: "TinyDot generates neural speech offline.", Voice: "amy"})
	if err != nil {
		t.Fatal(err)
	}
	if len(audio) < 16000 || binary.LittleEndian.Uint32(audio[24:28]) != 16000 {
		t.Fatalf("expected 16 kHz neural audio, got %d bytes", len(audio))
	}
	if p.CompressedSpeechAvailable() {
		audio, err := p.Synthesize(t.Context(), SpeechRequest{Text: "TinyDot neural audio.", Format: SpeechMP3})
		if err != nil || inputAudioFormat(audio) != "mp3" {
			t.Fatalf("expected MP3 neural audio, got %d bytes (%v)", len(audio), err)
		}
	}
}
