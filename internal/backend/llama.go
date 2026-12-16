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
	"unicode"
	"unicode/utf8"
)

const ProtocolVersion = 1

const LlamaContextTokens = 2048

const (
	endOfTextMarker      = " [end of text]"
	textExecutionTimeout = 2 * time.Minute
)

var (
	ErrBusy            = errors.New("the CPU worker is busy; retry after the current request")
	ErrUnavailable     = errors.New("llama-completion is unavailable; configure a trusted CPU build")
	ErrInvalidRequest  = errors.New("invalid generation request")
	errEmptyCompletion = errors.New("llama.cpp exited without generated text")
)

// TextWorker is the first modality of TinyDot's versioned worker contract.
type TextWorker interface {
	Generate(context.Context, TextRequest) (TextResult, error)
}

type TextResult struct {
	Text         string
	FinishReason string
}

type TextRequest struct {
	Artifact  string
	Prompt    string
	MaxTokens int
	// OnDelta receives provisional text. Generate returns the final normalized result.
	OnDelta func(string)
	// StopSequences are trusted delimiters supplied by the selected chat template.
	StopSequences []string
	// Grammar is an optional output constraint assembled by the runtime.
	Grammar string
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
	return &Llama{executable: resolveWorkerExecutable(executable), slot: make(chan struct{}, 1), threads: min(4, runtime.GOMAXPROCS(0))}
}

func resolveWorkerExecutable(executable string) string {
	path, err := exec.LookPath(executable)
	if err == nil {
		path, err = filepath.Abs(path)
	}
	if err != nil {
		path = ""
	}
	return path
}

func (l *Llama) Available() bool { return l.executable != "" }

func (request TextRequest) Validate() error {
	if strings.TrimSpace(request.Prompt) == "" || !utf8.ValidString(request.Prompt) || len(request.Prompt) > 8192 || request.MaxTokens < 1 || request.MaxTokens > 512 {
		return fmt.Errorf("%w: prompt must contain up to 8192 bytes of text and maxTokens must be between 1 and 512", ErrInvalidRequest)
	}
	return nil
}

func (l *Llama) Generate(ctx context.Context, request TextRequest) (TextResult, error) {
	if err := request.Validate(); err != nil {
		return TextResult{}, err
	}
	if !l.Available() {
		return TextResult{}, ErrUnavailable
	}
	select {
	case l.slot <- struct{}{}:
		defer func() { <-l.slot }()
	default:
		return TextResult{}, ErrBusy
	}
	ctx, cancel := context.WithTimeout(ctx, textExecutionTimeout)
	defer cancel()
	temp, err := os.MkdirTemp("", "tinydot-worker-")
	if err != nil {
		return TextResult{}, err
	}
	defer os.RemoveAll(temp)
	prompt := filepath.Join(temp, "prompt.txt")
	if err := os.WriteFile(prompt, []byte(request.Prompt), 0600); err != nil {
		return TextResult{}, err
	}
	args := []string{"-m", request.Artifact, "-f", prompt,
		"-n", strconv.Itoa(request.MaxTokens), "-c", strconv.Itoa(LlamaContextTokens), "-t", strconv.Itoa(l.threads), "-ngl", "0",
		"-ctk", "f16", "-ctv", "f16",
		"--offline", "--no-conversation", "--no-display-prompt", "--simple-io", "--no-warmup"}
	if len(request.StopSequences) != 0 {
		args = append(args, "--special")
	}
	for _, stop := range request.StopSequences {
		args = append(args, "--reverse-prompt", stop)
	}
	if request.Grammar != "" {
		args = append(args, "--grammar", request.Grammar)
	}
	cmd := exec.CommandContext(ctx, l.executable, args...)
	cmd.Dir = temp
	cmd.WaitDelay = 2 * time.Second
	cmd.Env = llamaWorkerEnv(temp)
	stdout := &boundedOutput{limit: 64 << 10}
	cmd.Stdout = stdout
	if request.OnDelta != nil {
		cmd.Stdout = &completionOutput{output: stdout, emit: request.OnDelta, stops: request.StopSequences}
	}
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return TextResult{}, ctx.Err()
		}
		return TextResult{}, fmt.Errorf("llama.cpp generation failed: %w", err)
	}
	return finishLlamaText(stdout.Bytes(), request.StopSequences, "length")
}

func finishLlamaText(raw []byte, stops []string, reason string) (TextResult, error) {
	raw, stopped := cutAtStop(raw, stops)
	output := strings.TrimSpace(strings.ToValidUTF8(string(raw), "�"))
	if stopped || strings.HasSuffix(output, endOfTextMarker) {
		reason = "stop"
	}
	output = strings.TrimSpace(strings.TrimSuffix(output, endOfTextMarker))
	if output == "[end of text]" {
		output = ""
	}
	if output == "" {
		return TextResult{}, errEmptyCompletion
	}
	return TextResult{Text: output, FinishReason: reason}, nil
}

func llamaWorkerEnv(dir string) []string {
	// llama.cpp resolves its cache even when reading a local model offline.
	return append(workerEnv(), "LLAMA_CACHE="+dir)
}

func workerEnv() []string {
	result := make([]string, 0, 5)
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

// completionOutput delays a short tail to keep llama-completion's terminal
// marker and incomplete UTF-8 characters out of the provisional text.
type completionOutput struct {
	output  *boundedOutput
	emit    func(string)
	sent    int
	started bool
	stops   []string
}

func (w *completionOutput) Write(p []byte) (int, error) {
	n, err := w.output.Write(p)
	if err != nil {
		return n, err
	}
	raw, stopped := cutAtStop(w.output.Bytes(), w.stops)
	raw = bytes.TrimRightFunc(raw, unicode.IsSpace)
	end := len(raw)
	if !stopped {
		tail := len(endOfTextMarker)
		for _, stop := range w.stops {
			tail = max(tail, len(stop))
		}
		end -= tail
	}
	for end > w.sent && end < len(raw) && !utf8.RuneStart(raw[end]) {
		end--
	}
	if end <= w.sent {
		return n, nil
	}
	// Defer whitespace until more text makes it internal. If the worker emits
	// malformed UTF-8, let the final response normalize the remaining bytes.
	end = len(bytes.TrimRightFunc(raw[:end], unicode.IsSpace))
	if end <= w.sent || !utf8.Valid(raw[w.sent:end]) {
		return n, nil
	}
	text := string(raw[w.sent:end])
	w.sent = end
	if !w.started {
		text = strings.TrimLeftFunc(text, unicode.IsSpace)
	}
	if text != "" {
		w.started = true
		w.emit(text)
	}
	return n, nil
}

func cutAtStop(raw []byte, stops []string) ([]byte, bool) {
	end := len(raw)
	for _, stop := range stops {
		if index := bytes.Index(raw, []byte(stop)); index >= 0 && index < end {
			end = index
		}
	}
	return raw[:end], end != len(raw)
}
