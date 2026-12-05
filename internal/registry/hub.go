package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Result struct {
	ID          string `json:"id"`
	PipelineTag string `json:"pipeline_tag"`
	Downloads   int64  `json:"downloads"`
}

func Search(ctx context.Context, query string) ([]Result, error) {
	query = strings.TrimSpace(query)
	if len(query) < 2 || len(query) > 128 {
		return nil, errors.New("search requires 2–128 bytes")
	}
	q := url.Values{"search": {query}, "limit": {"16"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://huggingface.co/api/models?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 3 || req.URL.Scheme != "https" || req.URL.Host != "huggingface.co" || req.URL.User != nil {
			return errors.New("unexpected registry redirect")
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("Hugging Face is unreachable; check network access")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Hugging Face returned HTTP %d", resp.StatusCode)
	}
	var rows []Result
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rows); err != nil {
		return nil, errors.New("Hugging Face returned invalid model metadata")
	}
	return rows, nil
}
