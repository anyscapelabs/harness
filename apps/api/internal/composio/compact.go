package composio

import (
	"encoding/base64"
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Email read results (Gmail and other providers) arrive as large JSON blobs
// full of base64 MIME payloads, attachment parts, and provider metadata. The
// generic size pruner would halve the message list and shave strings by 25%
// per pass, mangling every email. Instead, email results are compacted
// structurally: each message is reduced to complete, readable fields (headers
// plus a decoded plain-text body) and the noisy payload tree is dropped. Only
// whole extra messages are dropped when the budget is still exceeded, and the
// drop is reported explicitly so the agent can page for the rest.

const (
	// maxEmailBodyChars caps the decoded plain-text body kept per message.
	// A body beyond this stays fetchable by message id, so nothing is lost.
	maxEmailBodyChars = 2600
	// maxEmailSnippetChars caps the snippet kept when no body is decoded.
	maxEmailSnippetChars = 400
)

// IsEmailReadTool reports whether a tool slug fetches email lists/messages.
func IsEmailReadTool(slug string) bool {
	upper := strings.ToUpper(strings.TrimSpace(slug))
	if !strings.Contains(upper, "MAIL") && !strings.Contains(upper, "GMAIL") {
		return false
	}
	for _, marker := range []string{"FETCH", "LIST", "GET", "READ", "SEARCH", "FIND", "SHOW", "HISTORY"} {
		if strings.Contains(upper, marker) {
			return true
		}
	}
	return false
}

// CompactEmailToolResult rewrites an email fetch response into a compact list
// of complete messages. Non-email tools and non-JSON payloads pass through
// unchanged; if compaction cannot improve the payload, the original is kept.
func CompactEmailToolResult(slug, raw string, budget int) string {
	if !IsEmailReadTool(slug) {
		return raw
	}
	if budget <= 0 {
		budget = 64 << 10
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return raw
	}
	compacted, changed := compactEmailNode(value)
	if !changed {
		return raw
	}
	out, err := json.Marshal(compacted)
	if err != nil {
		return raw
	}
	if len(out) <= budget {
		return string(out)
	}
	trimmed := trimEmailListsToBudget(compacted, budget)
	if out, err := json.Marshal(trimmed.value); err == nil && trimmed.dropped > 0 {
		// Report exactly what was dropped so the agent knows to page further
		// instead of treating the kept page as the whole mailbox.
		if len(out) <= budget {
			return string(out)
		}
	}
	if len(out) <= budget {
		return string(out)
	}
	return raw
}

// compactEmailNode walks the response tree and compacts every array whose
// elements look like email messages. It reports whether anything changed.
func compactEmailNode(node any) (any, bool) {
	changed := false
	switch typed := node.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, value := range typed {
			compacted, sub := compactEmailNode(value)
			out[key] = compacted
			if sub {
				changed = true
			}
		}
		return out, changed
	case []any:
		if looksLikeEmailList(typed) {
			compacted := make([]any, 0, len(typed))
			for _, item := range typed {
				if m, ok := item.(map[string]any); ok {
					compacted = append(compacted, compactEmailMessage(m))
					changed = true
					continue
				}
				compacted = append(compacted, item)
			}
			return compacted, changed
		}
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			compacted, sub := compactEmailNode(item)
			out = append(out, compacted)
			if sub {
				changed = true
			}
		}
		return out, changed
	default:
		return node, false
	}
}

// looksLikeEmailList reports whether an array is mostly message objects.
func looksLikeEmailList(items []any) bool {
	if len(items) == 0 {
		return false
	}
	matches := 0
	for _, item := range items {
		if m, ok := item.(map[string]any); ok && looksLikeEmailMessage(m) {
			matches++
		}
	}
	return matches*2 > len(items)
}

// looksLikeEmailMessage requires a couple of message-style markers so ordinary
// arrays of strings or records are never mangled.
func looksLikeEmailMessage(m map[string]any) bool {
	markers := 0
	for _, key := range []string{"subject", "from", "sender", "snippet", "payload", "thread_id", "threadId", "message_id", "messageId", "to", "recipient_email"} {
		if _, ok := m[key]; ok {
			markers++
		}
	}
	return markers >= 2
}

