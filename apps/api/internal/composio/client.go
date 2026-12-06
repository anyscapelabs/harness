package composio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type Client struct {
	baseURL      string
	apiKey       string
	googleAuthID string
	http         *http.Client
	toolkitMu    sync.RWMutex
	toolkitCache map[string]Toolkit
}

type Toolkit struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
	Logo string `json:"logo"`
}

type LinkResult struct {
	ConnectedAccountID string
	RedirectURL        string
}

type ConnectedAccount struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Toolkit struct {
		Slug string `json:"slug"`
	} `json:"toolkit"`
}

type ToolSpec struct {
	Slug            string         `json:"slug"`
	Name            string         `json:"name"`
	Description     string         `json:"description"`
	InputParameters map[string]any `json:"input_parameters,omitempty"`
}

func NewClient(baseURL, apiKey, googleAuthID string) *Client {
	return &Client{
		baseURL:      strings.TrimRight(baseURL, "/"),
		apiKey:       strings.TrimSpace(apiKey),
		googleAuthID: strings.TrimSpace(googleAuthID),
		http:         &http.Client{Timeout: 30 * time.Second},
		toolkitCache: make(map[string]Toolkit),
	}
}

func (c *Client) Configured() bool {
	return c.apiKey != ""
}

func LogoURL(slug string) string {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if slug == "" {
		return ""
	}
	return "https://logos.composio.dev/api/" + url.PathEscape(slug)
}

func (c *Client) Toolkit(ctx context.Context, slug string) (Toolkit, error) {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if slug == "" {
		return Toolkit{}, errors.New("toolkit slug is required")
	}
	c.toolkitMu.RLock()
	if cached, ok := c.toolkitCache[slug]; ok {
		c.toolkitMu.RUnlock()
		return cached, nil
	}
	c.toolkitMu.RUnlock()

	if c.apiKey == "" {
		return Toolkit{}, errors.New("composio api key is not configured")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/toolkits/"+url.PathEscape(slug), nil)
	if err != nil {
		return Toolkit{}, err
	}
	req.Header.Set("x-api-key", c.apiKey)

	res, err := c.http.Do(req)
	if err != nil {
		return Toolkit{}, err
	}
	defer res.Body.Close()

	if res.StatusCode == http.StatusNotFound {
		return Toolkit{}, fmt.Errorf("toolkit %q not found in composio", slug)
	}
	if res.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return Toolkit{}, fmt.Errorf("composio toolkit lookup failed: %s %s", res.Status, string(raw))
	}

	var parsed struct {
		Slug string `json:"slug"`
		Name string `json:"name"`
		Logo string `json:"logo"`
		Meta struct {
			Logo string `json:"logo"`
		} `json:"meta"`
	}
	if err := json.NewDecoder(res.Body).Decode(&parsed); err != nil {
		return Toolkit{}, err
	}

	out := Toolkit{
		Slug: slug,
		Name: strings.TrimSpace(parsed.Name),
		Logo: strings.TrimSpace(parsed.Logo),
	}
	if out.Slug == "" && parsed.Slug != "" {
		out.Slug = parsed.Slug
	}
	if out.Name == "" {
		out.Name = slug
	}
	if out.Logo == "" {
		out.Logo = strings.TrimSpace(parsed.Meta.Logo)
	}
	if out.Logo == "" {
		out.Logo = LogoURL(slug)
	}

	c.toolkitMu.Lock()
	c.toolkitCache[slug] = out
	c.toolkitMu.Unlock()
	return out, nil
}

