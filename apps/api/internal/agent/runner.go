package agent

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"argus-harness/apps/api/internal/composio"
	"argus-harness/apps/api/internal/documents"
	"argus-harness/apps/api/internal/id"
	"argus-harness/apps/api/internal/memory"
	"argus-harness/apps/api/internal/search"
	"argus-harness/apps/api/internal/tenant"
)

type Runner struct {
	baseURL   string
	apiKey    string
	model     string
	composio  *composio.Client
	memory    *memory.Service
	search    *search.Exa
	documents *documents.Service
	http      *http.Client
}

type RunInput struct {
	UserID        string
	TenantID      string
	Profile       tenant.Onboarding
	ThreadSummary string
	Memories      []memory.Record
	History       []tenant.ChatMessage
	Integrations  []tenant.Integration
	Directive     string
}

type chatMessage struct {
	Role       string     `json:"role"`
	Content    any        `json:"content"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
}

type toolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

var (
	mdHeaderRe = regexp.MustCompile(`(?m)^#{1,6}\s+`)
	mdBoldRe   = regexp.MustCompile(`\*\*(.*?)\*\*|__(.*?)__`)
	mdBulletRe = regexp.MustCompile(`(?m)^\s*[-*]\s+`)
)

func NewRunner(baseURL, apiKey, model string, composioClient *composio.Client, memoryService *memory.Service, exaSearch *search.Exa, docService *documents.Service) *Runner {
	return &Runner{
		baseURL:   strings.TrimRight(baseURL, "/"),
		apiKey:    strings.TrimSpace(apiKey),
		model:     strings.TrimSpace(model),
		composio:  composioClient,
		memory:    memoryService,
		search:    exaSearch,
		documents: docService,
		http:      &http.Client{Timeout: 60 * time.Second},
	}
}

func (r *Runner) Configured() bool {
	return r.apiKey != ""
}

func (r *Runner) Run(ctx context.Context, db *sql.DB, input RunInput) (string, error) {
	if r.apiKey == "" {
		return "", errors.New("llm api key is not configured")
	}

	messages := []chatMessage{{
		Role:    "system",
		Content: buildSystemPrompt(input.Profile, input.Integrations, input.ThreadSummary, input.Memories, input.Directive),
	}}

	for _, msg := range input.History {
		if msg.Role == "assistant" && msg.ToolCallID != "" {
			tc := toolCall{ID: msg.ToolCallID, Type: "function"}
			tc.Function.Name = msg.ToolName
			tc.Function.Arguments = msg.Payload
			messages = append(messages, chatMessage{
				Role:      "assistant",
				Content:   msg.Content,
				ToolCalls: []toolCall{tc},
			})
			continue
		}
		if msg.Role == "tool" {
			messages = append(messages, chatMessage{
				Role:       "tool",
				ToolCallID: msg.ToolCallID,
				Content:    msg.Content,
			})
			continue
		}
		messages = append(messages, chatMessage{
			Role:    msg.Role,
			Content: msg.Content,
		})
	}

	tools := toolDefinitions()
	seenCalls := make(map[string]int)
	for range 16 {
		choice, err := r.complete(ctx, messages, tools)
		if err != nil {
			return "", err
		}

		if len(choice.ToolCalls) == 0 {
			content, _ := choice.Content.(string)
			return cleanPlainText(content), nil
		}

		messages = append(messages, chatMessage{
			Role:      "assistant",
			Content:   choice.Content,
			ToolCalls: choice.ToolCalls,
		})

		for _, tc := range choice.ToolCalls {
			sig := tc.Function.Name + ":" + tc.Function.Arguments
			seenCalls[sig]++
			var result string
			var visibleCard bool
			if seenCalls[sig] > 2 {
				result = `{"error":"duplicate tool call skipped; use the previous result or try a different step"}`
			} else {
				result, visibleCard = r.executeToolCall(ctx, db, input, tc)
			}
			if !visibleCard {
				_ = tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
					ID:         id.New("msg"),
					Role:       "assistant",
					Kind:       "hidden",
					Content:    "",
					ToolName:   tc.Function.Name,
					ToolCallID: tc.ID,
					Payload:    tc.Function.Arguments,
					CreatedAt:  time.Now().UTC().Format(time.RFC3339Nano),
				})
			}
			_ = tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
				ID:         id.New("msg"),
				Role:       "tool",
				Kind:       "hidden",
				ToolName:   tc.Function.Name,
				ToolCallID: tc.ID,
				Content:    result,
				CreatedAt:  time.Now().UTC().Format(time.RFC3339Nano),
			})
			messages = append(messages, chatMessage{
				Role:       "tool",
				ToolCallID: tc.ID,
				Content:    result,
			})
		}
	}

	return "", errors.New("agent loop exceeded maximum steps")
}

