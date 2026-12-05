package backend

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSpeechRequestValidation(t *testing.T) {
	speaker := NewESpeak(filepath.Join(t.TempDir(), "missing"), "")
	for _, request := range []SpeechRequest{
		{Text: " "},
		{Text: strings.Repeat("é", MaxSpeechBytes/2+1)},
		{Text: "hello", Voice: "--help"},
		{Text: "hello\x00world"},
		{Text: "hello", Format: "ogg"},
	} {
		if _, err := speaker.Synthesize(t.Context(), request); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("expected invalid request, got %v", err)
		}
	}
	if _, err := speaker.Synthesize(t.Context(), SpeechRequest{Text: "hello"}); !errors.Is(err, ErrSpeechUnavailable) {
		t.Fatalf("expected unavailable worker, got %v", err)
	}
}

func TestRealSpeech(t *testing.T) {
	path := os.Getenv("TINYDOT_TEST_ESPEAK")
	if path == "" {
		t.Skip("set TINYDOT_TEST_ESPEAK to test local audio synthesis")
	}
	for _, voice := range []string{"en-us", "en-gb"} {
		audio, err := NewESpeak(path, "").Synthesize(t.Context(), SpeechRequest{Text: "TinyDot speaks locally.", Voice: voice})
		if err != nil {
			t.Fatalf("%s: %v", voice, err)
		}
		if len(audio) <= 44 || binary.LittleEndian.Uint32(audio[4:8]) != uint32(len(audio)-8) {
			t.Fatalf("%s: expected a finalized nonempty WAV", voice)
		}
	}
}

func TestCompressedSpeechRequiresExplicitEncoder(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	speaker := NewESpeak(executable, "")
	if speaker.CompressedSpeechAvailable() {
		t.Fatal("unexpected implicit encoder")
	}
	_, err = speaker.Synthesize(t.Context(), SpeechRequest{Text: "hello", Format: SpeechMP3})
	if !errors.Is(err, ErrSpeechEncoderUnavailable) {
		t.Fatalf("expected unavailable encoder, got %v", err)
	}
}

func TestRealCompressedSpeech(t *testing.T) {
	synth, ffmpeg := os.Getenv("TINYDOT_TEST_ESPEAK"), os.Getenv("TINYDOT_TEST_FFMPEG")
	if synth == "" || ffmpeg == "" {
		t.Skip("set TINYDOT_TEST_ESPEAK and TINYDOT_TEST_FFMPEG for compressed synthesis")
	}
	speaker := NewESpeak(synth, ffmpeg)
	for _, format := range []SpeechFormat{SpeechMP3, SpeechFLAC} {
		t.Run(string(format), func(t *testing.T) {
			encoded, err := speaker.Synthesize(t.Context(), SpeechRequest{Text: "Verify local compressed speech.", Format: format})
			if err != nil {
				t.Fatal(err)
			}
			pcm, err := decodeCompressedAudio(t.Context(), ffmpeg, t.TempDir(), string(format), encoded)
			if err != nil || len(pcm) < 32000 {
				t.Fatalf("expected at least one second of PCM, got %d bytes and %v", len(pcm), err)
			}
		})
	}
}
