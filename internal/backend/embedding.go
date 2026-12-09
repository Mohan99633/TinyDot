package backend

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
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
var errMalformedEmbedding = errors.New("llama.cpp embedding output is invalid JSON")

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
	ctx, cancel := context.WithTimeout(ctx, textExecutionTimeout)
	defer cancel()
	return embedWithRecovery(ctx, request.Inputs, runtime.GOOS == "darwin", func(ctx context.Context, inputs []string) ([]byte, error) {
		return w.encode(ctx, request.Artifact, inputs, "--pooling", "cls", "--embd-normalize", "2", "--embd-output-format", "array")
	})
}

func embedWithRecovery(ctx context.Context, inputs []string, recoverMalformed bool, encode func(context.Context, []string) ([]byte, error)) ([][]float64, error) {
	attempts := 1
	if recoverMalformed && len(inputs) == 1 {
		attempts = 3
	}
	vectors, err := embedWithRetry(ctx, len(inputs), attempts, func(ctx context.Context) ([]byte, error) {
		return encode(ctx, inputs)
	})
	if !recoverMalformed || len(inputs) == 1 || !errors.Is(err, errMalformedEmbedding) {
		return vectors, err
	}
	// The pinned macOS worker can return truncated batch output. Keep the
	// normal fast path and isolate the inputs if the original batch fails.
	vectors = make([][]float64, len(inputs))
	for i, input := range inputs {
		rows, err := embedWithRetry(ctx, 1, 3, func(ctx context.Context) ([]byte, error) {
			return encode(ctx, []string{input})
		})
		if err != nil {
			return nil, err
		}
		vectors[i] = rows[0]
	}
	slog.Info("recovered malformed embedding batch with individual inputs", "inputs", len(inputs))
	return vectors, nil
}

func embedWithRetry(ctx context.Context, count, attempts int, encode func(context.Context) ([]byte, error)) ([][]float64, error) {
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		output, err := encode(ctx)
		if err != nil {
			return nil, err
		}
		vectors, err := decodeEmbeddings(output, count)
		if err == nil && attempt > 1 {
			slog.Info("recovered malformed embedding output", "attempts", attempt)
		}
		if !errors.Is(err, errMalformedEmbedding) || attempt >= attempts {
			return vectors, err
		}
	}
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
			return nil, fmt.Errorf("%w at byte %d (%d bytes total)", errMalformedEmbedding, syntax.Offset, len(data))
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