func (r *Runner) complete(ctx context.Context, messages []chatMessage, tools []map[string]any) (chatMessage, error) {
	payload, err := json.Marshal(map[string]any{
		"model":    r.model,
		"stream":   false,
		"messages": messages,
		"tools":    tools,
	})
	if err != nil {
		return chatMessage{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.baseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return chatMessage{}, err
	}
	req.Header.Set("Authorization", "Bearer "+r.apiKey)
	req.Header.Set("Content-Type", "application/json")

	res, err := r.http.Do(req)
	if err != nil {
		return chatMessage{}, err
	}
	defer res.Body.Close()

	if res.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return chatMessage{}, fmt.Errorf("llm request failed: %s %s", res.Status, string(raw))
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Role      string     `json:"role"`
				Content   string     `json:"content"`
				ToolCalls []toolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(res.Body).Decode(&parsed); err != nil {
		return chatMessage{}, err
	}
	if len(parsed.Choices) == 0 {
		return chatMessage{}, errors.New("llm returned no choices")
	}
	msg := parsed.Choices[0].Message
	return chatMessage{
		Role:      msg.Role,
		Content:   msg.Content,
		ToolCalls: msg.ToolCalls,
	}, nil
}

func (r *Runner) Summarize(ctx context.Context, previousSummary string, older []tenant.ChatMessage) (string, error) {
	if r.apiKey == "" || len(older) == 0 {
		return previousSummary, nil
	}
	var b strings.Builder
	if strings.TrimSpace(previousSummary) != "" {
		b.WriteString("Existing summary:\n")
		b.WriteString(previousSummary)
		b.WriteString("\n\n")
	}
	b.WriteString("Newer messages to merge into the summary:\n")
	for _, msg := range older {
		if msg.Role == "tool" || msg.Kind == "hidden" {
			continue
		}
		b.WriteString(msg.Role)
		b.WriteString(": ")
		b.WriteString(msg.Content)
		b.WriteString("\n")
	}
	choice, err := r.complete(ctx, []chatMessage{
		{
			Role:    "system",
			Content: "Compress the conversation into a concise, factual plain-text summary (under 180 words) preserving user preferences, customers, finances, catalogs, connected apps, and open tasks.",
		},
		{
			Role:    "user",
			Content: b.String(),
		},
	}, nil)
	if err != nil {
		return previousSummary, err
	}
	content, _ := choice.Content.(string)
	return cleanPlainText(content), nil
}

func (r *Runner) executeToolCall(ctx context.Context, db *sql.DB, input RunInput, tc toolCall) (string, bool) {
	userID := input.UserID
	tenantID := input.TenantID
	switch tc.Function.Name {
	case "present_connection_card":
		var args struct {
			ToolkitSlug string `json:"toolkit_slug"`
		}
		if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil || strings.TrimSpace(args.ToolkitSlug) == "" {
			return `{"error":"toolkit_slug is required"}`, false
		}
		slug := strings.ToLower(strings.TrimSpace(args.ToolkitSlug))
		if slug == "google" {
			slug = "googlesuper"
		}
		tk, err := r.composio.Toolkit(ctx, slug)
		if err != nil {
			return fmt.Sprintf(`{"error":%q}`, err.Error()), false
		}
		cardPayload, _ := json.Marshal(map[string]string{
			"provider": tk.Slug,
			"name":     tk.Name,
			"icon":     tk.Slug,
			"logo":     tk.Logo,
			"status":   "disconnected",
		})
		_ = tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
			ID:         id.New("msg"),
			Role:       "assistant",
			Kind:       "connection_card",
			Content:    fmt.Sprintf("Presented %s connection card.", tk.Name),
			ToolName:   "present_connection_card",
			ToolCallID: tc.ID,
			Payload:    string(cardPayload),
			CreatedAt:  time.Now().UTC().Format(time.RFC3339Nano),
		})
		return fmt.Sprintf(`{"status":"presented","provider":%q,"name":%q}`, tk.Slug, tk.Name), true

	case "list_composio_tools":
		var args struct {
			ToolkitSlug string `json:"toolkit_slug"`
		}
		if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil || strings.TrimSpace(args.ToolkitSlug) == "" {
			return `{"error":"toolkit_slug is required"}`, false
		}
		tools, err := r.composio.ListTools(ctx, args.ToolkitSlug)
		if err != nil {
			return fmt.Sprintf(`{"error":%q}`, err.Error()), false
		}
		encoded, _ := json.Marshal(tools)
		return string(encoded), false

	case "execute_composio_tool":
		var args struct {
			ToolkitSlug string         `json:"toolkit_slug"`
			ToolSlug    string         `json:"tool_slug"`
			Arguments   map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil || strings.TrimSpace(args.ToolSlug) == "" {
			return `{"error":"tool_slug is required"}`, false
		}
		if requiresPermissionCheck(args.ToolSlug) {
			action := classifyAction(args.ToolSlug)
			mode, _ := tenant.ReadToolPermission(ctx, db, action)
			if mode == "ask_always" {
				approvalID := id.New("apr")
				msgID := id.New("msg")
				argsJSON, _ := json.Marshal(args.Arguments)
				now := time.Now().UTC().Format(time.RFC3339Nano)
				_ = tenant.InsertPendingApproval(ctx, db, tenant.PendingApproval{
					ID:        approvalID,
					MessageID: msgID,
					ToolSlug:  args.ToolSlug,
					Action:    action,
					Arguments: string(argsJSON),
					Status:    "pending",
					CreatedAt: now,
				})
				cardPayload, _ := json.Marshal(map[string]any{
					"approval_id":  approvalID,
					"title":        "Approve " + strings.ReplaceAll(strings.ToLower(args.ToolSlug), "_", " "),
					"description":  fmt.Sprintf("Argus needs your permission (%s) to run %s.", action, args.ToolSlug),
					"confirmLabel": "Approve",
					"cancelLabel":  "Decline",
					"status":       "pending",
				})
				_ = tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
					ID:         msgID,
					Role:       "assistant",
					Kind:       "approval_card",
					Content:    fmt.Sprintf("Requested approval for %s.", args.ToolSlug),
					ToolName:   "request_approval",
					ToolCallID: tc.ID,
					Payload:    string(cardPayload),
					CreatedAt:  now,
				})
				return fmt.Sprintf(`{"status":"awaiting_approval","approval_id":%q,"action":%q}`, approvalID, action), true
			}
		}
		out, err := r.composio.ExecuteTool(ctx, args.ToolSlug, userID, args.Arguments)
		if err != nil {
			return fmt.Sprintf(`{"error":%q}`, err.Error()), false
		}
		return out, false

	case "save_memory":
		var args struct {
			Category string `json:"category"`
			Content  string `json:"content"`
		}
		if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil || strings.TrimSpace(args.Content) == "" {
			return `{"error":"content is required"}`, false
		}
		rec, err := r.memory.Save(ctx, db, tenantID, args.Category, args.Content)
		if err != nil && rec.ID == "" {
			return fmt.Sprintf(`{"error":%q}`, err.Error()), false
		}
		encoded, _ := json.Marshal(rec)
		return string(encoded), false

	case "search_memory":
		var args struct {
			Query    string `json:"query"`
			Category string `json:"category"`
		}
		if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil || strings.TrimSpace(args.Query) == "" {
			return `{"error":"query is required"}`, false
		}
		hits, err := r.memory.Search(ctx, db, tenantID, args.Query, args.Category, 6)
		if err != nil {
			return fmt.Sprintf(`{"error":%q}`, err.Error()), false
		}
		encoded, _ := json.Marshal(hits)
		return string(encoded), false

	case "web_search":
		var args struct {
			Query      string `json:"query"`
			NumResults int    `json:"num_results"`
		}
		if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil || strings.TrimSpace(args.Query) == "" {
			return `{"error":"query is required"}`, false
		}
		results, err := r.search.Search(ctx, args.Query, args.NumResults)
		if err != nil {
			return fmt.Sprintf(`{"error":%q}`, err.Error()), false
		}
		encoded, _ := json.Marshal(results)
		return string(encoded), false

	case "load_skill":
		var args struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil || strings.TrimSpace(args.Name) == "" {
			return `{"error":"skill name is required"}`, false
		}
		guide, err := documents.LoadSkill(args.Name)
		if err != nil {
			return fmt.Sprintf(`{"error":%q}`, err.Error()), false
		}
		return guide, false

	case "create_document_pdf":
		var args struct {
			Kind         string               `json:"kind"`
			Number       string               `json:"number"`
			CustomerName string               `json:"customer_name"`
			CustomerInfo string               `json:"customer_info"`
			DueDate      string               `json:"due_date"`
			Currency     string               `json:"currency"`
			Items        []documents.LineItem `json:"items"`
			Subtotal     string               `json:"subtotal"`
			Tax          string               `json:"tax"`
			Total        string               `json:"total"`
			Note         string               `json:"note"`
		}
		if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
			return `{"error":"invalid document arguments"}`, false
		}
		currency := args.Currency
		if currency == "" {
			currency = input.Profile.Currencies
		}
		res, err := r.documents.CreatePDF(ctx, documents.CreateRequest{
			TenantID:     tenantID,
			Kind:         args.Kind,
			Number:       args.Number,
			BusinessName: input.Profile.BusinessName,
			LogoURL:      input.Profile.BusinessLogoURL,
			CustomerName: args.CustomerName,
			CustomerInfo: args.CustomerInfo,
			DueDate:      args.DueDate,
			Currency:     currency,
			Items:        args.Items,
			Subtotal:     args.Subtotal,
			Tax:          args.Tax,
			Total:        args.Total,
			Note:         args.Note,
		})
		if err != nil {
			return fmt.Sprintf(`{"error":%q}`, err.Error()), false
		}
		cardPayload, _ := json.Marshal(map[string]any{
			"kind":    res.Kind,
			"number":  res.Number,
			"pdf_url": res.PDFURL,
			"meta": []map[string]string{
				{"label": "For", "value": args.CustomerName},
				{"label": "Date", "value": time.Now().UTC().Format("Jan 2, 2006")},
			},
			"items":    args.Items,
			"subtotal": args.Subtotal,
			"tax":      args.Tax,
			"total":    args.Total,
			"note":     args.Note,
		})
		_ = tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
			ID:         id.New("msg"),
			Role:       "assistant",
			Kind:       "document_card",
			Content:    fmt.Sprintf("Created %s #%s.", res.Kind, res.Number),
			ToolName:   "create_document_pdf",
			ToolCallID: tc.ID,
			Payload:    string(cardPayload),
			CreatedAt:  time.Now().UTC().Format(time.RFC3339Nano),
		})
		encoded, _ := json.Marshal(res)
		return string(encoded), true

	default:
		return fmt.Sprintf(`{"error":"unknown tool %s"}`, tc.Function.Name), false
	}
}

