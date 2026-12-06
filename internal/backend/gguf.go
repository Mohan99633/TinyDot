package backend

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"os"
)

const (
	ggufUint32 = 4
	ggufString = 8
	ggufArray  = 9

	maxGGUFMetadata = 16 << 20
	maxGGUFEntries  = 4096
	maxGGUFStrings  = 1 << 19
)

// LlamaCacheBytes estimates the F16 KV cache of a uniform Llama model at the
// CPU worker's context length. Unsupported metadata leaves the estimate unset.
func LlamaCacheBytes(path string) (*uint64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("model artifact is not a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return readLlamaCacheBytes(file), nil
}

type ggufHeader struct {
	Magic         [4]byte
	Version       uint32
	Tensors       uint64
	MetadataCount uint64
}

func readLlamaCacheBytes(source io.Reader) *uint64 {
	in := bufio.NewReader(io.LimitReader(source, maxGGUFMetadata))
	var header ggufHeader
	if binary.Read(in, binary.LittleEndian, &header) != nil || string(header.Magic[:]) != "GGUF" ||
		(header.Version != 2 && header.Version != 3) || header.MetadataCount > maxGGUFEntries {
		return nil
	}

	var layers, embedding, heads, kvHeads, keyLength, valueLength uint32
	dimensions := map[string]*uint32{
		"llama.block_count":             &layers,
		"llama.embedding_length":        &embedding,
		"llama.attention.head_count":    &heads,
		"llama.attention.head_count_kv": &kvHeads,
		"llama.attention.key_length":    &keyLength,
		"llama.attention.value_length":  &valueLength,
	}
	var architecture string
	for range header.MetadataCount {
		key, ok := readGGUFString(in, 1024)
		var kind uint32
		if !ok || binary.Read(in, binary.LittleEndian, &kind) != nil {
			return nil
		}
		value := dimensions[key]
		switch {
		case key == "general.architecture":
			if kind != ggufString || architecture != "" {
				return nil
			}
			architecture, ok = readGGUFString(in, 128)
			if !ok || architecture != "llama" {
				return nil
			}
		case value != nil:
			if kind != ggufUint32 || *value != 0 || binary.Read(in, binary.LittleEndian, value) != nil || *value == 0 || *value > 1<<16 {
				return nil
			}
		default:
			if !skipGGUFValue(in, kind) {
				return nil
			}
		}
	}
	if architecture == "" || layers == 0 || heads == 0 || embedding < heads || embedding%heads != 0 {
		return nil
	}
	if kvHeads == 0 {
		kvHeads = heads
	}
	if heads%kvHeads != 0 {
		return nil
	}
	defaultLength := embedding / heads
	if keyLength == 0 {
		keyLength = defaultLength
	}
	if valueLength == 0 {
		valueLength = defaultLength
	}
	// The bounds above keep the product representable as a uint64.
	bytes := LlamaContextTokens * uint64(layers) * uint64(kvHeads) * uint64(keyLength+valueLength) * 2
	return &bytes
}

func readGGUFString(in io.Reader, limit uint64) (string, bool) {
	var length uint64
	if binary.Read(in, binary.LittleEndian, &length) != nil || length > limit {
		return "", false
	}
	data := make([]byte, int(length))
	_, err := io.ReadFull(in, data)
	return string(data), err == nil
}

// GGUF types 8 (string) and 9 (array) carry lengths. Other supported types
// have the scalar widths below, in order from UINT8 through FLOAT64.
var ggufScalarWidths = [...]uint64{1, 1, 2, 2, 4, 4, 4, 1, 0, 0, 8, 8, 8}

func skipGGUFValue(in *bufio.Reader, kind uint32) bool {
	count := uint64(1)
	if kind == ggufArray {
		if binary.Read(in, binary.LittleEndian, &kind) != nil || kind == ggufArray || binary.Read(in, binary.LittleEndian, &count) != nil {
			return false
		}
	}
	if kind == ggufString {
		if count > maxGGUFStrings {
			return false
		}
		for range count {
			var length uint64
			if binary.Read(in, binary.LittleEndian, &length) != nil || length > maxGGUFMetadata || !skipGGUFBytes(in, length) {
				return false
			}
		}
		return true
	}
	if kind >= uint32(len(ggufScalarWidths)) {
		return false
	}
	width := ggufScalarWidths[kind]
	return count <= maxGGUFMetadata/width && skipGGUFBytes(in, count*width)
}

func skipGGUFBytes(in *bufio.Reader, length uint64) bool {
	_, err := in.Discard(int(length))
	return err == nil
}
