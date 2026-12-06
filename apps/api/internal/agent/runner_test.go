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