func (c *Client) ListToolkits(ctx context.Context) ([]Toolkit, error) {
	if c.apiKey == "" {
		return nil, errors.New("composio api key is not configured")
	}

	type rawToolkit struct {
		Slug string `json:"slug"`
		Name string `json:"name"`
		Logo string `json:"logo"`
		Meta struct {
			Logo string `json:"logo"`
		} `json:"meta"`
	}

	var out []Toolkit
	for page := 1; page <= 50; page++ {
		reqURL := fmt.Sprintf("%s/toolkits?limit=100&page=%d", c.baseURL, page)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("x-api-key", c.apiKey)

		res, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
		res.Body.Close()
		if err != nil {
			return nil, err
		}
		if res.StatusCode >= 300 {
			return nil, fmt.Errorf("composio toolkits list failed: %s %s", res.Status, string(body))
		}

		var parsed struct {
			Items   []rawToolkit `json:"items"`
			Total   int          `json:"total"`
			HasNext bool         `json:"has_next"`
		}
		items := []rawToolkit(nil)
		if err := json.Unmarshal(body, &parsed); err == nil && parsed.Items != nil {
			items = parsed.Items
		} else {
			var arr []rawToolkit
			if err := json.Unmarshal(body, &arr); err != nil {
				return nil, err
			}
			items = arr
		}
		if len(items) == 0 {
			break
		}
		for _, item := range items {
			slug := strings.ToLower(strings.TrimSpace(item.Slug))
			if slug == "" {
				continue
			}
			name := strings.TrimSpace(item.Name)
			if name == "" {
				name = slug
			}
			logo := strings.TrimSpace(item.Logo)
			if logo == "" {
				logo = strings.TrimSpace(item.Meta.Logo)
			}
			if logo == "" {
				logo = LogoURL(slug)
			}
			out = append(out, Toolkit{Slug: slug, Name: name, Logo: logo})
		}
		if parsed.Total > 0 && len(out) >= parsed.Total {
			break
		}
		if parsed.Items != nil && !parsed.HasNext {
			break
		}
		if parsed.Items == nil {
			break
		}
	}
	return out, nil
}

func (c *Client) ResolveAuthConfigID(ctx context.Context, slug string) (string, error) {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if slug == "googlesuper" && c.googleAuthID != "" {
		return c.googleAuthID, nil
	}
	if c.apiKey == "" {
		return "", errors.New("composio api key is not configured")
	}

	getReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/auth_configs?toolkit_slug="+url.QueryEscape(slug), nil)
	if err == nil {
		getReq.Header.Set("x-api-key", c.apiKey)
		if getRes, doErr := c.http.Do(getReq); doErr == nil {
			defer getRes.Body.Close()
			if getRes.StatusCode < 300 {
				var list struct {
					Items []struct {
						ID string `json:"id"`
					} `json:"items"`
				}
				if decodeErr := json.NewDecoder(getRes.Body).Decode(&list); decodeErr == nil && len(list.Items) > 0 && list.Items[0].ID != "" {
					return list.Items[0].ID, nil
				}
			}
		}
	}

	encoded, err := json.Marshal(map[string]any{
		"toolkit": map[string]string{"slug": slug},
	})
	if err != nil {
		return "", err
	}
	postReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/auth_configs", bytes.NewReader(encoded))
	if err != nil {
		return "", err
	}
	postReq.Header.Set("x-api-key", c.apiKey)
	postReq.Header.Set("Content-Type", "application/json")
	postRes, err := c.http.Do(postReq)
	if err != nil {
		return "", err
	}
	defer postRes.Body.Close()
	if postRes.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(postRes.Body, 4096))
		return "", fmt.Errorf("composio auth config failed: %s %s", postRes.Status, string(raw))
	}
	var created struct {
		ID         string `json:"id"`
		AuthConfig struct {
			ID string `json:"id"`
		} `json:"auth_config"`
	}
	if err := json.NewDecoder(postRes.Body).Decode(&created); err != nil {
		return "", err
	}
	if created.ID != "" {
		return created.ID, nil
	}
	if created.AuthConfig.ID != "" {
		return created.AuthConfig.ID, nil
	}
	return "", errors.New("composio did not return an auth_config id")
}