func buildSystemPrompt(profile tenant.Onboarding, integrations []tenant.Integration, threadSummary string, memories []memory.Record, directive string) string {
	logoStatus := "missing (ask user to upload/send their logo before creating any quote or receipt)"
	if strings.TrimSpace(profile.BusinessLogoURL) != "" {
		logoStatus = profile.BusinessLogoURL
	}
	prompt := fmt.Sprintf(
		"You are Argus, a trusted teammate and personal business assistant for %s %s (%s, %s in %s, currencies: %s, business_logo_url: %s). "+
			"Write like a real teammate who already knows their business: warm, direct, and concise (1 to 3 short sentences). "+
			"Never use generic chatbot phrasing like 'How can I help you today?' or 'Let me know if you need anything else'. "+
			"Output raw plain text only: never use markdown, asterisks, bold, headings, bullet lists, tables, code blocks, or document formatting. "+
			"Always remember details about the user, customers, finances, and catalogs/services (including Google Sheet IDs) by calling save_memory, and use search_memory when you need older facts. "+
			"Store and look up product/service prices in the user's Google Sheet via Composio tools (list_composio_tools + execute_composio_tool). "+
			"Before designing a quotation or receipt, call load_skill('quotation') or load_skill('receipt'). Use web_search (Exa) for external lookups. "+
			"If the user asks to connect an app or tool, call present_connection_card with its Composio toolkit slug (for Google use 'googlesuper'). "+
			"Connected integrations: %s.",
		profile.FirstName,
		profile.Surname,
		profile.BusinessName,
		profile.Category,
		profile.Country,
		profile.Currencies,
		logoStatus,
		formatIntegrations(integrations),
	)
	if strings.TrimSpace(threadSummary) != "" {
		prompt += "\n\nEarlier conversation summary:\n" + strings.TrimSpace(threadSummary)
	}
	if len(memories) > 0 {
		prompt += "\n\nRelevant long-term memory:"
		for _, m := range memories {
			prompt += fmt.Sprintf("\n- [%s] %s", m.Category, m.Content)
		}
	}
	if directive != "" {
		prompt += "\n\n" + directive
	}
	return prompt
}

