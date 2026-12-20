package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateReferencePipeline(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "unopened")
	t.Setenv("TINYDOT_HOME", home)
	example := func(name string) string { return filepath.Join("..", "..", "examples", name+".json") }
	definition := example("pipelines/reference")
	embed := example("bge-small-en-v1.5-q4_k_m")
	rank := example("jina-reranker-v1-tiny-en-q4_k_m")
	chat := example("smollm2-135m-instruct-q4_0")
	vision := example("smolvlm-256m-instruct-q8_0")
	alter := func(source, filename, old, new string) string {
		raw, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		result := strings.Replace(string(raw), old, new, 1)
		if result == string(raw) {
			t.Fatal("missing test input", old)
		}
		name := filepath.Join(root, filename)
		if err := os.WriteFile(name, []byte(result), 0600); err != nil {
			t.Fatal(err)
		}
		return name
	}
	alias := alter(chat, "alias.json", "smollm2-135m-instruct:q4_0", "chat:alias")
	var out bytes.Buffer
	if err := validateFiles([]string{"--pipeline", definition, chat, rank, embed, alias, vision}, &out); err != nil {
		t.Fatal(err)
	}
	var report struct {
		Models              []modelSummary
		UniqueArtifactBytes int64
		Pipeline            string
	}
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.Pipeline != "reference" || len(report.Models) != 5 || report.UniqueArtifactBytes != 428783872 || report.Models[4].Bytes != 278824384 {
		t.Fatalf("unexpected report: %s", out.String())
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "usage:"},
		{[]string{chat, chat}, "duplicate model ID"},
		{[]string{chat, alter(alias, "wrong-size", "91893088", "91893089")}, "conflicting sizes"},
		{[]string{"--pipeline", definition, embed, rank}, "missing text-generation"},
		{[]string{"--pipeline", definition, embed, rank, alter(chat, "plain", "chatml", "")}, "chat template"},
		{[]string{"--pipeline", definition, rank, chat, alter(vision, "wrong-task", "smolvlm-256m-instruct:q8_0", "bge-small-en-v1.5:q4_k_m")}, "must support embeddings"},
		{[]string{"--pipeline", alter(definition, "extra", "}", "} {}"), chat}, "one pipeline definition"},
		{[]string{"--pipeline", alter(definition, "large", "}", strings.Repeat(" ", 4097)+"}"), chat}, "4096 bytes"},
		{[]string{alter(chat, "unknown", "publisher", "madeUp")}, "unknown field"},
	} {
		out.Reset()
		if err := validateFiles(tc.args, &out); err == nil || !strings.Contains(err.Error(), tc.want) || out.Len() != 0 {
			t.Errorf("expected %q, got %v and %s", tc.want, err, out.String())
		}
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Fatalf("unexpected store access: %v", err)
	}
}
