package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mohan99633/TinyDot/internal/artifact"
	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

func variantFixture(t *testing.T, size int, embedding uint32, marker byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	write := func(value any) {
		if err := binary.Write(&buf, binary.LittleEndian, value); err != nil {
			t.Fatal(err)
		}
	}
	stringValue := func(value string) {
		write(uint64(len(value)))
		buf.WriteString(value)
	}
	buf.WriteString("GGUF")
	write(uint32(3))
	write(uint64(0))
	write(uint64(4))
	stringValue("general.architecture")
	write(uint32(8))
	stringValue("llama")
	for _, field := range []struct {
		key   string
		value uint32
	}{
		{"llama.block_count", 1}, {"llama.embedding_length", embedding}, {"llama.attention.head_count", 4},
	} {
		stringValue(field.key)
		write(uint32(4))
		write(field.value)
	}
	buf.Write(bytes.Repeat([]byte{marker}, size-buf.Len()))
	return buf.Bytes()
}

func TestSelectTextModelPreservesPinAndRanksFittingVariants(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := artifact.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	runtime := NewRuntime(store, nil, dir)
	base := manifest.Manifest{
		SchemaVersion: 1, Name: "Example model", Publisher: "Example", License: "Apache-2.0",
		Source: "https://huggingface.co/example/gguf", Revision: strings.Repeat("a", 40), VariantGroup: "text-base",
		Architecture: "llama", Task: "text-generation", Backend: "llama.cpp", ChatTemplate: manifest.ChatML,
	}
	install := func(model manifest.Manifest, id, quant string, payload []byte) manifest.Manifest {
		model.ID = id
		model.Quantization = quant
		model.Artifact = manifest.Artifact{Format: "gguf", Bytes: int64(len(payload)), SHA256: fmt.Sprintf("%x", sha256.Sum256(payload))}
		file := filepath.Join(dir, id+".gguf")
		if err := os.WriteFile(file, payload, 0600); err != nil {
			t.Fatal(err)
		}
		if err := store.Install(ctx, model, file); err != nil {
			t.Fatal(err)
		}
		return model
	}
	original := install(base, "original", "F32", variantFixture(t, 4096, 32, 1))
	mid := install(base, "mid", "F16", variantFixture(t, 2048, 32, 2))
	install(base, "mid-tie", "F16", variantFixture(t, 2048, 32, 3))
	low := install(base, "low", "Q4_0", variantFixture(t, 1024, 32, 4))
	install(base, "unknown-cache", "Q4_0", []byte("GGUF"))
	install(base, "different-cache", "Q4_0", variantFixture(t, 512, 16, 5))
	other := base
	other.Revision = strings.Repeat("b", 40)
	install(other, "different-revision", "Q4_0", variantFixture(t, 512, 32, 6))
	other = base
	other.Source = "https://huggingface.co/example/other"
	install(other, "different-repo", "Q4_0", variantFixture(t, 512, 32, 7))
	other = base
	other.VariantGroup = "different"
	install(other, "different-group", "Q4_0", variantFixture(t, 512, 32, 8))
	other = base
	other.ChatTemplate = manifest.Llama3Chat
	install(other, "different-template", "Q4_0", variantFixture(t, 512, 32, 9))
	const cacheAndReserve = textMemoryReserve + 262144
	fullBudget := uint64(cacheAndReserve + 4096)
	mediumBudget := uint64(cacheAndReserve + 2048)
	insufficientBudget := uint64(cacheAndReserve + 1023)
	for _, test := range []struct {
		name    string
		profile TextOptimization
		budget  *uint64
		want    manifest.Manifest
		fits    bool
	}{
		{"exact keeps named model", OptimizeExact, &mediumBudget, original, false},
		{"auto keeps named model when it fits", OptimizeAuto, &fullBudget, original, true},
		{"auto picks largest fitting variant with stable tie break", OptimizeAuto, &mediumBudget, mid, true},
		{"low memory picks smallest compatible variant", OptimizeLowMemory, &fullBudget, low, true},
		{"no fitting compatible variants", OptimizeAuto, &insufficientBudget, original, false},
		{"unknown available memory keeps named model", OptimizeLowMemory, nil, original, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			plan, path, err := runtime.selectTextModel(ctx, original, test.profile, test.budget)
			if err != nil {
				t.Fatal(err)
			}
			if plan.RequestedModel != original.ID || plan.Estimate.Model != test.want.ID || plan.Quantization != test.want.Quantization ||
				plan.Revision != original.Revision || plan.Reason == "" || filepath.Base(path) != test.want.Artifact.SHA256 {
				t.Fatalf("unexpected plan %+v with artifact %s", plan, path)
			}
			if test.budget == nil && plan.Estimate.Fits != nil || test.budget != nil && (plan.Estimate.Fits == nil || *plan.Estimate.Fits != test.fits) {
				t.Fatalf("unexpected fit result %+v", plan.Estimate)
			}
		})
	}

	originalPath, err := store.Blob(original.Artifact.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	pressureBudget := insufficientBudget - 512
	for _, test := range []struct {
		name     string
		profile  TextOptimization
		after    *uint64
		selected manifest.Manifest
		admitted bool
	}{
		{"exact fits after eviction", OptimizeExact, &fullBudget, original, true},
		{"auto finds a fitting variant after eviction", OptimizeAuto, &mediumBudget, mid, true},
		{"still insufficient after eviction", OptimizeAuto, &insufficientBudget, original, false},
		{"resampling failure retains known budget", OptimizeAuto, nil, original, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			worker := &admissionWorker{loaded: originalPath}
			runtime := NewRuntime(store, worker, dir)
			runtime.availableMemory = func() *uint64 {
				if worker.evictions == 0 {
					return &pressureBudget
				}
				return test.after
			}
			var plan TextPlan
			var reports int
			_, err := runtime.GenerateOptimizedText(ctx, original.ID, "hello", 8, test.profile, func(value TextPlan) {
				plan = value
				reports++
			})
			if test.admitted && err != nil || !test.admitted && !errors.Is(err, ErrMemory) {
				t.Fatalf("unexpected admission outcome: %v", err)
			}
			budget := test.after
			if budget == nil {
				budget = &pressureBudget
			}
			if worker.evictions != 1 || reports != 1 || plan.Estimate.Model != test.selected.ID ||
				plan.Estimate.AvailableBytes == nil || *plan.Estimate.AvailableBytes != *budget ||
				plan.Estimate.Fits == nil || *plan.Estimate.Fits != test.admitted {
				t.Fatalf("unexpected plan %+v after %d evictions and %d reports", plan, worker.evictions, reports)
			}
			if test.admitted && filepath.Base(worker.generated) != test.selected.Artifact.SHA256 || !test.admitted && worker.generated != "" {
				t.Fatalf("unexpected worker dispatch to %q", worker.generated)
			}
		})
	}
	t.Run("low memory reuses the selected resident artifact", func(t *testing.T) {
		lowPath, err := store.Blob(low.Artifact.SHA256)
		if err != nil {
			t.Fatal(err)
		}
		worker := &admissionWorker{loaded: lowPath}
		runtime := NewRuntime(store, worker, dir).WithTextOptimization(OptimizeLowMemory)
		runtime.availableMemory = func() *uint64 { return &fullBudget }
		for range 2 {
			_, err := runtime.Generate(ctx, original.ID, "hello", 8)
			if err != nil {
				t.Fatal(err)
			}
			if worker.evictions != 0 || worker.generated != lowPath {
				t.Fatalf("dispatch = %q, evictions = %d", worker.generated, worker.evictions)
			}
		}
	})
}

type admissionWorker struct {
	loaded    string
	evictions int
	generated string
}

func (w *admissionWorker) KeepArtifact(path string) bool {
	if w.loaded == "" || w.loaded == path {
		return false
	}
	w.loaded = ""
	w.evictions++
	return true
}

func (w *admissionWorker) Generate(_ context.Context, request backend.TextRequest) (backend.TextResult, error) {
	w.generated = request.Artifact
	return backend.TextResult{Text: "fixture response"}, nil
}