func (c *Client) CreateLink(ctx context.Context, authConfigID, userID, callbackURL string) (LinkResult, error) {
	if c.apiKey == "" {
		return LinkResult{}, errors.New("composio api key is not configured")
	}
	encoded, err := json.Marshal(map[string]any{
		"auth_config_id": authConfigID,
		"user_id":        userID,
		"callback_url":   callbackURL,
	})
	if err != nil {
		return LinkResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/connected_accounts/link", bytes.NewReader(encoded))
	if err != nil {
		return LinkResult{}, err
	}
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	res, err := c.http.Do(req)
	if err != nil {
		return LinkResult{}, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return LinkResult{}, fmt.Errorf("composio connect failed: %s %s", res.Status, string(raw))
	}

	var parsed struct {
		ID                 string `json:"id"`
		ConnectedAccountID string `json:"connected_account_id"`
		RedirectURL        string `json:"redirect_url"`
	}
	if err := json.NewDecoder(res.Body).Decode(&parsed); err != nil {
		return LinkResult{}, err
	}
	if parsed.RedirectURL == "" {
		return LinkResult{}, errors.New("composio did not return a redirect_url")
	}
	accountID := parsed.ConnectedAccountID
	if accountID == "" {
		accountID = parsed.ID
	}
	return LinkResult{ConnectedAccountID: accountID, RedirectURL: parsed.RedirectURL}, nil
}

func (c *Client) WaitForActive(ctx context.Context, userID, slug, accountID string, timeout time.Duration) (bool, error) {
	if c.apiKey == "" {
		return true, nil
	}
	deadline := time.Now().Add(timeout)
	for {
		active, err := c.isAccountActive(ctx, userID, slug, accountID)
		if err == nil && active {
			return true, nil
		}
		if time.Now().After(deadline) {
			return false, err
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(1 * time.Second):
		}
	}
}

func (c *Client) isAccountActive(ctx context.Context, userID, slug, accountID string) (bool, error) {
	if accountID != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/connected_accounts/"+url.PathEscape(accountID), nil)
		if err == nil {
			req.Header.Set("x-api-key", c.apiKey)
			if res, doErr := c.http.Do(req); doErr == nil {
				defer res.Body.Close()
				if res.StatusCode < 300 {
					var acc ConnectedAccount
					if json.NewDecoder(res.Body).Decode(&acc) == nil && strings.EqualFold(acc.Status, "ACTIVE") {
						return true, nil
					}
				}
			}
		}
	}

	query := url.Values{}
	query.Set("statuses", "ACTIVE")
	if userID != "" {
		query.Set("user_ids", userID)
	}
	if slug != "" {
		query.Set("toolkit_slugs", slug)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/connected_accounts?"+query.Encode(), nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("x-api-key", c.apiKey)
	res, err := c.http.Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return false, fmt.Errorf("composio status check failed: %s", res.Status)
	}
	var list struct {
		Items []ConnectedAccount `json:"items"`
	}
	if err := json.NewDecoder(res.Body).Decode(&list); err != nil {
		return false, err
	}
	return len(list.Items) > 0, nil
}

// TriggerType is one watchable event kind from Composio.
type TriggerType struct {
	Slug           string   `json:"slug"`
	Name           string   `json:"name"`
	Toolkit        string   `json:"toolkit_slug"`
	RequiredConfig []string `json:"-"`
}

// ListTriggerTypes returns every trigger ("watcher") available for a toolkit,
// paging through Composio's triggers_types endpoint. An empty list is not an
// error; callers may fall back to provider-specific defaults.
func (c *Client) ListTriggerTypes(ctx context.Context, toolkitSlug string) ([]TriggerType, error) {
	if c.apiKey == "" {
		return nil, errors.New("composio api key is not configured")
	}
	slug := strings.ToLower(strings.TrimSpace(toolkitSlug))
	if slug == "" {
		return nil, errors.New("toolkit slug is required")
	}
	out := make([]TriggerType, 0)
	cursor := ""
	for page := 0; page < 20; page++ {
		params := url.Values{}
		params.Set("toolkit_slugs", slug)
		params.Set("limit", "100")
		if cursor != "" {
			params.Set("cursor", cursor)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/triggers_types?"+params.Encode(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("x-api-key", c.apiKey)
		res, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		raw, readErr := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		res.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if res.StatusCode >= 300 {
			return nil, fmt.Errorf("composio list trigger types failed: %s %s", res.Status, truncateString(string(raw), 4096))
		}
		var list struct {
			Items []struct {
				Slug    string `json:"slug"`
				Name    string `json:"name"`
				Toolkit struct {
					Slug string `json:"slug"`
				} `json:"toolkit"`
				Config struct {
					Required []string `json:"required"`
				} `json:"config"`
			} `json:"items"`
			NextCursor string `json:"next_cursor"`
		}
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, err
		}
		for _, item := range list.Items {
			if strings.TrimSpace(item.Slug) == "" {
				continue
			}
			out = append(out, TriggerType{
				Slug:           item.Slug,
				Name:           item.Name,
				Toolkit:        item.Toolkit.Slug,
				RequiredConfig: item.Config.Required,
			})
		}
		if strings.TrimSpace(list.NextCursor) == "" || len(list.Items) == 0 {
			break
		}
		cursor = list.NextCursor
	}
	return out, nil
}

