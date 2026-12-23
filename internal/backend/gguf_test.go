package backend

import (
	"bytes"
	"encoding/binary"
	"math"
	"slices"
	"testing"
)

type ggufTestEntry struct {
	key   string
	kind  uint32
	value []byte
}

func ggufTestEncoded[T uint32 | uint64](n T) []byte {
	value, _ := binary.Append(nil, binary.LittleEndian, n)
	return value
}

func ggufTestString(value string) []byte {
	return append(ggufTestEncoded(uint64(len(value))), value...)
}

func ggufTestDimension(key string, value uint32) ggufTestEntry {
	return ggufTestEntry{key, ggufUint32, ggufTestEncoded(value)}
}

func ggufTestFile(t *testing.T, version uint32, entries ...ggufTestEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := binary.Write(&buf, binary.LittleEndian, ggufHeader{
		Magic: [4]byte{'G', 'G', 'U', 'F'}, Version: version, Tensors: 1, MetadataCount: uint64(len(entries)),
	}); err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		buf.Write(ggufTestString(entry.key))
		buf.Write(ggufTestEncoded(entry.kind))
		buf.Write(entry.value)
	}
	return buf.Bytes()
}

func TestReadLlamaCacheBytes(t *testing.T) {
	base := []ggufTestEntry{
		{"general.architecture", ggufString, ggufTestString("llama")},
		ggufTestDimension("llama.block_count", 32),
		ggufTestDimension("llama.embedding_length", 4096),
		ggufTestDimension("llama.attention.head_count", 32),
	}
	withEntries := func(entries ...ggufTestEntry) []ggufTestEntry { return append(slices.Clone(base), entries...) }
	stringArray := slices.Concat(ggufTestEncoded(uint32(ggufString)), ggufTestEncoded(uint64(2)), ggufTestString("a"), ggufTestString("b"))
	integerArray := slices.Concat(ggufTestEncoded(uint32(ggufUint32)), ggufTestEncoded(uint64(1)), ggufTestEncoded(uint32(7)))
	for _, test := range []struct {
		name    string
		version uint32
		data    []ggufTestEntry
		want    uint64
	}{
		{"multihead defaults", 2, base, 1024 << 20},
		{"grouped query and extra metadata", 3, withEntries(
			ggufTestEntry{"tokenizer.ggml.tokens", ggufArray, stringArray},
			ggufTestEntry{"tokenizer.ggml.token_type", ggufArray, integerArray},
			ggufTestDimension("llama.attention.head_count_kv", 8),
		), 256 << 20},
		{"unequal key and value dimensions", 3, withEntries(
			ggufTestDimension("llama.attention.head_count_kv", 8),
			ggufTestDimension("llama.attention.key_length", 96),
			ggufTestDimension("llama.attention.value_length", 64),
		), 160 << 20},
		{"unsupported version", 1, base, 0},
		{"missing head count", 3, base[:3], 0},
		{"unknown architecture", 3, append([]ggufTestEntry{{"general.architecture", ggufString, ggufTestString("other")}}, base[1:]...), 0},
		{"per-layer heads", 3, append(slices.Clone(base[:3]), ggufTestEntry{"llama.attention.head_count", ggufArray, integerArray}), 0},
		{"duplicate head count", 3, withEntries(base[3]), 0},
		{"inconsistent KV heads", 3, withEntries(ggufTestDimension("llama.attention.head_count_kv", 3)), 0},
		{"out of range KV heads", 3, withEntries(ggufTestDimension("llama.attention.head_count_kv", math.MaxUint32)), 0},
		{"oversized array", 3, withEntries(ggufTestEntry{"bad.array", ggufArray, slices.Concat(ggufTestEncoded(uint32(ggufUint32)), ggufTestEncoded(uint64(math.MaxUint64)))}), 0},
		{"oversized string", 3, withEntries(ggufTestEntry{"bad.string", ggufString, ggufTestEncoded(uint64(math.MaxUint64))}), 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := readLlamaCacheBytes(bytes.NewReader(ggufTestFile(t, test.version, test.data...)))
			if test.want == 0 {
				if got != nil {
					t.Fatalf("expected fallback, got %d bytes", *got)
				}
				return
			}
			if got == nil || *got != test.want {
				t.Fatalf("cache bytes = %v, want %d", got, test.want)
			}
		})
	}
	data := ggufTestFile(t, 3, base...)
	for n := range len(data) {
		if got := readLlamaCacheBytes(bytes.NewReader(data[:n])); got != nil {
			t.Fatalf("truncation at byte %d yielded %d bytes", n, *got)
		}
	}
}

func TestQwen2Cache(t *testing.T) {
	entries := []ggufTestEntry{
		ggufTestDimension("qwen2.block_count", 24),
		ggufTestDimension("qwen2.embedding_length", 896),
		ggufTestDimension("qwen2.attention.head_count", 14),
		ggufTestDimension("qwen2.attention.head_count_kv", 2),
		{"general.architecture", ggufString, ggufTestString("qwen2")},
	}
	estimate := func() *uint64 { return readLlamaCacheBytes(bytes.NewReader(ggufTestFile(t, 3, entries...))) }
	if got := estimate(); got == nil || *got != 24<<20 {
		t.Fatalf("expected 24 MiB cache, got %v", got)
	}
	entries[4].value = ggufTestString("llama")
	if estimate() != nil {
		t.Fatal("wrong namespace accepted")
	}
	entries[4].value = ggufTestString("qwen2")
	entries[0].key = "llama.block_count"
	if estimate() != nil {
		t.Fatal("mixed namespaces accepted")
	}
}

func TestQwen3ExplicitDimensions(t *testing.T) {
	data := ggufTestFile(t, 3,
		ggufTestEntry{"general.architecture", ggufString, ggufTestString("qwen3")},
		ggufTestDimension("qwen3.block_count", 28),
		ggufTestDimension("qwen3.embedding_length", 1024),
		ggufTestDimension("qwen3.attention.head_count", 16),
		ggufTestDimension("qwen3.attention.head_count_kv", 8),
		ggufTestDimension("qwen3.attention.key_length", 128),
		ggufTestDimension("qwen3.attention.value_length", 128))
	if got := readLlamaCacheBytes(bytes.NewReader(data)); got == nil || *got != 224<<20 {
		t.Fatalf("expected 224 MiB cache, got %v", got)
	}
}