// compactEmailMessage reduces one message to complete, readable fields.
func compactEmailMessage(m map[string]any) map[string]any {
	out := make(map[string]any, 12)
	copyStringField(m, out, "id", "message_id", "messageId")
	copyStringField(m, out, "thread_id", "threadId")
	if v, ok := firstString(m, "subject"); ok {
		out["subject"] = v
	}
	if v, ok := firstAddressValue(m, "from", "sender"); ok {
		out["from"] = v
	}
	if v, ok := firstAddressValue(m, "to", "recipient_email"); ok {
		out["to"] = v
	}
	if v, ok := firstAddressValue(m, "cc"); ok {
		out["cc"] = v
	}
	if v, ok := firstString(m, "date", "date_received", "received_at", "created_at"); ok {
		out["date"] = v
	}
	if v, ok := firstString(m, "snippet"); ok {
		out["snippet"] = utf8SafePrefix(strings.TrimSpace(v), maxEmailSnippetChars)
	}
	if v, ok := m["unread"].(bool); ok {
		out["unread"] = v
	}
	if v, ok := m["starred"].(bool); ok {
		out["starred"] = v
	}
	if v, ok := m["hasAttachments"].(bool); ok {
		out["has_attachments"] = v
	} else if v, ok := m["has_attachments"].(bool); ok {
		out["has_attachments"] = v
	}
	if names := attachmentNames(m); len(names) > 0 {
		out["attachments"] = names
		out["has_attachments"] = true
	}
	if labels, ok := m["labelIds"].([]any); ok && len(labels) > 0 {
		out["labels"] = labels
	} else if labels, ok := m["labels"].([]any); ok && len(labels) > 0 {
		out["labels"] = labels
	}

	body, truncated := extractEmailBody(m)
	if body == "" {
		if snippet, ok := out["snippet"].(string); ok {
			body = snippet
		}
	}
	if body != "" {
		if len(body) > maxEmailBodyChars {
			body = utf8SafePrefix(body, maxEmailBodyChars)
			truncated = true
		}
		out["body"] = body
	}
	if truncated {
		out["body_truncated"] = true
	}
	return out
}

func copyStringField(src, dst map[string]any, dstKey string, srcKeys ...string) {
	if v, ok := firstString(src, srcKeys...); ok {
		dst[dstKey] = v
	}
}

func firstString(m map[string]any, keys ...string) (string, bool) {
	for _, key := range keys {
		if v, ok := m[key].(string); ok && strings.TrimSpace(v) != "" {
			return v, true
		}
	}
	return "", false
}

// firstAddressValue fetches an address field as raw JSON and normalizes it
// into a plain "Name <address>" string (or comma-joined list).
func firstAddressValue(m map[string]any, keys ...string) (string, bool) {
	for _, key := range keys {
		raw, ok := m[key]
		if !ok {
			continue
		}
		switch value := raw.(type) {
		case string:
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				return normalizeEmailAddress(trimmed), true
			}
		case map[string]any:
			if out := flattenAddress(value); out != "" {
				return out, true
			}
		case []any:
			parts := make([]string, 0, len(value))
			for _, item := range value {
				switch entry := item.(type) {
				case string:
					if trimmed := strings.TrimSpace(entry); trimmed != "" {
						parts = append(parts, trimmed)
					}
				case map[string]any:
					if out := flattenAddress(entry); out != "" {
						parts = append(parts, out)
					}
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, ", "), true
			}
		}
	}
	return "", false
}

// flattenAddress renders one {name, address/email} object as a string.
func flattenAddress(entry map[string]any) string {
	name, _ := entry["name"].(string)
	address, _ := entry["address"].(string)
	if address == "" {
		address, _ = entry["email"].(string)
	}
	name = strings.TrimSpace(name)
	address = strings.TrimSpace(address)
	switch {
	case name != "" && address != "":
		return name + " <" + address + ">"
	case address != "":
		return address
	case name != "":
		return name
	default:
		return ""
	}
}