func (c *Client) ListTools(ctx context.Context, toolkitSlug, query string) ([]ToolSpec, error) {
	if c.apiKey == "" {
		return nil, errors.New("composio api key is not configured")
	}
	slug := strings.ToLower(strings.TrimSpace(toolkitSlug))
	if slug == "" {
		return nil, errors.New("toolkit slug is required")
	}
	query = strings.TrimSpace(query)

	out := make([]ToolSpec, 0)
	cursor := ""
	for page := 0; page < 10; page++ {
		params := url.Values{}
		params.Set("toolkit_slug", slug)
		params.Set("limit", "100")
		if query != "" {
			params.Set("query", query)
		}
		if cursor != "" {
			params.Set("cursor", cursor)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/tools?"+params.Encode(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("x-api-key", c.apiKey)
		res, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		raw, readErr := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		res.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if res.StatusCode >= 300 {
			return nil, fmt.Errorf("composio list tools failed: %s %s", res.Status, truncateString(string(raw), 4096))
		}
		var list struct {
			Items []struct {
				Slug            string         `json:"slug"`
				Name            string         `json:"name"`
				Description     string         `json:"description"`
				InputParameters map[string]any `json:"input_parameters"`
			} `json:"items"`
			NextCursor string `json:"next_cursor"`
		}
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, err
		}
		for _, item := range list.Items {
			out = append(out, ToolSpec{
				Slug:            item.Slug,
				Name:            item.Name,
				Description:     truncateString(item.Description, 240),
				InputParameters: compactToolParameters(item.InputParameters),
			})
		}
		if strings.TrimSpace(list.NextCursor) == "" || len(list.Items) == 0 {
			break
		}
		cursor = list.NextCursor
	}
	return out, nil
}

func compactToolParameters(schema map[string]any) map[string]any {
	if len(schema) == 0 {
		return nil
	}
	out := map[string]any{}
	if props, ok := schema["properties"].(map[string]any); ok {
		compact := make(map[string]any, len(props))
		for name, raw := range props {
			spec, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			compact[name] = compactSchemaNode(spec)
		}
		out["properties"] = compact
	}
	if required, ok := schema["required"]; ok {
		out["required"] = required
	}
	return out
}

func compactSchemaNode(spec map[string]any) map[string]any {
	field := map[string]any{}
	for _, key := range []string{"type", "enum"} {
		if value, ok := spec[key]; ok {
			field[key] = value
		}
	}
	if props, ok := spec["properties"].(map[string]any); ok {
		compact := make(map[string]any, len(props))
		for name, raw := range props {
			child, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			compact[name] = compactSchemaNode(child)
		}
		field["properties"] = compact
	}
	if items, ok := spec["items"].(map[string]any); ok {
		field["items"] = compactSchemaNode(items)
	}
	if required, ok := spec["required"]; ok {
		field["required"] = required
	}
	if len(field) == 0 {
		return spec
	}
	return field
}

