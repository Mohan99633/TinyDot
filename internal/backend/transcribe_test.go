package backend

import (
	"encoding/binary"
	"errors"
	"os"
	"testing"
)

func TestTranscriptionValidatesWAVHeader(t *testing.T) {
	worker := NewPocketSphinx("", "")
	if _, err := worker.Transcribe(t.Context(), []byte("not audio")); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected invalid audio, got %v", err)
	}
	if _, err := worker.Transcribe(t.Context(), silenceWAV(16000)); !errors.Is(err, ErrTranscriberUnavailable) {
		t.Fatalf("expected unavailable worker, got %v", err)
	}
}

func TestRealTranscription(t *testing.T) {
	python, path := os.Getenv("TINYDOT_TEST_STT_PYTHON"), os.Getenv("TINYDOT_TEST_STT_WAV")
	if python == "" || path == "" {
		t.Skip("set TINYDOT_TEST_STT_PYTHON and TINYDOT_TEST_STT_WAV to test the goforward fixture")
	}
	audio, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	worker := NewPocketSphinx(python, "")
	result, err := worker.Transcribe(t.Context(), audio)
	if err != nil || result.Text != "go forward ten meters" {
		t.Fatalf("got %q, %v", result.Text, err)
	}
	result, err = worker.Transcribe(t.Context(), silenceWAV(22050))
	if err != nil || result.Text != "" {
		t.Fatalf("silence got %q, %v", result.Text, err)
	}
	invalid := silenceWAV(16000)
	invalid[4] = 0
	if _, err := worker.Transcribe(t.Context(), invalid); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected invalid RIFF length, got %v", err)
	}
}

func silenceWAV(rate uint32) []byte {
	audio := make([]byte, 44+2*rate)
	copy(audio, "RIFF")
	binary.LittleEndian.PutUint32(audio[4:], uint32(len(audio)-8))
	copy(audio[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(audio[16:], 16)
	binary.LittleEndian.PutUint16(audio[20:], 1)
	binary.LittleEndian.PutUint16(audio[22:], 1)
	binary.LittleEndian.PutUint32(audio[24:], rate)
	binary.LittleEndian.PutUint32(audio[28:], 2*rate)
	binary.LittleEndian.PutUint16(audio[32:], 2)
	binary.LittleEndian.PutUint16(audio[34:], 16)
	copy(audio[36:], "data")
	binary.LittleEndian.PutUint32(audio[40:], 2*rate)
	return audio
}