// normalizeEmailAddress flattens {name, address/email} objects or lists of
// them into plain "Name <address>" strings the model can quote directly.
func normalizeEmailAddress(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || !strings.HasPrefix(trimmed, "[") {
		return trimmed
	}
	var items []any
	if err := json.Unmarshal([]byte(trimmed), &items); err != nil {
		return trimmed
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		switch entry := item.(type) {
		case string:
			if entry = strings.TrimSpace(entry); entry != "" {
				parts = append(parts, entry)
			}
		case map[string]any:
			name, _ := entry["name"].(string)
			address, _ := entry["address"].(string)
			if address == "" {
				address, _ = entry["email"].(string)
			}
			name = strings.TrimSpace(name)
			address = strings.TrimSpace(address)
			switch {
			case name != "" && address != "":
				parts = append(parts, name+" <"+address+">")
			case address != "":
				parts = append(parts, address)
			case name != "":
				parts = append(parts, name)
			}
		}
	}
	if len(parts) == 0 {
		return trimmed
	}
	return strings.Join(parts, ", ")
}

// extractEmailBody pulls readable text out of a message: plain text fields
// first, then the base64 MIME payload tree, preferring text/plain over HTML.
func extractEmailBody(m map[string]any) (string, bool) {
	if v, ok := firstString(m, "body_text", "text", "body_plain", "plain", "bodyText"); ok {
		return strings.TrimSpace(v), false
	}
	if raw, ok := m["body"].(string); ok && strings.TrimSpace(raw) != "" && !strings.HasPrefix(strings.TrimSpace(raw), "{") {
		return strings.TrimSpace(raw), false
	}
	payload, ok := m["payload"].(map[string]any)
	if !ok {
		if v, ok := firstString(m, "body"); ok {
			return v, false
		}
		return "", false
	}
	var plain, html strings.Builder
	collectBodyText(payload, &plain, &html)
	text := strings.TrimSpace(plain.String())
	truncated := false
	if text == "" {
		text = stripHTML(html.String())
	} else if html.Len() > 0 && utf8.RuneCountInString(text) < 80 {
		// A stub plain part with a real HTML part: prefer the richer HTML.
		if rich := stripHTML(html.String()); utf8.RuneCountInString(rich) > utf8.RuneCountInString(text) {
			text = rich
		}
	}
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > maxEmailBodyChars {
		truncated = true
	}
	return text, truncated
}

// collectBodyText walks a Gmail MIME payload tree gathering decoded parts.
func collectBodyText(part map[string]any, plain, html *strings.Builder) {
	if part == nil {
		return
	}
	mime, _ := part["mimeType"].(string)
	mime = strings.ToLower(strings.TrimSpace(mime))
	if data, ok := decodeBase64Part(part["body"]); ok {
		switch {
		case mime == "text/plain":
			plain.WriteString(data)
			plain.WriteString("\n")
		case mime == "text/html":
			html.WriteString(data)
		case mime == "":
			// Parts without a mime type in Gmail carry plain text.
			plain.WriteString(data)
			plain.WriteString("\n")
		}
	}
	if parts, ok := part["parts"].([]any); ok {
		for _, item := range parts {
			if child, ok := item.(map[string]any); ok {
				collectBodyText(child, plain, html)
			}
		}
	}
}

func decodeBase64Part(body any) (string, bool) {
	m, ok := body.(map[string]any)
	if !ok {
		return "", false
	}
	raw, ok := m["data"].(string)
	if !ok || strings.TrimSpace(raw) == "" {
		return "", false
	}
	cleaned := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, raw)
	for _, encoding := range []*base64.Encoding{
		base64.RawURLEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.StdEncoding,
	} {
		if decoded, err := encoding.DecodeString(cleaned); err == nil && utf8.Valid(decoded) {
			return string(decoded), true
		}
	}
	return "", false
}

var (
	htmlTagRe     = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	htmlElementRe = regexp.MustCompile(`(?s)<[^>]*>`)
	htmlSpacesRe  = regexp.MustCompile(`[ \t]+`)
	htmlLinesRe   = regexp.MustCompile(`\n{3,}`)
)

// stripHTML converts an HTML email part to readable plain text.
func stripHTML(raw string) string {
	if raw == "" {
		return ""
	}
	text := htmlTagRe.ReplaceAllString(raw, " ")
	text = htmlElementRe.ReplaceAllString(text, "\n")
	text = strings.NewReplacer(
		"&nbsp;", " ", "&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", "\"",
		"&#39;", "'", "&apos;", "'", "&mdash;", "—", "&ndash;", "–",
	).Replace(text)
	text = htmlSpacesRe.ReplaceAllString(text, " ")
	lines := strings.Split(text, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			kept = append(kept, line)
		}
	}
	text = strings.Join(kept, "\n")
	return htmlLinesRe.ReplaceAllString(text, "\n\n")
}

