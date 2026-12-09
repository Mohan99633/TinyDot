package backend

import (
	"strings"
	"testing"
)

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
