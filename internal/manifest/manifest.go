package manifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

const MaxBytes = 64 << 10

const (
	GemmaChat      = "gemma"
	Phi3Chat       = "phi3"
	ZephyrChat     = "zephyr"
	Qwen3Chat      = "qwen3"
	DeepSeekChat   = "deepseek"
	ChatML         = "chatml"
	Llama3Chat     = "llama3"
	TextGeneration = "text-generation"
	Embeddings     = "embeddings"
	Reranking      = "reranking"
	VisionLanguage = "vision-language"
)

var chatTemplates = map[string][]string{
	"llama":   {ChatML, Llama3Chat, ZephyrChat},
	"qwen2":   {ChatML, DeepSeekChat},
	"qwen3":   {ChatML, Qwen3Chat},
	"phi3":    {Phi3Chat},
	"gemma2":  {GemmaChat},
	"gemma3":  {GemmaChat},
	"lfm2":    {ChatML},
	"smollm3": {ChatML},
}

var (
	modelID  = regexp.MustCompile(`^[a-z0-9][a-z0-9._:-]{0,79}$`)
	revision = regexp.MustCompile(`^[a-f0-9]{40}$`)
	digest   = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

type Artifact struct {
	Format string `json:"format"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
	URL    string `json:"url,omitempty"`
}

type Manifest struct {
	SchemaVersion int       `json:"schemaVersion"`
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Publisher     string    `json:"publisher"`
	Source        string    `json:"source,omitempty"`
	Revision      string    `json:"revision,omitempty"`
	Architecture  string    `json:"architecture"`
	Task          string    `json:"task"`
	Backend       string    `json:"backend"`
	License       string    `json:"license"`
	Quantization  string    `json:"quantization"`
	VariantGroup  string    `json:"variantGroup,omitempty"`
	ChatTemplate  string    `json:"chatTemplate,omitempty"`
	Artifact      Artifact  `json:"artifact"`
	Projector     *Artifact `json:"projector,omitempty"`
}

func ValidID(id string) bool       { return modelID.MatchString(id) }
func ValidDigest(hash string) bool { return digest.MatchString(hash) }

func Read(input io.Reader) (Manifest, error) {
	var m Manifest
	raw, err := io.ReadAll(io.LimitReader(input, MaxBytes+1))
	if err != nil || len(raw) > MaxBytes {
		return m, errors.New("manifest exceeds 64 KiB or could not be read")
	}
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		return m, fmt.Errorf("decode manifest: %w", err)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return m, errors.New("manifest must contain one JSON object")
	}
	return m, m.Validate()
}

func (m Manifest) Validate() error {
	if m.SchemaVersion != 1 || !ValidID(m.ID) {
		return errors.New("expected schemaVersion 1 and a valid model ID")
	}
	for _, value := range []string{m.Name, m.Publisher, m.License, m.Quantization} {
		if strings.TrimSpace(value) == "" || len(value) > 128 {
			return errors.New("name, publisher, license, and quantization must each contain 1–128 bytes")
		}
	}
	if m.Backend != "llama.cpp" ||
		!(m.Task == TextGeneration && chatTemplates[m.Architecture] != nil || m.Task == Embeddings && m.Architecture == "bert" ||
			m.Task == Reranking && m.Architecture == "jina-bert-v2" || m.Task == VisionLanguage && m.Architecture == "llama") {
		return errors.New("unsupported GGUF backend, architecture or task")
	}
	if m.Task != TextGeneration && (m.ChatTemplate != "" || m.VariantGroup != "") {
		return errors.New("chat templates and text variant groups require a text-generation model")
	}
	if m.ChatTemplate != "" && !slices.Contains(chatTemplates[m.Architecture], m.ChatTemplate) {
		return fmt.Errorf("unsupported chatTemplate %q for %s", m.ChatTemplate, m.Architecture)
	}
	if err := m.Artifact.validate(); err != nil {
		return err
	}
	if (m.Projector != nil) != (m.Task == VisionLanguage) {
		return errors.New("a projector is required for vision-language models and allowed only for that task")
	}
	if m.Projector != nil {
		if err := m.Projector.validate(); err != nil {
			return fmt.Errorf("projector: %w", err)
		}
		if m.Projector.SHA256 == m.Artifact.SHA256 || (m.Projector.URL == "") != (m.Artifact.URL == "") {
			return errors.New("vision models require distinct model and projector artifacts with matching URL availability")
		}
	}
	if m.VariantGroup != "" && !ValidID(m.VariantGroup) {
		return errors.New("variantGroup must be a valid model ID when provided")
	}
	if m.Artifact.URL == "" && m.VariantGroup == "" {
		return nil
	}
	source, err := url.Parse(m.Source)
	if err != nil || !hubURL(source) || source.RawQuery != "" || len(strings.Split(strings.Trim(source.Path, "/"), "/")) != 2 || !revision.MatchString(m.Revision) {
		return errors.New("remote artifacts and variant groups require a Hugging Face repository and a full commit revision")
	}
	prefix := strings.TrimSuffix(source.Path, "/") + "/resolve/" + m.Revision + "/"
	if err := m.Artifact.validateURL(prefix); err != nil {
		return err
	}
	if m.Projector != nil {
		return m.Projector.validateURL(prefix)
	}
	return nil
}

func (m Manifest) TotalBytes() int64 {
	if m.Projector != nil {
		return m.Artifact.Bytes + m.Projector.Bytes
	}
	return m.Artifact.Bytes
}

func (a Artifact) validate() error {
	if a.Format != "gguf" || !ValidDigest(a.SHA256) || a.Bytes < 4 || a.Bytes > 1<<40 {
		return errors.New("artifact requires GGUF format, a lowercase SHA-256, and a size between 4 bytes and 1 TiB")
	}
	return nil
}

func (a Artifact) validateURL(prefix string) error {
	if a.URL == "" {
		return nil
	}
	artifact, err := url.Parse(a.URL)
	if err != nil || !hubURL(artifact) || artifact.RawQuery != "" || !strings.HasPrefix(artifact.Path, prefix) || !strings.HasSuffix(artifact.Path, ".gguf") || strings.ContainsRune(artifact.Path, '\\') {
		return errors.New("artifact URL must identify a GGUF file at the pinned repository revision")
	}
	for _, part := range strings.Split(strings.TrimPrefix(artifact.Path, prefix), "/") {
		if part == "" || part == "." || part == ".." {
			return errors.New("invalid artifact path")
		}
	}
	return nil
}

func hubURL(u *url.URL) bool {
	return u != nil && u.Scheme == "https" && u.Host == "huggingface.co" && u.User == nil && u.Fragment == ""
}
