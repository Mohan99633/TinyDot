package artifact

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/Mohan99633/TinyDot/internal/manifest"
)

func sample(blob []byte) manifest.Manifest {
	return manifest.Manifest{SchemaVersion: 1, ID: "fixture", Name: "Test fixture", Publisher: "TinyDot",
		Architecture: "llama", Task: "text-generation", Backend: "llama.cpp", License: "Apache-2.0", Quantization: "F32",
		Artifact: manifest.Artifact{Format: "gguf", SHA256: fmt.Sprintf("%x", sha256.Sum256(blob)), Bytes: int64(len(blob))}}
}

func TestImportVerifiesAndDeduplicates(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	blob := []byte("GGUFartifact fixture")
	m := sample(blob)
	file := filepath.Join(root, "sample.gguf")
	if err := os.WriteFile(file, blob, 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.Install(ctx, m, file); err != nil {
		t.Fatal(err)
	}
	m.ID = "second"
	if err := store.Install(ctx, m, file); err != nil {
		t.Fatal(err)
	}
	models, err := store.List(ctx)
	if err != nil || len(models) != 2 || models[0].Artifact.SHA256 != models[1].Artifact.SHA256 {
		t.Fatalf("models = %+v, error = %v", models, err)
	}
	other := []byte("GGUFdifferent model")
	duplicate := sample(other)
	if err := os.WriteFile(file, other, 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.Install(ctx, duplicate, file); err == nil {
		t.Fatal("installed a different manifest under an existing ID")
	}
	conflictBlob, err := store.Blob(duplicate.Artifact.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(conflictBlob); !os.IsNotExist(err) {
		t.Fatalf("conflicting ID staged an artifact: %v", err)
	}
	if original, err := store.Model(ctx, "fixture"); err != nil || original.Artifact.SHA256 != m.Artifact.SHA256 {
		t.Fatalf("original model was lost: %v, %v", original, err)
	}
}

func TestReimportRepairsCorruptCachedBlob(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	store, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	payload, corrupt := []byte("GGUFright"), []byte("GGUFwrong")
	model := sample(payload)
	source := filepath.Join(root, "fixture.gguf")
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(source, payload)
	if err := store.Install(ctx, model, source); err != nil {
		t.Fatal(err)
	}
	blob, err := store.Blob(model.Artifact.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	write(blob, corrupt)
	write(source, corrupt)
	if err := store.Install(ctx, model, source); err == nil {
		t.Fatal("accepted an invalid replacement")
	}
	if got, err := os.ReadFile(blob); err != nil || string(got) != string(corrupt) {
		t.Fatalf("invalid replacement changed the existing blob: %q, %v", got, err)
	}
	write(source, payload)
	if err := store.Install(ctx, model, source); err != nil {
		t.Fatal(err)
	}
	if err := verify(ctx, blob, model.Artifact); err != nil {
		t.Fatal(err)
	}
}

func TestChecksumMismatchDoesNotInstall(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	file := filepath.Join(root, "wrong.gguf")
	m := sample([]byte("GGUFright"))
	if err := os.WriteFile(file, []byte("GGUFwrong"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.Install(ctx, m, file); err == nil {
		t.Fatal("checksum mismatch accepted")
	}
	models, err := store.List(ctx)
	if err != nil || len(models) != 0 {
		t.Fatalf("unverified model registered: %+v, %v", models, err)
	}
	path, err := store.Blob(m.Artifact.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("unexpected blob stat: %v", err)
	}
}

func TestResumeAfterTruncatedResponse(t *testing.T) {
	const body = "GGUF123456"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Range") {
		case "":
			w.Header().Set("Content-Length", "10")
			_, _ = w.Write([]byte(body[:6]))
		case "bytes=6-":
			w.Header().Set("Content-Range", "bytes 6-9/10")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte(body[6:]))
		default:
			t.Error("unexpected range")
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	file := filepath.Join(t.TempDir(), "artifact.part")
	m := sample([]byte(body))
	m.Artifact.URL = server.URL
	if err := fetch(t.Context(), server.Client(), m.Artifact, file, nil); err == nil {
		t.Fatal("truncated response accepted")
	}
	if err := fetch(t.Context(), server.Client(), m.Artifact, file, nil); err != nil {
		t.Fatal(err)
	}
	if err := verify(t.Context(), file, m.Artifact); err != nil {
		t.Fatal(err)
	}
}

func TestRedirectPolicy(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://us.aws.cdn.hf.co/model":            true,
		"https://huggingface.co/models":             true,
		"https://huggingface.co.evil.example/model": false,
		"https://huggingface.co@localhost/admin":    false,
		"https://127.0.0.1/model":                   false,
		"http://huggingface.co/model":               false,
		"https://huggingface.co:8443/model":         false,
	} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if trustedURL(u) != want {
			t.Errorf("unexpected verdict for %s", raw)
		}
	}
}
