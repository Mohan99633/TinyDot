package backend

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrEmbeddingUnavailable = errors.New("llama-embedding is unavailable; set TINYDOT_LLAMA_EMBEDDING to a trusted CPU build")

type EmbeddingRequest struct {
	Artifact string
	Inputs   []string
}

func (r EmbeddingRequest) Validate() error {
	if len(r.Inputs) < 1 || len(r.Inputs) > 16 {
		return fmt.Errorf("%w: expected 1–16 embedding inputs", ErrInvalidRequest)
	}
	for _, input := range r.Inputs {
		if len(input) > 2048 || strings.TrimSpace(input) == "" || !utf8.ValidString(input) || strings.ContainsRune(input, 0) {
			return fmt.Errorf("%w: each embedding input must contain 1–2048 bytes of nonempty UTF-8 text without NUL", ErrInvalidRequest)
		}
	}
	return nil
}

type EmbeddingWorker interface {
	Embed(context.Context, EmbeddingRequest) ([][]float64, error)
}

type LlamaEmbedding struct{ executable string }

func NewLlamaEmbedding(executable string) *LlamaEmbedding {
	return &LlamaEmbedding{executable: resolveWorkerExecutable(executable)}
}

func (w *LlamaEmbedding) Available() bool { return w.executable != "" }

func (w *LlamaEmbedding) Embed(ctx context.Context, request EmbeddingRequest) ([][]float64, error) {
	if err := request.Validate(); err != nil {
		return nil, err
	}
	if !w.Available() {
		return nil, ErrEmbeddingUnavailable
	}
	// Keep BERT embeddings on the unfused attention path. The CPU worker's
	// automatic attention selection has returned malformed BGE vectors on macOS.
	output, err := w.encode(ctx, request.Artifact, request.Inputs, "--flash-attn", "off", "--pooling", "cls", "--embd-normalize", "2", "--embd-output-format", "array")
	if err != nil {
		return nil, err
	}
	return decodeEmbeddings(output, len(request.Inputs))
}

func encoderSeparator(inputs []string) string {
	separator := "<" + rand.Text() + ">"
	for slices.ContainsFunc(inputs, func(input string) bool { return strings.Contains(input, separator) }) {
		separator = "<" + rand.Text() + ">"
	}
	return separator
}

func (w *LlamaEmbedding) encode(ctx context.Context, artifact string, inputs []string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, textExecutionTimeout)
	defer cancel()
	dir, err := os.MkdirTemp("", "tinydot-embedding-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	separator := encoderSeparator(inputs)
	input := filepath.Join(dir, "inputs.txt")
	if err := os.WriteFile(input, []byte(strings.Join(inputs, separator)), 0600); err != nil {
		return nil, err
	}
	common := []string{"-m", artifact, "--binary-file", input,
		"-c", "512", "-b", "512", "-ub", "512", "-t", strconv.Itoa(min(4, runtime.GOMAXPROCS(0))), "-ngl", "0",
		"--embd-separator", separator, "--no-escape", "--no-repack", "--offline", "--no-warmup"}
	cmd := exec.CommandContext(ctx, w.executable, append(common, args...)...)
	cmd.Dir = dir
	cmd.Env = llamaWorkerEnv(dir)
	cmd.WaitDelay = 2 * time.Second
	output := &boundedOutput{limit: 1 << 20}
	cmd.Stdout, cmd.Stderr = output, io.Discard
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("llama.cpp encoder failed: %w", err)
	}
	return output.Bytes(), nil
}

func decodeEmbeddings(data []byte, count int) ([][]float64, error) {
	var rows [][]*float64
	if err := json.Unmarshal(data, &rows); err != nil {
		// Report the parser location without exposing any worker stdout.
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			return nil, fmt.Errorf("llama.cpp embedding output is invalid JSON at byte %d (%d bytes total)", syntax.Offset, len(data))
		}
		return nil, errors.New("llama.cpp embedding output is not a JSON array of numeric vectors")
	}
	if len(rows) != count || count == 0 {
		return nil, fmt.Errorf("llama.cpp returned %d embeddings for %d inputs", len(rows), count)
	}
	dimensions := len(rows[0])
	if dimensions < 1 || dimensions > 4096 {
		return nil, fmt.Errorf("llama.cpp returned an unsupported embedding width of %d", dimensions)
	}
	vectors := make([][]float64, count)
	for i, row := range rows {
		if len(row) != dimensions {
			return nil, fmt.Errorf("llama.cpp embedding at index %d has inconsistent width", i)
		}
		vector := make([]float64, dimensions)
		var norm float64
		for j, component := range row {
			if component == nil {
				return nil, fmt.Errorf("llama.cpp embedding at index %d has a null component", i)
			}
			vector[j] = *component
			norm += *component * *component
		}
		if math.Abs(norm-1) > 1e-3 {
			return nil, fmt.Errorf("llama.cpp embedding at index %d is not L2 normalized", i)
		}
		vectors[i] = vector
	}
	return vectors, nil
}
