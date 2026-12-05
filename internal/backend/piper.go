package backend

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	amyModelSHA   = "8275b02c37c4ce6483b26a91704807e6de0c3f0bf8068e5d3b3598ab0da4253e"
	amyTokensSHA  = "42d1a69ed2b91a51928a711aa228ed9f3dc021c6d359a3e9c4f37eb1d20f80bd"
	amyModelBytes = 63104657
	amyTokenBytes = 763
)

var ErrPiperUnavailable = errors.New("Piper Amy is unavailable; configure TINYDOT_PIPER_PYTHON and TINYDOT_PIPER_MODEL_DIR")

//go:embed piper.py
var piperDriver string

type Piper struct {
	python, modelDir, ffmpeg string
	slot                     chan struct{}
}

func NewPiper(python, modelDir, ffmpeg string) *Piper {
	p := &Piper{python: resolveAudioExecutable(python), ffmpeg: resolveAudioExecutable(ffmpeg), slot: make(chan struct{}, 1)}
	if modelDir != "" {
		if path, err := filepath.Abs(modelDir); err == nil {
			p.modelDir = path
		}
	}
	return p
}

func (p *Piper) Available() bool {
	if p.python == "" || p.modelDir == "" {
		return false
	}
	if info, err := os.Stat(filepath.Join(p.modelDir, "espeak-ng-data")); err != nil || !info.IsDir() {
		return false
	}
	return true
}

func (p *Piper) CompressedSpeechAvailable() bool { return p.Available() && p.ffmpeg != "" }

func (p *Piper) Synthesize(ctx context.Context, request SpeechRequest) ([]byte, error) {
	if err := validateSpeechInput(request); err != nil {
		return nil, err
	}
	if request.Voice != "" && request.Voice != "amy" {
		return nil, fmt.Errorf("%w: Piper Amy voice must be amy", ErrInvalidRequest)
	}
	if !p.Available() {
		return nil, ErrPiperUnavailable
	}
	if needsSpeechEncoder(request.Format) && !p.CompressedSpeechAvailable() {
		return nil, ErrSpeechEncoderUnavailable
	}
	select {
	case p.slot <- struct{}{}:
		defer func() { <-p.slot }()
	default:
		return nil, ErrBusy
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := verifyPinnedFile(ctx, filepath.Join(p.modelDir, "en_US-amy-low.onnx"), amyModelBytes, amyModelSHA, ErrPiperUnavailable); err != nil {
		return nil, err
	}
	if err := verifyPinnedFile(ctx, filepath.Join(p.modelDir, "tokens.txt"), amyTokenBytes, amyTokensSHA, ErrPiperUnavailable); err != nil {
		return nil, err
	}
	temp, err := os.MkdirTemp("", "tinydot-piper-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(temp)
	output := filepath.Join(temp, "speech.wav")
	cmd := exec.CommandContext(ctx, p.python, "-I", "-B", "-c", piperDriver, p.modelDir, output)
	cmd.Dir = temp
	cmd.Env = workerEnv()
	cmd.Stdin = strings.NewReader(request.Text)
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 3 {
			return nil, ErrPiperUnavailable
		}
		return nil, fmt.Errorf("Piper Amy synthesis failed: %w", err)
	}
	return finishSpeech(ctx, output, p.ffmpeg, temp, request.Format)
}
