package agent

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCapToolResultShortUnchanged(t *testing.T) {
	in := `{"ok":true}`
	if got := capToolResult(in); got != in {
		t.Fatalf("short result changed: %q", got)
	}
}

func TestCapToolResultRawUTF8Safe(t *testing.T) {
	// Multi-byte runes near the cut boundary must not produce invalid UTF-8.
	in := strings.Repeat("a", maxToolResultBytes-1) + "€" + strings.Repeat("b", 100)
	out := capToolResult(in)
	if !utf8.ValidString(out) {
		t.Fatalf("output is not valid UTF-8")
	}
	if len(out) > maxToolResultBytes {
		t.Fatalf("output exceeds budget: %d", len(out))
	}
	if !strings.Contains(out, truncatedKey) {
		t.Fatalf("missing truncation marker: %q", out[len(out)-80:])
	}
	// And it must still be valid JSON (envelope), not a raw slice.
	if !json.Valid([]byte(out)) {
		t.Fatalf("raw truncated output is not valid JSON")
	}
}

func TestCapToolResultJSONStaysParseable(t *testing.T) {
	// Large JSON object with a big array: structural shrinking keeps valid JSON.
	items := make([]map[string]any, 0, 5000)
	for i := 0; i < 5000; i++ {
		items = append(items, map[string]any{"id": i, "name": strings.Repeat("x", 50)})
	}
	raw, _ := json.Marshal(map[string]any{"messages": items, "total": 5000})
	out := capToolResult(string(raw))
	if len(out) > maxToolResultBytes {
		t.Fatalf("pruned JSON exceeds budget: %d", len(out))
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("pruned output is not valid JSON: %v", err)
	}
	meta, ok := parsed[truncatedKey].(map[string]any)
	if !ok {
		t.Fatalf("missing %s metadata", truncatedKey)
	}
	if meta["original_bytes"].(float64) <= float64(len(out)) {
		t.Fatalf("original_bytes not recorded correctly: %v", meta)
	}
	if msgs, ok := parsed["messages"].([]any); ok && len(msgs) >= 5000 {
		t.Fatalf("array was not shrunk: %d", len(msgs))
	}
}

func TestCapToolResultTopLevelArray(t *testing.T) {
	items := make([]string, 0, 20000)
	for i := 0; i < 20000; i++ {
		items = append(items, strings.Repeat("y", 20))
	}
	raw, _ := json.Marshal(items)
	out := capToolResult(string(raw))
	if !json.Valid([]byte(out)) {
		t.Fatalf("top-level array truncated output invalid JSON")
	}
	if len(out) > maxToolResultBytes {
		t.Fatalf("exceeds budget: %d", len(out))
	}
}

func TestCapToolResultBrokenJSONWrapped(t *testing.T) {
	// Looks like JSON but is cut; must not emit broken JSON.
	in := `{"a":[1,2,3,` + strings.Repeat("4,", maxToolResultBytes)
	out := capToolResult(in)
	if !json.Valid([]byte(out)) {
		t.Fatalf("broken JSON not wrapped in valid envelope")
	}
}

func TestCapToolResultNoInvalidUTF8InJSON(t *testing.T) {
	in := `{"text":"` + strings.Repeat("é", maxToolResultBytes) + `"}`
	out := capToolResult(in)
	if !utf8.ValidString(out) {
		t.Fatalf("invalid UTF-8 in output")
	}
	if !json.Valid([]byte(out)) {
		t.Fatalf("output not valid JSON")
	}
}

func TestWithImageContent(t *testing.T) {
	// An image attachment marker upgrades the message to multimodal content
	// so the model actually sees the image (e.g. a newly uploaded logo).
	in := "Uploaded my business logo [file: logo.png | https://files.example.com/logo.png]"
	msg := withImageContent("user", in)
	parts, ok := msg.Content.([]map[string]any)
	if !ok {
		t.Fatalf("expected multimodal content, got %T", msg.Content)
	}
	if len(parts) != 2 {
		t.Fatalf("expected text + image parts, got %d", len(parts))
	}
	if parts[1]["type"] != "image_url" {
		t.Fatalf("second part should be image_url: %v", parts[1])
	}
	if text, _ := parts[0]["text"].(string); strings.Contains(text, "logo.png") {
		t.Fatalf("image marker should be stripped from text: %q", text)
	}

	// Non-image attachments stay as plain text with the marker intact.
	plain := "Uploaded a file [file: catalog.xlsx | https://files.example.com/catalog.xlsx]"
	kept := withImageContent("user", plain)
	if _, ok := kept.Content.(string); !ok {
		t.Fatalf("non-image message should stay textual, got %T", kept.Content)
	}

	// Assistant messages are never upgraded.
	if msg := withImageContent("assistant", in); msg.Role != "assistant" {
		t.Fatalf("role changed")
	}
}

func TestEnsureTrailingUserMessage(t *testing.T) {	// History ending with an assistant message (typical routine run) must
	// gain a user turn; this is what made scheduled routines fail with 400.
	in := []chatMessage{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "hello"},
	}
	out := ensureTrailingUserMessage(in)
	if out[len(out)-1].Role != "user" {
		t.Fatalf("conversation still ends with %q", out[len(out)-1].Role)
	}

	// A trailing tool result is already valid; it must be untouched.
	toolHistory := []chatMessage{
		{Role: "system", Content: "sys"},
		{Role: "tool", ToolCallID: "c1", Content: "{}"},
	}
	kept := ensureTrailingUserMessage(toolHistory)
	if len(kept) != len(toolHistory) {
		t.Fatalf("tool-ending history was modified")
	}

	// A trailing user message must be untouched.
	userHistory := []chatMessage{{Role: "user", Content: "run the brief"}}
	kept = ensureTrailingUserMessage(userHistory)
	if len(kept) != 1 {
		t.Fatalf("user-ending history was modified")
	}
}

func TestStripTrailingAssistant(t *testing.T) {
	messages := []chatMessage{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "one"},
		{Role: "assistant", Content: "two"},
	}
	out := stripTrailingAssistant(messages)
	if len(out) != 2 || out[len(out)-1].Role != "user" {
		t.Fatalf("trailing assistants were not stripped: %v", out)
	}
}

func TestIsMessageShapeError(t *testing.T) {
	prefill := &llmRequestError{status: 400, body: `{"error":{"message":"This model does not support assistant message prefill. The conversation must end with a user message."}}`}
	if !isMessageShapeError(prefill) {
		t.Fatalf("prefill error not detected")
	}
	other := &llmRequestError{status: 400, body: `{"error":{"message":"max_tokens too large"}}`}
	if isMessageShapeError(other) {
		t.Fatalf("unrelated 400 treated as message shape error")
	}
	serverErr := &llmRequestError{status: 503, body: "unavailable"}
	if !isRetryableLLMError(serverErr) {
		t.Fatalf("503 should be retryable")
	}
	if isRetryableLLMError(&llmRequestError{status: 400, body: "bad"}) {
		t.Fatalf("400 should not be retryable")
	}
}
