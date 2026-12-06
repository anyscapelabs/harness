package composio

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func gmailPayload(body string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(body))
}

func TestCompactEmailToolResultDecodesBody(t *testing.T) {
	raw := `{"messages":[{"id":"m1","threadId":"t1","subject":"Invoice","from":{"name":"Ada","address":"ada@example.com"},"to":[{"address":"owner@example.com"}],"snippet":"short","payload":{"mimeType":"multipart/alternative","parts":[{"mimeType":"text/plain","body":{"data":"` + gmailPayload("Hello from the plain body.") + `"}},{"mimeType":"text/html","body":{"data":"` + gmailPayload("<p>Hello from the html body</p>") + `"}}]}}],"nextPageToken":"CUR"}`
	out := CompactEmailToolResult("GMAIL_FETCH_EMAILS", raw, 1<<20)
	var parsed struct {
		Messages []struct {
			ID      string `json:"id"`
			From    string `json:"from"`
			To      string `json:"to"`
			Subject string `json:"subject"`
			Body    string `json:"body"`
			Payload any    `json:"payload"`
		} `json:"messages"`
		NextPageToken string `json:"nextPageToken"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("compacted output is not valid JSON: %v", err)
	}
	if len(parsed.Messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(parsed.Messages))
	}
	msg := parsed.Messages[0]
	if msg.Body != "Hello from the plain body." {
		t.Fatalf("plain body not decoded: %q", msg.Body)
	}
	if msg.Payload != nil {
		t.Fatalf("payload tree was not dropped")
	}
	if msg.From != "Ada <ada@example.com>" {
		t.Fatalf("from not normalized: %q", msg.From)
	}
	if msg.To != "owner@example.com" {
		t.Fatalf("to not normalized: %q", msg.To)
	}
	if parsed.NextPageToken != "CUR" {
		t.Fatalf("pagination token lost")
	}
}

func TestCompactEmailToolResultDropsWholeMessagesWhenOverBudget(t *testing.T) {
	entries := make([]string, 0, 40)
	for i := 0; i < 40; i++ {
		entries = append(entries, `{"id":"m`+strings.Repeat("x", 100)+`","subject":"s`+strings.Repeat("y", 5000)+`","snippet":"keep"}`)
	}
	raw := `{"messages":[` + strings.Join(entries, ",") + `]}`
	out := CompactEmailToolResult("GMAIL_FETCH_EMAILS", raw, 64<<10)
	if len(out) > 64<<10 {
		t.Fatalf("compacted output exceeds budget: %d", len(out))
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	list, ok := parsed["messages"].([]any)
	if !ok || len(list) == 0 || len(list) >= 40 {
		t.Fatalf("expected a partial, non-empty message list, got %d", len(list))
	}
	if parsed["_argus_truncated"] == nil {
		t.Fatalf("missing dropped-message metadata")
	}
	// Every kept message must stay complete (subject untouched).
	for _, item := range list {
		m := item.(map[string]any)
		subject, _ := m["subject"].(string)
		if !strings.HasPrefix(subject, "s") || len(subject) != 5001 {
			t.Fatalf("kept message was mangled: %d bytes", len(subject))
		}
	}
}

func TestCompactEmailToolResultPassesThroughNonEmails(t *testing.T) {
	raw := `{"ok":true,"items":[1,2,3]}`
	if out := CompactEmailToolResult("SHEET_UPDATE_ROW", raw, 64<<10); out != raw {
		t.Fatalf("non-email tool result was changed")
	}
	if out := CompactEmailToolResult("GMAIL_FETCH_EMAILS", raw, 64<<10); out != raw {
		t.Fatalf("email result without messages was changed")
	}
}

func TestIsEmailReadTool(t *testing.T) {
	cases := map[string]bool{
		"GMAIL_FETCH_EMAILS":     true,
		"GMAIL_GET_MESSAGE":      true,
		"GOOGLESUPER_LIST_EMAIL": true,
		"SHEET_FETCH_ROWS":       false,
		"GMAIL_SEND_EMAIL":       false,
	}
	for slug, want := range cases {
		if got := IsEmailReadTool(slug); got != want {
			t.Fatalf("IsEmailReadTool(%q) = %v, want %v", slug, got, want)
		}
	}
}