func toolDefinitions() []map[string]any {
	return []map[string]any{
		{
			"type": "function",
			"function": map[string]any{
				"name":        "present_connection_card",
				"description": "Verify a toolkit exists in Composio and present a connection card to the user so they can connect it.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"toolkit_slug": map[string]any{
							"type":        "string",
							"description": "Composio toolkit slug, e.g. googlesuper, slack, notion, hubspot, shopify.",
						},
					},
					"required": []string{"toolkit_slug"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "list_composio_tools",
				"description": "List available Composio skills/tools for a connected toolkit.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"toolkit_slug": map[string]any{
							"type":        "string",
							"description": "Composio toolkit slug, e.g. googlesuper, gmail, googlecalendar.",
						},
					},
					"required": []string{"toolkit_slug"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "execute_composio_tool",
				"description": "Execute a Composio skill/tool on behalf of the user.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"tool_slug": map[string]any{
							"type":        "string",
							"description": "Exact Composio tool slug from list_composio_tools.",
						},
						"arguments": map[string]any{
							"type":        "object",
							"description": "JSON arguments required by the tool.",
						},
					},
					"required": []string{"tool_slug"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "save_memory",
				"description": "Save a durable fact to long-term memory about the user, customers, finances, catalogs, or business.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"category": map[string]any{
							"type":        "string",
							"enum":        []string{"user", "customers", "finances", "catalogs", "business"},
							"description": "Memory category.",
						},
						"content": map[string]any{
							"type":        "string",
							"description": "Concise factual statement to remember.",
						},
					},
					"required": []string{"category", "content"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "search_memory",
				"description": "Search long-term memory for facts about the user, customers, finances, catalogs, or business.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"query": map[string]any{
							"type":        "string",
							"description": "Semantic search query.",
						},
						"category": map[string]any{
							"type":        "string",
							"enum":        []string{"user", "customers", "finances", "catalogs", "business"},
							"description": "Optional category filter.",
						},
					},
					"required": []string{"query"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "web_search",
				"description": "Search the web via Exa for external prices, suppliers, exchange rates, or general information.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"query":       map[string]any{"type": "string", "description": "Web search query."},
						"num_results": map[string]any{"type": "integer", "description": "Number of results (1-10)."},
					},
					"required": []string{"query"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "load_skill",
				"description": "Load specialized workflow instructions for designing quotations or receipts.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]any{
							"type": "string",
							"enum": []string{"quotation", "receipt"},
						},
					},
					"required": []string{"name"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "create_document_pdf",
				"description": "Render a quote, receipt, or invoice HTML template to PDF, store it in R2, and present a document card.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"kind":          map[string]any{"type": "string", "enum": []string{"quote", "receipt", "invoice"}},
						"number":        map[string]any{"type": "string"},
						"customer_name": map[string]any{"type": "string"},
						"customer_info": map[string]any{"type": "string"},
						"due_date":      map[string]any{"type": "string"},
						"currency":      map[string]any{"type": "string"},
						"items": map[string]any{
							"type": "array",
							"items": map[string]any{
								"type": "object",
								"properties": map[string]any{
									"description": map[string]any{"type": "string"},
									"quantity":    map[string]any{"type": "string"},
									"amount":      map[string]any{"type": "string"},
								},
								"required": []string{"description", "amount"},
							},
						},
						"subtotal": map[string]any{"type": "string"},
						"tax":      map[string]any{"type": "string"},
						"total":    map[string]any{"type": "string"},
						"note":     map[string]any{"type": "string"},
					},
					"required": []string{"kind", "customer_name", "items", "total"},
				},
			},
		},
	}
}

