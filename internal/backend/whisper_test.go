package backend

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"strings"
	"testing"
)

type testTranscriber string

func (w testTranscriber) Transcribe(context.Context, []byte) (Transcript, error) {
	return Transcript{Text: string(w)}, nil
}

func TestTranscriptionModelSelection(t *testing.T) {
	models := TranscriptionModels{PocketSphinx: testTranscriber("pocket"), Whisper: testTranscriber("whisper")}
	for _, tt := range []struct{ model, want string }{{"", "pocket"}, {PocketSphinxModel, "pocket"}, {WhisperTinyENModel, "whisper"}} {
		worker, err := models.Worker(tt.model)
		if err != nil {
			t.Fatal(err)
		}
		result, err := worker.Transcribe(t.Context(), nil)
		if err != nil || result.Text != tt.want {
			t.Fatalf("model %q selected %q (%v), want %q", tt.model, result.Text, err, tt.want)
		}
	}
	models.Whisper = nil
	if _, err := models.Worker(WhisperTinyENModel); !errors.Is(err, ErrWhisperUnavailable) {
		t.Fatalf("expected unavailable instead of fallback, got %v", err)
	}
	if _, err := models.Worker("whisper-1"); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected invalid model, got %v", err)
	}
}

func TestWhisperRejectsMissingModelFiles(t *testing.T) {
	if err := verifyWhisperModel(t.Context(), t.TempDir()); !errors.Is(err, ErrWhisperUnavailable) {
		t.Fatalf("expected missing model error, got %v", err)
	}
}

func TestRealWhisper(t *testing.T) {
	python, dir, wav := os.Getenv("TINYDOT_TEST_WHISPER_PYTHON"), os.Getenv("TINYDOT_TEST_WHISPER_MODEL_DIR"), os.Getenv("TINYDOT_TEST_STT_WAV")
	if python == "" || dir == "" || wav == "" {
		t.Skip("set TINYDOT_TEST_WHISPER_PYTHON, TINYDOT_TEST_WHISPER_MODEL_DIR and TINYDOT_TEST_STT_WAV for real Whisper")
	}
	recording, err := os.ReadFile(wav)
	if err != nil {
		t.Fatal(err)
	}
	worker := NewWhisperTinyEN(python, dir, os.Getenv("TINYDOT_TEST_FFMPEG"))
	result, err := worker.Transcribe(t.Context(), recording)
	if err != nil || !strings.Contains(strings.ToLower(result.Text), "go forward 10 meters") {
		t.Fatalf("unexpected transcript %q, %v", result.Text, err)
	}
	empty, err := worker.Transcribe(t.Context(), silenceWAV(16000))
	if err != nil || empty.Text != "" {
		t.Fatalf("silence got %q, %v", empty.Text, err)
	}
	// The opt-in fixture is a 16 kHz mono PCM file with a canonical WAV header.
	if len(recording) < 44 || string(recording[36:40]) != "data" || binary.LittleEndian.Uint32(recording[24:28]) != 16000 {
		t.Fatal("expected the canonical goforward PCM WAV fixture")
	}
	long := make([]byte, 44+39*16000*2)
	copy(long, recording[:44])
	copy(long[44+16000*2:], recording[44:])
	copy(long[44+33*16000*2:], recording[44:])
	binary.LittleEndian.PutUint32(long[4:], uint32(len(long)-8))
	binary.LittleEndian.PutUint32(long[40:], uint32(len(long)-44))
	result, err = worker.Transcribe(t.Context(), long)
	if err != nil || strings.Count(strings.ToLower(result.Text), "go forward 10 meters") != 2 {
		t.Fatalf("expected both occurrences in a longer recording, got %q, %v", result.Text, err)
	}
	over := append(long, make([]byte, 22*16000*2)...)
	binary.LittleEndian.PutUint32(over[4:], uint32(len(over)-8))
	binary.LittleEndian.PutUint32(over[40:], uint32(len(over)-44))
	if _, err := worker.Transcribe(t.Context(), over); !errors.Is(err, ErrInvalidRequest) || !strings.Contains(err.Error(), "60 seconds") {
		t.Fatalf("expected audio limit error, got %v", err)
	}
}
