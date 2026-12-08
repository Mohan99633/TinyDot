package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
	"unicode"

	"github.com/Mohan99633/TinyDot/internal/artifact"
	"github.com/Mohan99633/TinyDot/internal/backend"
	"github.com/Mohan99633/TinyDot/internal/core"
	"github.com/Mohan99633/TinyDot/internal/manifest"
)

type visionFixture func(context.Context, backend.VisionRequest) (string, error)

func (f visionFixture) Describe(ctx context.Context, r backend.VisionRequest) (string, error) {
	return f(ctx, r)
}

func coloredPNG(t *testing.T, fill color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	draw.Draw(img, img.Bounds(), image.NewUniform(fill), image.Point{}, draw.Src)
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func visionBody(t *testing.T, model, prompt string, image []byte) *bytes.Reader {
	t.Helper()
	data, err := json.Marshal(map[string]any{"model": model, "prompt": prompt, "image": image})
	if err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(data)
}

func TestVisionEndpointRequiresVerifiedPair(t *testing.T) {
	runtime := streamingRuntime(t, unusedWorker{})
	model, payload := pullFixture()
	model.ID, model.Task, model.ChatTemplate = "local-vision", manifest.VisionLanguage, ""
	model.Artifact.URL = ""
	projector := append(append([]byte{}, payload...), 42)
	file := func(name string, data []byte) string {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	model.Projector = &manifest.Artifact{Format: "gguf", SHA256: fmt.Sprintf("%x", sha256.Sum256(projector)), Bytes: int64(len(projector))}
	primary := file("model.gguf", payload)
	bad := append(append([]byte{}, payload...), 7)
	if err := runtime.Store.InstallVision(t.Context(), model, primary, file("bad.gguf", bad)); err == nil {
		t.Fatal("accepted a projector with incorrect digest")
	}
	if _, err := runtime.Store.Model(t.Context(), model.ID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("incomplete installation became visible: %v", err)
	}
	if err := runtime.Store.InstallVision(t.Context(), model, primary, file("projector.gguf", projector)); err != nil {
		t.Fatal(err)
	}
	img := coloredPNG(t, color.RGBA{R: 255, A: 255})
	worker := visionFixture(func(_ context.Context, request backend.VisionRequest) (string, error) {
		if filepath.Base(request.Artifact) != model.Artifact.SHA256 || filepath.Base(request.Projector) != model.Projector.SHA256 ||
			!bytes.Equal(request.Image, img) || request.Prompt != "What color?" || request.MaxTokens != 64 {
			t.Error("worker received an unexpected vision request")
		}
		return "Red", nil
	})
	for _, test := range []struct {
		id, prompt string
		image      []byte
		status     int
	}{
		{model.ID, "What color?", img, 200},
		{model.ID, "<__media__> What color?", img, 400},
		{model.ID, "What color?", []byte("https://example.org/image"), 400},
		{"pull-fixture", "What color?", img, 400},
		{"missing", "What color?", img, 404},
	} {
		handler := Handler(runtime.WithVisionWorker(worker), fstest.MapFS{}, Options{Host: "127.0.0.1"})
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/vision", visionBody(t, test.id, test.prompt, test.image))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != test.status || (test.status == 200 && !strings.Contains(res.Body.String(), `"text":"Red"`)) {
			t.Errorf("status %d, body %s", res.Code, res.Body)
		}
	}
}

func TestRealVisionService(t *testing.T) {
	tool, root := os.Getenv("TINYDOT_TEST_VISION_WORKER"), os.Getenv("TINYDOT_TEST_VISION_STORE")
	if tool == "" || root == "" {
		t.Skip("set TINYDOT_TEST_VISION_WORKER and TINYDOT_TEST_VISION_STORE for the installed SmolVLM model")
	}
	store, err := artifact.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	worker := backend.NewLlamaVision(tool)
	if !worker.Available() {
		t.Fatal("vision worker is unavailable")
	}
	const id = "smolvlm-256m-instruct:q8_0"
	model, err := store.Model(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []manifest.Artifact{model.Artifact, *model.Projector} {
		path, err := store.Blob(a.SHA256)
		if err != nil {
			t.Fatal(err)
		}
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		digest := sha256.New()
		size, err := io.Copy(digest, file)
		file.Close()
		if err != nil || size != a.Bytes || fmt.Sprintf("%x", digest.Sum(nil)) != a.SHA256 {
			t.Fatalf("installed vision artifact failed verification: %v", err)
		}
	}
	runtime := core.NewRuntime(store, nil, root).WithVisionWorker(worker)
	server := httptest.NewServer(Handler(runtime, fstest.MapFS{}, Options{Host: "127.0.0.1"}))
	defer server.Close()
	client := server.Client()
	client.Timeout = 125 * time.Second
	for _, tc := range []struct {
		fill color.Color
		name string
	}{{color.RGBA{R: 255, A: 255}, "red"}, {color.RGBA{B: 255, A: 255}, "blue"}} {
		t.Run(tc.name, func(t *testing.T) {
			body := visionBody(t, id, "What is the dominant color of this image? Give one color word.", coloredPNG(t, tc.fill))
			resp, err := client.Post(server.URL+"/api/v1/vision", "application/json", body)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != 200 {
				detail, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
				t.Fatalf("HTTP %d: %s", resp.StatusCode, detail)
			}
			var result struct{ Model, Text string }
			if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
				t.Fatal(err)
			}
			words := strings.FieldsFunc(strings.ToLower(result.Text), func(r rune) bool { return !unicode.IsLetter(r) })
			if result.Model != id || !slices.Contains(words, tc.name) {
				t.Fatalf("expected %s: %+v", tc.name, result)
			}
			t.Logf("SmolVLM response: %q", result.Text)
		})
	}
}
