package backend

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const MaxVisionImageBytes = 4 << 20

var ErrVisionUnavailable = fmt.Errorf("%w: set TINYDOT_LLAMA_MTMD to a trusted CPU llama-mtmd-cli build", ErrUnavailable)

type VisionRequest struct {
	Artifact  string
	Projector string
	Image     []byte
	Prompt    string
	MaxTokens int
}

func (r VisionRequest) Validate() error {
	if len(r.Image) == 0 || len(r.Image) > MaxVisionImageBytes {
		return fmt.Errorf("%w: expected one PNG or JPEG image up to 4 MiB", ErrInvalidRequest)
	}
	if len(r.Prompt) > 1024 || strings.TrimSpace(r.Prompt) == "" || !utf8.ValidString(r.Prompt) || strings.ContainsRune(r.Prompt, 0) {
		return fmt.Errorf("%w: prompt must be nonempty UTF-8 text up to 1024 bytes without NUL", ErrInvalidRequest)
	}
	for _, marker := range []string{"<__media__>", "<image>", "<fake_token_around_image>", "<end_of_utterance>", "<s>", "</s>"} {
		if strings.Contains(r.Prompt, marker) {
			return fmt.Errorf("%w: prompt contains a reserved vision template token", ErrInvalidRequest)
		}
	}
	if r.MaxTokens < 1 || r.MaxTokens > 128 {
		return fmt.Errorf("%w: maxTokens must be between 1 and 128", ErrInvalidRequest)
	}
	return validateImage(r.Image, "", 1024)
}

type VisionWorker interface {
	Describe(context.Context, VisionRequest) (string, error)
}

type LlamaVision struct{ executable string }

func NewLlamaVision(executable string) *LlamaVision {
	return &LlamaVision{executable: resolveWorkerExecutable(executable)}
}

func (v *LlamaVision) Available() bool { return v.executable != "" }

func (v *LlamaVision) Describe(ctx context.Context, request VisionRequest) (string, error) {
	if !v.Available() {
		return "", ErrVisionUnavailable
	}
	if err := request.Validate(); err != nil {
		return "", err
	}
	artifact, err := filepath.Abs(request.Artifact)
	if err != nil {
		return "", err
	}
	projector, err := filepath.Abs(request.Projector)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, textExecutionTimeout)
	defer cancel()
	dir, err := os.MkdirTemp("", "tinydot-vision-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	for name, data := range map[string][]byte{"image": request.Image, "prompt": []byte(request.Prompt)} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			return "", err
		}
	}
	cmd := exec.CommandContext(ctx, v.executable, "-m", artifact, "--mmproj", projector,
		"--image", "image", "--file", "prompt", "-n", strconv.Itoa(request.MaxTokens),
		"-c", "4096", "-t", strconv.Itoa(min(4, runtime.GOMAXPROCS(0))), "-ngl", "0",
		"--no-mmproj-offload", "--no-escape", "--no-repack", "--offline", "--no-warmup", "--temp", "0")
	cmd.Dir = dir
	cmd.Env = llamaWorkerEnv(dir)
	cmd.WaitDelay = 2 * time.Second
	stdout := &boundedOutput{limit: 64 << 10}
	cmd.Stdout, cmd.Stderr = stdout, io.Discard
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("llama.cpp vision worker failed: %w", err)
	}
	if !utf8.Valid(stdout.Bytes()) {
		return "", errors.New("vision worker returned invalid UTF-8")
	}
	text := strings.TrimSpace(stdout.String())
	if text == "" {
		return "", errEmptyCompletion
	}
	return text, nil
}
