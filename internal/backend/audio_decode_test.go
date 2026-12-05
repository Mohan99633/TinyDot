package backend

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAudioFormatDetection(t *testing.T) {
	for _, tt := range []struct {
		audio []byte
		want  string
	}{
		{silenceWAV(16000), "wav"},
		{[]byte("ID3\x04"), "mp3"},
		{[]byte{0xff, 0xfb, 0x90, 0x64}, "mp3"},
		{[]byte{0xff, 0xf9, 0x90, 0x64}, ""},
		{[]byte("fLaC"), "flac"},
		{[]byte("OggS"), "ogg"},
		{[]byte("#EXTM3U\nhttps://example.invalid/a"), ""},
		{[]byte("RIFF"), ""},
	} {
		if got := inputAudioFormat(tt.audio); got != tt.want {
			t.Errorf("header %q: got %q want %q", tt.audio[:min(12, len(tt.audio))], got, tt.want)
		}
	}
}

func TestCompressedAudioRequiresExplicitDecoder(t *testing.T) {
	python, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	worker := NewPocketSphinx(python, "")
	if worker.CompressedAudioAvailable() {
		t.Fatal("unexpected implicit decoder")
	}
	if _, err := worker.Transcribe(t.Context(), []byte("fLaCfixture")); !errors.Is(err, ErrAudioDecoderUnavailable) {
		t.Fatalf("expected decoder unavailable, got %v", err)
	}
}

func TestRealCompressedTranscription(t *testing.T) {
	python, wav, ffmpeg := os.Getenv("TINYDOT_TEST_STT_PYTHON"), os.Getenv("TINYDOT_TEST_STT_WAV"), os.Getenv("TINYDOT_TEST_FFMPEG")
	if python == "" || wav == "" || ffmpeg == "" {
		t.Skip("set TINYDOT_TEST_STT_PYTHON, TINYDOT_TEST_STT_WAV, and TINYDOT_TEST_FFMPEG for compressed speech tests")
	}
	worker := NewPocketSphinx(python, ffmpeg)
	dir := t.TempDir()
	encode := func(t *testing.T, path string, args ...string) []byte {
		t.Helper()
		fullArgs := append([]string{"-hide_banner", "-loglevel", "error", "-nostdin"}, args...)
		fullArgs = append(fullArgs, path)
		if output, err := exec.CommandContext(t.Context(), ffmpeg, fullArgs...).CombinedOutput(); err != nil {
			t.Fatalf("encode audio: %v: %s", err, output)
		}
		audio, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return audio
	}
	for _, tt := range []struct{ extension, codec string }{
		{"mp3", "libmp3lame"}, {"flac", "flac"}, {"opus", "libopus"}, {"ogg", "libvorbis"},
	} {
		t.Run(tt.extension, func(t *testing.T) {
			audio := encode(t, filepath.Join(dir, "fixture."+tt.extension), "-i", wav, "-c:a", tt.codec)
			result, err := worker.Transcribe(t.Context(), audio)
			if err != nil || result.Text != "go forward ten meters" {
				t.Fatalf("got %q, %v", result.Text, err)
			}
		})
	}
	over := encode(t, filepath.Join(dir, "over.flac"), "-f", "lavfi", "-i", "anullsrc=r=16000:cl=mono", "-t", "60.2")
	if _, err := worker.Transcribe(t.Context(), over); !errors.Is(err, ErrInvalidRequest) || !strings.Contains(err.Error(), "60 seconds") {
		t.Fatalf("expected duration error, got %v", err)
	}
	if _, err := worker.Transcribe(t.Context(), []byte("fLaCmalformed audio")); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected invalid compressed audio, got %v", err)
	}
}
