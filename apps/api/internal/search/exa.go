package search

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Exa struct {
	apiKey string
	http   *http.Client
}

type Result struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	Text  string `json:"text"`
}

func NewExa(apiKey string) *Exa {
	return &Exa{
		apiKey: strings.TrimSpace(apiKey),
		http:   &http.Client{Timeout: 20 * time.Second},
	}
}

func (e *Exa) Configured() bool {
	return e.apiKey != ""
}

func (e *Exa) Search(ctx context.Context, query string, numResults int) ([]Result, error) {
	if !e.Configured() {
		return nil, errors.New("exa api key is not configured")
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("search query is required")
	}
	if numResults <= 0 || numResults > 10 {
		numResults = 5
	}

	payload, err := json.Marshal(map[string]any{
		"query":      query,
		"numResults": numResults,
		"contents": map[string]any{
			"highlights": map[string]any{
				"numSentences": 3,
			},
		},
	})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.exa.ai/search", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-api-key", e.apiKey)
	req.Header.Set("Content-Type", "application/json")

	res, err := e.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if res.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return nil, fmt.Errorf("exa search failed: %s %s", res.Status, string(raw))
	}

	var parsed struct {
		Results []struct {
			Title      string   `json:"title"`
			URL        string   `json:"url"`
			Text       string   `json:"text"`
			Highlights []string `json:"highlights"`
		} `json:"results"`
	}
	if err := json.NewDecoder(res.Body).Decode(&parsed); err != nil {
		return nil, err
	}

	out := make([]Result, 0, len(parsed.Results))
	for _, item := range parsed.Results {
		snippet := strings.TrimSpace(item.Text)
		if snippet == "" && len(item.Highlights) > 0 {
			snippet = strings.Join(item.Highlights, " ")
		}
		out = append(out, Result{
			Title: item.Title,
			URL:   item.URL,
			Text:  snippet,
		})
	}
	return out, nil
}
