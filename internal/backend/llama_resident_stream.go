package backend

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
)

const residentWorkerURL = "http://localhost"

func residentCompletion(ctx context.Context, client *http.Client, request TextRequest) (TextResult, error) {
	body, err := json.Marshal(struct {
		Prompt      string   `json:"prompt"`
		MaxTokens   int      `json:"n_predict"`
		Stops       []string `json:"stop,omitempty"`
		Grammar     string   `json:"grammar,omitempty"`
		Stream      bool     `json:"stream"`
		CachePrompt bool     `json:"cache_prompt"`
	}{Prompt: request.Prompt, MaxTokens: request.MaxTokens, Stops: request.StopSequences, Grammar: request.Grammar, Stream: true})
	if err != nil {
		return TextResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, residentWorkerURL+"/completion", bytes.NewReader(body))
	if err != nil {
		return TextResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return TextResult{}, fmt.Errorf("llama-server completion: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return TextResult{}, fmt.Errorf("llama-server completion returned HTTP %d", resp.StatusCode)
	}
	mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || mediaType != "text/event-stream" {
		return TextResult{}, errors.New("llama-server returned an unexpected completion format")
	}
	return readResidentCompletion(resp.Body, request)
}

func readResidentCompletion(body io.Reader, request TextRequest) (TextResult, error) {
	scan := bufio.NewScanner(io.LimitReader(body, 1<<20))
	scan.Buffer(make([]byte, 4096), 128<<10)
	output := &boundedOutput{limit: 64 << 10}
	var text io.Writer = output
	if request.OnDelta != nil {
		text = &completionOutput{output: output, emit: request.OnDelta, stops: request.StopSequences}
	}
	for scan.Scan() {
		line := scan.Bytes()
		if len(line) == 0 || line[0] == ':' {
			continue
		}
		data, ok := bytes.CutPrefix(line, []byte("data:"))
		var event struct {
			Content  string `json:"content"`
			Stop     *bool  `json:"stop"`
			StopType string `json:"stop_type"`
		}
		if !ok || json.Unmarshal(data, &event) != nil || event.Stop == nil {
			return TextResult{}, errors.New("llama-server returned an invalid completion event")
		}
		if _, err := io.WriteString(text, event.Content); err != nil {
			return TextResult{}, err
		}
		if *event.Stop {
			switch event.StopType {
			case "eos", "word":
				return finishLlamaText(output.Bytes(), request.StopSequences, "stop")
			case "limit":
				return finishLlamaText(output.Bytes(), request.StopSequences, "length")
			default:
				return TextResult{}, errors.New("llama-server returned an unknown completion stop type")
			}
		}
	}
	if err := scan.Err(); err != nil {
		return TextResult{}, fmt.Errorf("read llama-server completion: %w", err)
	}
	return TextResult{}, errors.New("llama-server ended before completing the response")
}