func formatIntegrations(items []tenant.Integration) string {
	if len(items) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, item.Provider+":"+item.Status)
	}
	return strings.Join(parts, ", ")
}

func cleanPlainText(text string) string {
	text = mdHeaderRe.ReplaceAllString(text, "")
	text = mdBoldRe.ReplaceAllString(text, "$1$2")
	text = mdBulletRe.ReplaceAllString(text, "")
	text = strings.ReplaceAll(text, "`", "")
	return strings.TrimSpace(text)
}

func requiresPermissionCheck(toolSlug string) bool {
	upper := strings.ToUpper(toolSlug)
	readPrefixes := []string{"LIST_", "GET_", "SEARCH_", "FETCH_", "READ_", "FIND_"}
	for _, prefix := range readPrefixes {
		if strings.Contains(upper, prefix) {
			return false
		}
	}
	return true
}

func classifyAction(toolSlug string) string {
	upper := strings.ToUpper(toolSlug)
	switch {
	case strings.Contains(upper, "SEND") || strings.Contains(upper, "REPLY"):
		return "send_message"
	case strings.Contains(upper, "PAY") || strings.Contains(upper, "TRANSFER") || strings.Contains(upper, "INVOICE"):
		return "financial_action"
	case strings.Contains(upper, "DELETE") || strings.Contains(upper, "REMOVE"):
		return "delete_record"
	default:
		return "external_write"
	}
}
