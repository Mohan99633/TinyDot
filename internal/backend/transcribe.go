package backend

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const MaxTranscriptionBytes = 12 << 20

const (
	PocketSphinxModel  = "pocketsphinx"
	WhisperTinyENModel = "whisper-tiny-en"
)

var ErrWhisperUnavailable = errors.New("Whisper tiny.en is unavailable; configure TINYDOT_WHISPER_PYTHON and TINYDOT_WHISPER_MODEL_DIR")

var ErrTranscriberUnavailable = errors.New("PocketSphinx is unavailable; set TINYDOT_STT_PYTHON to its Python environment")

//go:embed transcribe.py
var transcriptionDriver string

type Transcript struct {
	Text string `json:"text"`
}

type TranscriptionWorker interface {
	Transcribe(context.Context, []byte) (Transcript, error)
}

type TranscriptionModels struct {
	PocketSphinx TranscriptionWorker
	Whisper      TranscriptionWorker
}

func (m TranscriptionModels) Worker(model string) (TranscriptionWorker, error) {
	switch model {
	case "", PocketSphinxModel:
		if m.PocketSphinx != nil {
			return m.PocketSphinx, nil
		}
		return nil, ErrTranscriberUnavailable
	case WhisperTinyENModel:
		if m.Whisper != nil {
			return m.Whisper, nil
		}
		return nil, ErrWhisperUnavailable
	default:
		return nil, fmt.Errorf("%w: transcription model must be pocketsphinx or whisper-tiny-en", ErrInvalidRequest)
	}
}

type LocalTranscriber struct {
	python, ffmpeg, model, modelDir string
	slot                            chan struct{}
}

func NewPocketSphinx(python, ffmpeg string) *LocalTranscriber {
	return &LocalTranscriber{
		model: PocketSphinxModel, python: resolveAudioExecutable(python),
		ffmpeg: resolveAudioExecutable(ffmpeg), slot: make(chan struct{}, 1),
	}
}

func NewWhisperTinyEN(python, modelDir, ffmpeg string) *LocalTranscriber {
	w := &LocalTranscriber{
		model: WhisperTinyENModel, python: resolveAudioExecutable(python),
		ffmpeg: resolveAudioExecutable(ffmpeg), slot: make(chan struct{}, 1),
	}
	if modelDir != "" {
		if dir, err := filepath.Abs(modelDir); err == nil {
			w.modelDir = dir
		}
	}
	return w
}

func resolveAudioExecutable(executable string) string {
	path, err := exec.LookPath(executable)
	if err == nil {
		path, err = filepath.Abs(path)
	}
	if err != nil {
		return ""
	}
	return path
}

func (p *LocalTranscriber) Available() bool {
	if p.python == "" {
		return false
	}
	if p.model == WhisperTinyENModel {
		info, err := os.Stat(p.modelDir)
		return err == nil && info.IsDir()
	}
	return true
}
func (p *LocalTranscriber) CompressedAudioAvailable() bool { return p.Available() && p.ffmpeg != "" }

func (p *LocalTranscriber) unavailable() error {
	if p.model == WhisperTinyENModel {
		return ErrWhisperUnavailable
	}
	return ErrTranscriberUnavailable
}

func verifyWhisperModel(ctx context.Context, dir string) error {
	files := [...]struct {
		name string
		size int64
		sha  string
	}{
		{"tiny.en-encoder.int8.onnx", 12937772, "0ce578b827c94a961aacb8fa14b02f096504b337e5c94be37c36238cbe3e8bc6"},
		{"tiny.en-decoder.int8.onnx", 89853865, "06c0e6ff6348d427e51839219d1c886c18cfdf411e629e33f5e1679bff9c1527"},
		{"tiny.en-tokens.txt", 835554, "306cd27f03c1a714eca7108e03d66b7dc042abe8c258b44c199a7ed9838dd930"},
	}
	for _, file := range files {
		if err := verifyPinnedFile(ctx, filepath.Join(dir, file.name), file.size, file.sha, ErrWhisperUnavailable); err != nil {
			return err
		}
	}
	return nil
}

func (p *LocalTranscriber) Transcribe(ctx context.Context, audio []byte) (Transcript, error) {
	var result Transcript
	format := inputAudioFormat(audio)
	if len(audio) > MaxTranscriptionBytes || format == "" {
		return result, fmt.Errorf("%w: expected PCM WAV, MP3, FLAC, or Ogg audio up to 12 MiB", ErrInvalidRequest)
	}
	if !p.Available() {
		return result, p.unavailable()
	}
	if format != "wav" && !p.CompressedAudioAvailable() {
		return result, ErrAudioDecoderUnavailable
	}
	select {
	case p.slot <- struct{}{}:
		defer func() { <-p.slot }()
	default:
		return result, ErrBusy
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "tinydot-stt-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(dir)
	driverFormat := "wav"
	if format != "wav" {
		audio, err = decodeCompressedAudio(ctx, p.ffmpeg, dir, format, audio)
		if err != nil {
			return result, err
		}
		driverFormat = "pcm16"
	}
	if p.model == WhisperTinyENModel {
		if err := verifyWhisperModel(ctx, p.modelDir); err != nil {
			return result, err
		}
	}
	cmd := exec.CommandContext(ctx, p.python, "-I", "-B", "-c", transcriptionDriver, driverFormat, p.model, p.modelDir)
	cmd.Dir = dir
	cmd.Env = workerEnv()
	cmd.WaitDelay = 2 * time.Second
	cmd.Stdin = bytes.NewReader(audio)
	cmd.Stderr = io.Discard
	stdout := &boundedOutput{limit: 64 << 10}
	cmd.Stdout = stdout
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			switch exit.ExitCode() {
			case 2:
				return result, fmt.Errorf("%w: expected up to 60 seconds of 16-bit PCM WAV at 8–48 kHz, mono or stereo", ErrInvalidRequest)
			case 3:
				return result, p.unavailable()
			}
		}
		return result, fmt.Errorf("%s transcription failed: %w", p.model, err)
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		return result, errors.New("transcription worker returned invalid JSON")
	}
	return result, nil
}