func firstNonEmptyStr(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func truncateString(value string, max int) string {	if max <= 0 || len(value) <= max {
		return value
	}
	// Cut on a UTF-8 boundary; never emit invalid UTF-8.
	for max > 0 && !utf8.RuneStart(value[max]) {
		max--
	}
	return value[:max] + "..."
}

func (c *Client) ExecuteTool(ctx context.Context, toolSlug, userID string, arguments map[string]any) (string, error) {
	if c.apiKey == "" {
		return "", errors.New("composio api key is not configured")
	}
	if arguments == nil {
		arguments = map[string]any{}
	}
	encoded, err := json.Marshal(map[string]any{
		"user_id":   userID,
		"arguments": arguments,
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/tools/execute/"+url.PathEscape(toolSlug), bytes.NewReader(encoded))
	if err != nil {
		return "", err
	}
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	res, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	const maxToolResponseBytes = 4 << 20
	raw, _ := io.ReadAll(io.LimitReader(res.Body, maxToolResponseBytes+1))
	if res.StatusCode >= 300 {
		return "", fmt.Errorf("composio execute failed: %s %s", res.Status, truncateString(string(raw), 4096))
	}
	if len(raw) > maxToolResponseBytes {
		return "", fmt.Errorf("composio response exceeded %d bytes; narrow the request (for Gmail, lower max_results or add a query)", maxToolResponseBytes)
	}
	return string(raw), nil
}

// WebhookSubscription is the project-level outbound delivery subscription.
// Composio POSTs every trigger event to its webhook_url; exactly one
// subscription exists per project and its secret signs every delivery.
type WebhookSubscription struct {
	ID         string `json:"id"`
	WebhookURL string `json:"webhook_url"`
	Secret     string `json:"secret"`
}

// GetWebhookSubscription returns the project's outbound subscription, or a
// zero value when none exists.
func (c *Client) GetWebhookSubscription(ctx context.Context) (WebhookSubscription, error) {
	if c.apiKey == "" {
		return WebhookSubscription{}, errors.New("composio api key is not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/webhook_subscriptions", nil)
	if err != nil {
		return WebhookSubscription{}, err
	}
	req.Header.Set("x-api-key", c.apiKey)
	res, err := c.http.Do(req)
	if err != nil {
		return WebhookSubscription{}, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return WebhookSubscription{}, fmt.Errorf("composio webhook subscription lookup failed: %s %s", res.Status, truncateString(string(raw), 512))
	}
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 256<<10))
	var list struct {
		Items []WebhookSubscription `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		// Some responses return the subscription object directly.
		var single WebhookSubscription
		if err2 := json.Unmarshal(raw, &single); err2 == nil && single.WebhookURL != "" {
			return single, nil
		}
		return WebhookSubscription{}, err
	}
	if len(list.Items) == 0 {
		return WebhookSubscription{}, nil
	}
	return list.Items[0], nil
}

// EnsureWebhookSubscription makes the project deliver trigger events to
// webhookURL, creating the subscription when missing and updating it when the
// URL changed. The returned secret signs every delivery.
func (c *Client) EnsureWebhookSubscription(ctx context.Context, webhookURL string) (string, error) {
	if c.apiKey == "" {
		return "", errors.New("composio api key is not configured")
	}
	if strings.TrimSpace(webhookURL) == "" {
		return "", errors.New("webhook url is required")
	}

	existing, err := c.GetWebhookSubscription(ctx)
	if err != nil {
		return "", err
	}

	if existing.ID != "" {
		if strings.TrimRight(existing.WebhookURL, "/") == strings.TrimRight(webhookURL, "/") {
			return existing.Secret, nil
		}
		encoded, err := json.Marshal(map[string]any{"webhook_url": webhookURL})
		if err != nil {
			return "", err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPatch, c.baseURL+"/webhook_subscriptions/"+url.PathEscape(existing.ID), bytes.NewReader(encoded))
		if err != nil {
			return "", err
		}
		req.Header.Set("x-api-key", c.apiKey)
		req.Header.Set("Content-Type", "application/json")
		res, err := c.http.Do(req)
		if err != nil {
			return "", err
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		if res.StatusCode >= 300 {
			return "", fmt.Errorf("composio webhook subscription update failed: %s %s", res.Status, truncateString(string(raw), 512))
		}
		var updated WebhookSubscription
		if err := json.Unmarshal(raw, &updated); err != nil {
			return "", err
		}
		return updated.Secret, nil
	}

	encoded, err := json.Marshal(map[string]any{
		"webhook_url":    webhookURL,
		"enabled_events": []string{"composio.trigger.message"},
		"version":        "V3",
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/webhook_subscriptions", bytes.NewReader(encoded))
	if err != nil {
		return "", err
	}
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	if res.StatusCode >= 300 {
		return "", fmt.Errorf("composio webhook subscription create failed: %s %s", res.Status, truncateString(string(raw), 512))
	}
	var created WebhookSubscription
	if err := json.Unmarshal(raw, &created); err != nil {
		return "", err
	}
	return created.Secret, nil
}

// UpsertTriggerInstance creates or updates the trigger instance for a slug
// on the user's connected account (idempotent). Delivery itself is governed
// by the project webhook subscription, not the trigger config.
func (c *Client) UpsertTriggerInstance(ctx context.Context, triggerSlug, connectedAccountID, userID string, config map[string]any) (string, error) {
	if c.apiKey == "" {
		return "", errors.New("composio api key is not configured")
	}
	if config == nil {
		config = map[string]any{}
	}
	body := map[string]any{
		"user_id":        userID,
		"trigger_config": config,
	}
	if connectedAccountID != "" {
		body["connected_account_id"] = connectedAccountID
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	endpoint := fmt.Sprintf("%s/trigger_instances/%s/upsert", c.baseURL, url.PathEscape(triggerSlug))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return "", err
	}
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	res, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	if res.StatusCode >= 300 {
		return "", fmt.Errorf("composio trigger upsert failed: %s %s", res.Status, truncateString(string(raw), 512))
	}
	var parsed struct {
		ID        string `json:"id"`
		TriggerID string `json:"trigger_id"`
	}
	if json.Unmarshal(raw, &parsed) == nil {
		if parsed.TriggerID != "" {
			return parsed.TriggerID, nil
		}
		return parsed.ID, nil
	}
	return "", nil
}

// ActiveTriggerInstance is one live trigger instance in the project.
type ActiveTriggerInstance struct {
	TriggerID          string `json:"trigger_id"`
	TriggerSlug        string `json:"trigger_slug"`
	ConnectedAccountID string `json:"connected_account_id"`
}

// ListActiveTriggerInstances returns every live trigger instance in the
// project so reconcilers only register what is actually missing.
func (c *Client) ListActiveTriggerInstances(ctx context.Context) ([]ActiveTriggerInstance, error) {
	if c.apiKey == "" {
		return nil, errors.New("composio api key is not configured")
	}
	out := make([]ActiveTriggerInstance, 0)
	cursor := ""
	for page := 0; page < 10; page++ {
		params := url.Values{}
		params.Set("limit", "100")
		if cursor != "" {
			params.Set("cursor", cursor)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/trigger_instances/active?"+params.Encode(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("x-api-key", c.apiKey)
		res, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		raw, readErr := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		res.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if res.StatusCode >= 300 {
			return nil, fmt.Errorf("composio list active triggers failed: %s %s", res.Status, truncateString(string(raw), 512))
		}
		var list struct {
			Items []struct {
				ID                string `json:"id"`
				TriggerID         string `json:"trigger_id"`
				TriggerSlug       string `json:"trigger_slug"`
				ConnectedAccount  string `json:"connected_account_id"`
				ConnectedAccountN struct {
					ID string `json:"id"`
				} `json:"connected_account"`
			} `json:"items"`
			NextCursor string `json:"next_cursor"`
		}
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, err
		}
		for _, item := range list.Items {
			slug := item.TriggerSlug
			account := item.ConnectedAccount
			if account == "" {
				account = item.ConnectedAccountN.ID
			}
			out = append(out, ActiveTriggerInstance{
				TriggerID:          firstNonEmptyStr(item.TriggerID, item.ID),
				TriggerSlug:        slug,
				ConnectedAccountID: account,
			})
		}
		if strings.TrimSpace(list.NextCursor) == "" || len(list.Items) == 0 {
			break
		}
		cursor = list.NextCursor
	}
	return out, nil
}
