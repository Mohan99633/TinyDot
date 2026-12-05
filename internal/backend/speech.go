package backend

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const MaxSpeechBytes = 4096

const (
	ESpeakModel   = "espeak-ng"
	PiperAmyModel = "piper-amy"
)
const maxSpeechOutput = 16 << 20

var ErrSpeechUnavailable = errors.New("eSpeak NG is unavailable; install it or set TINYDOT_ESPEAK")

type SpeechRequest struct {
	Text   string       `json:"text"`
	Model  string       `json:"model,omitempty"`
	Voice  string       `json:"voice"`
	Format SpeechFormat `json:"format,omitempty"`
}

type SpeechWorker interface {
	Synthesize(context.Context, SpeechRequest) ([]byte, error)
}

// SpeechModels dispatches explicit model choices without switching engines on failure.
type SpeechModels struct {
	ESpeak SpeechWorker
	Piper  SpeechWorker
}

func (m SpeechModels) Synthesize(ctx context.Context, request SpeechRequest) ([]byte, error) {
	switch request.Model {
	case "", ESpeakModel:
		if m.ESpeak == nil {
			return nil, ErrSpeechUnavailable
		}
		return m.ESpeak.Synthesize(ctx, request)
	case PiperAmyModel:
		if m.Piper == nil {
			return nil, ErrPiperUnavailable
		}
		return m.Piper.Synthesize(ctx, request)
	default:
		return nil, fmt.Errorf("%w: speech model must be espeak-ng or piper-amy", ErrInvalidRequest)
	}
}

func validateSpeechInput(request SpeechRequest) error {
	if len(request.Text) > MaxSpeechBytes || strings.TrimSpace(request.Text) == "" || !utf8.ValidString(request.Text) || strings.ContainsRune(request.Text, 0) {
		return fmt.Errorf("%w: speech text must contain 1–4096 bytes of UTF-8 without NUL", ErrInvalidRequest)
	}
	if request.Format.MediaType() == "" {
		return fmt.Errorf("%w: speech format must be wav, mp3, or flac", ErrInvalidRequest)
	}
	return nil
}

func needsSpeechEncoder(format SpeechFormat) bool { return format != "" && format != SpeechWAV }

type ESpeak struct {
	executable string
	ffmpeg     string
	slot       chan struct{}
}

func NewESpeak(executable, ffmpeg string) *ESpeak {
	if executable == "" {
		executable = "espeak-ng"
	}
	return &ESpeak{executable: resolveAudioExecutable(executable), ffmpeg: resolveAudioExecutable(ffmpeg), slot: make(chan struct{}, 1)}
}

func (e *ESpeak) Available() bool                 { return e.executable != "" }
func (e *ESpeak) CompressedSpeechAvailable() bool { return e.Available() && e.ffmpeg != "" }

func (e *ESpeak) Synthesize(ctx context.Context, request SpeechRequest) ([]byte, error) {
	if err := validateSpeechInput(request); err != nil {
		return nil, err
	}
	voice := request.Voice
	switch voice {
	case "":
		voice = "en-us"
	case "en-us", "en-gb":
	default:
		return nil, fmt.Errorf("%w: voice must be en-us or en-gb", ErrInvalidRequest)
	}
	if !e.Available() {
		return nil, ErrSpeechUnavailable
	}
	if needsSpeechEncoder(request.Format) && !e.CompressedSpeechAvailable() {
		return nil, ErrSpeechEncoderUnavailable
	}
	select {
	case e.slot <- struct{}{}:
		defer func() { <-e.slot }()
	default:
		return nil, ErrBusy
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	temp, err := os.MkdirTemp("", "tinydot-speech-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(temp)
	output := filepath.Join(temp, "speech.wav")
	// Writing a seekable file lets eSpeak fill in the RIFF size fields.
	cmd := exec.CommandContext(ctx, e.executable, "--stdin", "-b", "1", "-v", voice, "-w", output)
	cmd.Dir = temp
	cmd.Env = workerEnv()
	cmd.Stdin = strings.NewReader(request.Text)
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("eSpeak NG synthesis failed: %w", err)
	}
	return finishSpeech(ctx, output, e.ffmpeg, temp, request.Format)
}

func finishSpeech(ctx context.Context, output, ffmpeg, dir string, format SpeechFormat) ([]byte, error) {
	body, err := readSpeechFile(output)
	if err != nil {
		return nil, err
	}
	if len(body) < 44 || !bytes.Equal(body[:4], []byte("RIFF")) ||
		!bytes.Equal(body[8:12], []byte("WAVE")) || uint64(binary.LittleEndian.Uint32(body[4:8]))+8 != uint64(len(body)) {
		return nil, errors.New("speech engine returned invalid WAV audio")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if needsSpeechEncoder(format) {
		return encodeSpeech(ctx, ffmpeg, dir, body, format)
	}
	return body, nil
}

func readSpeechFile(path string) ([]byte, error) {
	input, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer input.Close()
	audio, err := io.ReadAll(io.LimitReader(input, maxSpeechOutput+1))
	if err != nil {
		return nil, err
	}
	if len(audio) == 0 || len(audio) > maxSpeechOutput {
		return nil, errors.New("empty or oversized speech output")
	}
	return audio, nil
}