// attachmentNames lists attachment file names without any binary content.
func attachmentNames(m map[string]any) []string {
	var out []string
	appendFrom := func(items []any) {
		for _, item := range items {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name, _ := entry["filename"].(string)
			if name == "" {
				name, _ = entry["fileName"].(string)
			}
			if name == "" {
				name, _ = entry["name"].(string)
			}
			if name = strings.TrimSpace(name); name != "" {
				out = append(out, name)
			}
		}
	}
	if payload, ok := m["payload"].(map[string]any); ok {
		if parts, ok := payload["parts"].([]any); ok {
			for _, item := range parts {
				child, ok := item.(map[string]any)
				if !ok {
					continue
				}
				if filename, _ := child["filename"].(string); strings.TrimSpace(filename) != "" {
					out = append(out, strings.TrimSpace(filename))
				}
			}
		}
	}
	if attachments, ok := m["attachments"].([]any); ok {
		appendFrom(attachments)
	}
	if len(out) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(out))
	deduped := make([]string, 0, len(out))
	for _, name := range out {
		if !seen[name] {
			seen[name] = true
			deduped = append(deduped, name)
		}
	}
	return deduped
}

type trimmedResult struct {
	value   any
	dropped int
}

// trimEmailListsToBudget drops whole messages from the end of the largest
// email array (oldest last) until the payload fits the budget, counting every
// drop. Complete messages are always kept; nothing is string-mangled.
func trimEmailListsToBudget(node any, budget int) trimmedResult {
	droppedTotal := 0
	for range 10000 {
		encoded, err := json.Marshal(node)
		if err != nil || len(encoded) <= budget {
			break
		}
		if removed := dropLastEmail(node); removed == 0 {
			break
		}
		droppedTotal++
	}
	if droppedTotal > 0 {
		node = withDroppedMetadata(node, droppedTotal)
	}
	return trimmedResult{value: node, dropped: droppedTotal}
}

// dropLastEmail removes the last element of the largest email-like array in
// the tree, writing the shortened slice back through its parent slot. It
// returns 1 when a message was dropped, 0 when no list can be shrunk.
func dropLastEmail(root any) int {
	bestLen := 0
	var bestAssign func(any)
	var bestArr []any
	var walk func(v any, assign func(any))
	walk = func(v any, assign func(any)) {
		switch node := v.(type) {
		case []any:
			if looksLikeEmailList(node) && len(node) > bestLen {
				bestLen = len(node)
				bestAssign = assign
				bestArr = node
			}
			for i := range node {
				i := i
				slice := node
				walk(slice[i], func(child any) { slice[i] = child })
			}
		case map[string]any:
			for key, item := range node {
				key := key
				m := node
				walk(item, func(child any) { m[key] = child })
			}
		}
	}
	walk(root, func(child any) { root = child })
	if bestAssign == nil || bestLen == 0 {
		return 0
	}
	bestAssign(bestArr[:bestLen-1])
	return 1
}

// withDroppedMetadata attaches an explicit drop count to the response root.
func withDroppedMetadata(node any, dropped int) any {
	meta := map[string]any{
		"dropped_messages": dropped,
		"note":             "older messages were omitted to fit the size budget; page further with the cursor or a narrower query to retrieve them",
	}
	if root, ok := node.(map[string]any); ok {
		out := make(map[string]any, len(root)+1)
		for key, value := range root {
			out[key] = value
		}
		out[truncatedMetaKey] = meta
		return out
	}
	return map[string]any{"data": node, truncatedMetaKey: meta}
}

// utf8SafePrefix cuts a string to at most n bytes without splitting a rune.
func utf8SafePrefix(s string, n int) string {
	if n >= len(s) {
		return s
	}
	if n < 0 {
		n = 0
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// truncatedMetaKey marks dropped-message metadata on compacted responses.
const truncatedMetaKey = "_argus_truncated"
