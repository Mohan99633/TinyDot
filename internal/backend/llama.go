package backend

import (
	"bytes"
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

const ProtocolVersion = 1

var (
	ErrBusy           = errors.New("the CPU worker is busy; retry after the current request")
	ErrUnavailable    = errors.New("llama-completion is unavailable; configure a trusted CPU build")
	ErrInvalidRequest = errors.New("invalid generation request")
)

// TextWorker is the first modality of TinyDot's versioned worker contract.
type TextWorker interface {
	Generate(context.Context, TextRequest) (string, error)
}

type TextRequest struct {
	Artifact  string
	Prompt    string
	MaxTokens int
}

type Llama struct {
	executable string
	slot       chan struct{}
	threads    int
}

func NewLlama(executable string) *Llama {
	if executable == "" {
		executable = "llama-completion"
	}
	path, err := exec.LookPath(executable)
	if err == nil {
		path, err = filepath.Abs(path)
	}
	if err != nil {
		path = ""
	}
	return &Llama{executable: path, slot: make(chan struct{}, 1), threads: min(4, runtime.GOMAXPROCS(0))}
}

func (l *Llama) Available() bool { return l.executable != "" }

func (l *Llama) Generate(ctx context.Context, request TextRequest) (string, error) {
	if strings.TrimSpace(request.Prompt) == "" || !utf8.ValidString(request.Prompt) || len(request.Prompt) > 8192 || request.MaxTokens < 1 || request.MaxTokens > 512 {
		return "", fmt.Errorf("%w: prompt must contain up to 8192 bytes of text and maxTokens must be between 1 and 512", ErrInvalidRequest)
	}
	if !l.Available() {
		return "", ErrUnavailable
	}
	select {
	case l.slot <- struct{}{}:
		defer func() { <-l.slot }()
	default:
		return "", ErrBusy
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	temp, err := os.MkdirTemp("", "tinydot-worker-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(temp)
	prompt := filepath.Join(temp, "prompt.txt")
	if err := os.WriteFile(prompt, []byte(request.Prompt), 0600); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, l.executable, "-m", request.Artifact, "-f", prompt,
		"-n", strconv.Itoa(request.MaxTokens), "-c", "2048", "-t", strconv.Itoa(l.threads), "-ngl", "0",
		"--offline", "--no-conversation", "--no-display-prompt", "--simple-io", "--no-warmup")
	cmd.Dir = temp
	cmd.WaitDelay = 2 * time.Second
	cmd.Env = workerEnv()
	stdout := &boundedOutput{limit: 64 << 10}
	cmd.Stdout = stdout
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("llama.cpp generation failed: %w", err)
	}
	output := strings.TrimSpace(strings.ToValidUTF8(stdout.String(), "�"))
	output = strings.TrimSpace(strings.TrimSuffix(output, " [end of text]"))
	if output == "[end of text]" {
		output = ""
	}
	if output == "" {
		return "", errors.New("llama.cpp exited without generated text")
	}
	return output, nil
}

func workerEnv() []string {
	var result []string
	for _, name := range []string{"SystemRoot", "WINDIR", "TEMP", "TMP", "TMPDIR"} {
		if value, ok := os.LookupEnv(name); ok {
			result = append(result, name+"="+value)
		}
	}
	return result
}

type boundedOutput struct {
	bytes.Buffer
	limit int
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.Len() {
		return 0, errors.New("worker stdout exceeded its limit")
	}
	return b.Buffer.Write(p)
}
