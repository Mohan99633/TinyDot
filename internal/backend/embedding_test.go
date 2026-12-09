package backend

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestMalformedEmbeddingBatchRecoversInOrder(t *testing.T) {
	inputs := []string{"first", "second"}
	var calls []string
	encode := func(_ context.Context, batch []string) ([]byte, error) {
		calls = append(calls, strings.Join(batch, ","))
		switch {
		case len(batch) > 1:
			return []byte(`[[1,0],[0`), nil
		case batch[0] == "first":
			return []byte(`[[1,0]]`), nil
		default:
			return []byte(`[[0,1]]`), nil
		}
	}
	vectors, err := embedWithRecovery(t.Context(), inputs, true, encode)
	if err != nil || !slices.Equal(calls, []string{"first,second", "first", "second"}) || len(vectors) != 2 ||
		!slices.Equal(vectors[0], []float64{1, 0}) || !slices.Equal(vectors[1], []float64{0, 1}) {
		t.Fatalf("calls = %v, vectors = %v, error = %v", calls, vectors, err)
	}
}

func TestEmbeddingRetriesMalformedOutputWithinBudget(t *testing.T) {
	for _, test := range []struct {
		name, output string
		failures     int
		cancel       bool
		calls        int
		wantError    error
	}{
		{"recovers after two malformed outputs", `[[1,0]]`, 2, false, 3, nil},
		{"exhausts attempts", `[[1,0`, 3, false, 3, errMalformedEmbedding},
		{"stops on cancellation", `[[1,0`, 3, true, 1, context.Canceled},
		{"rejects incorrect normalized shape without retry", `[[0,0]]`, 0, false, 1, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			vectors, err := embedWithRetry(ctx, 1, 3, func(context.Context) ([]byte, error) {
				calls++
				if test.cancel {
					cancel()
				}
				if calls <= test.failures {
					return []byte(`[[1,0`), nil
				}
				return []byte(test.output), nil
			})
			if test.output == `[[0,0]]` {
				if err == nil || !strings.Contains(err.Error(), "not L2 normalized") {
					t.Fatalf("expected normalization error, got %v", err)
				}
			} else if !errors.Is(err, test.wantError) {
				t.Fatalf("error = %v, want %v", err, test.wantError)
			}
			if calls != test.calls || (err != nil && vectors != nil) {
				t.Fatalf("calls = %d, vectors = %v, error = %v", calls, vectors, err)
			}
		})
	}
}

func TestEmbeddingDecodeErrorOmitsWorkerOutput(t *testing.T) {
	_, err := decodeEmbeddings([]byte(`[[1,-nan,0]] worker-private-value`), 1)
	if err == nil || !strings.Contains(err.Error(), "invalid JSON at byte") || strings.Contains(err.Error(), "worker-private-value") {
		t.Fatalf("unexpected decoder error: %v", err)
	}
}

func TestDecodeEmbeddings(t *testing.T) {
	for _, test := range []struct {
		name, data string
		valid      bool
	}{
		{"ordered normalized vectors", `[[1,0],[0,-1]]`, true},
		{"wrong item count", `[[1,0]]`, false},
		{"inconsistent width", `[[1,0],[1]]`, false},
		{"null component", `[[1,null],[0,1]]`, false},
		{"missing norm", `[[0,0],[0,1]]`, false},
		{"overflow", `[[1e900,0],[0,1]]`, false},
		{"trailing data", `[[1,0],[0,1]]{}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			vectors, err := decodeEmbeddings([]byte(test.data), 2)
			if test.valid != (err == nil) {
				t.Fatalf("vectors = %v, error = %v", vectors, err)
			}
			if test.valid && (vectors[0][0] != 1 || vectors[1][1] != -1) {
				t.Fatalf("unexpected vector order: %v", vectors)
			}
		})
	}
}
