package memory

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"argus-harness/apps/api/internal/id"
	"argus-harness/apps/api/internal/tenant"
)

type Service struct {
	apiKey     string
	indexHost  string
	apiVersion string
	textField  string
	http       *http.Client
}

type Record struct {
	ID       string `json:"id"`
	Category string `json:"category"`
	Content  string `json:"content"`
	Score    float64 `json:"score,omitempty"`
}

func NewService(apiKey, indexHost, apiVersion, textField string) *Service {
	host := strings.TrimSpace(indexHost)
	host = strings.TrimPrefix(host, "https://")
	host = strings.TrimPrefix(host, "http://")
	host = strings.TrimRight(host, "/")

	if strings.TrimSpace(apiVersion) == "" {
		apiVersion = "2025-10"
	}
	if strings.TrimSpace(textField) == "" {
		textField = "chunk_text"
	}

	return &Service{
		apiKey:     strings.TrimSpace(apiKey),
		indexHost:  host,
		apiVersion: strings.TrimSpace(apiVersion),
		textField:  strings.TrimSpace(textField),
		http:       &http.Client{Timeout: 15 * time.Second},
	}
}

func (s *Service) Configured() bool {
	return s.apiKey != "" && s.indexHost != ""
}

func NormalizeCategory(category string) string {
	switch strings.ToLower(strings.TrimSpace(category)) {
	case "user", "customers", "finances", "catalogs", "business":
		return strings.ToLower(strings.TrimSpace(category))
	default:
		return "business"
	}
}

func (s *Service) Save(ctx context.Context, db *sql.DB, namespace, category, content string) (Record, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return Record{}, errors.New("memory content cannot be empty")
	}
	category = NormalizeCategory(category)
	recID := id.New("mem")
	now := time.Now().UTC().Format(time.RFC3339Nano)

	if err := tenant.InsertMemoryItem(ctx, db, tenant.MemoryItem{
		ID:        recID,
		Category:  category,
		Content:   content,
		CreatedAt: now,
	}); err != nil {
		return Record{}, err
	}

	if s.Configured() && namespace != "" {
		if err := s.upsertPinecone(ctx, namespace, recID, category, content, now); err != nil {
			return Record{ID: recID, Category: category, Content: content}, err
		}
	}

	return Record{ID: recID, Category: category, Content: content}, nil
}

func (s *Service) Search(ctx context.Context, db *sql.DB, namespace, query, category string, topK int) ([]Record, error) {
	if topK <= 0 {
		topK = 6
	}
	if category != "" {
		category = NormalizeCategory(category)
	}

	if s.Configured() && namespace != "" && strings.TrimSpace(query) != "" {
		if hits, err := s.searchPinecone(ctx, namespace, query, category, topK); err == nil && len(hits) > 0 {
			return hits, nil
		}
	}

	local, err := tenant.SearchMemoryItemsLocal(ctx, db, category, topK)
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(local))
	for _, item := range local {
		out = append(out, Record{
			ID:       item.ID,
			Category: item.Category,
			Content:  item.Content,
		})
	}
	return out, nil
}

func (s *Service) upsertPinecone(ctx context.Context, namespace, recID, category, content, createdAt string) error {
	record := map[string]any{
		"_id":        recID,
		s.textField:  content,
		"category":   category,
		"created_at": createdAt,
	}
	line, err := json.Marshal(record)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	endpoint := fmt.Sprintf("https://%s/records/namespaces/%s/upsert", s.indexHost, url.PathEscape(namespace))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(line))
	if err != nil {
		return err
	}
	req.Header.Set("Api-Key", s.apiKey)
	req.Header.Set("Content-Type", "application/x-ndjson")
	req.Header.Set("X-Pinecone-Api-Version", s.apiVersion)

	res, err := s.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return fmt.Errorf("pinecone upsert failed: %s %s", res.Status, string(raw))
	}
	return nil
}

func (s *Service) searchPinecone(ctx context.Context, namespace, query, category string, topK int) ([]Record, error) {
	queryObj := map[string]any{
		"inputs": map[string]string{
			"text": strings.TrimSpace(query),
		},
		"top_k": topK,
	}
	if category != "" {
		queryObj["filter"] = map[string]any{
			"category": map[string]string{"$eq": category},
		}
	}

	payload, err := json.Marshal(map[string]any{
		"query":  queryObj,
		"fields": []string{"category", s.textField},
	})
	if err != nil {
		return nil, err
	}

	endpoint := fmt.Sprintf("https://%s/records/namespaces/%s/search", s.indexHost, url.PathEscape(namespace))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Api-Key", s.apiKey)
	req.Header.Set("X-Pinecone-Api-Version", s.apiVersion)

	res, err := s.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return nil, fmt.Errorf("pinecone search failed: %s %s", res.Status, string(raw))
	}

	var parsed struct {
		Result struct {
			Hits []struct {
				ID     string         `json:"_id"`
				Score  float64        `json:"_score"`
				Fields map[string]any `json:"fields"`
			} `json:"hits"`
		} `json:"result"`
	}
	if err := json.NewDecoder(res.Body).Decode(&parsed); err != nil {
		return nil, err
	}

	out := make([]Record, 0, len(parsed.Result.Hits))
	for _, hit := range parsed.Result.Hits {
		content, _ := hit.Fields[s.textField].(string)
		cat, _ := hit.Fields["category"].(string)
		if content == "" {
			continue
		}
		out = append(out, Record{
			ID:       hit.ID,
			Category: cat,
			Content:  content,
			Score:    hit.Score,
		})
	}
	return out, nil
}
