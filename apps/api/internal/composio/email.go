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
	"path"
	"strings"
)

const (
	GmailSendEmailTool       = "GMAIL_SEND_EMAIL"
	GoogleSuperSendEmailTool = "GOOGLESUPER_SEND_EMAIL"
)

func SendEmailToolFor(providers []string) string {
	for _, provider := range providers {
		if strings.EqualFold(strings.TrimSpace(provider), "gmail") {
			return GmailSendEmailTool
		}
	}
	for _, provider := range providers {
		if strings.EqualFold(strings.TrimSpace(provider), "googlesuper") {
			return GoogleSuperSendEmailTool
		}
	}
	return GmailSendEmailTool
}

func IsEmailSendTool(slug string) bool {
	upper := strings.ToUpper(strings.TrimSpace(slug))
	if upper == GmailSendEmailTool || upper == GoogleSuperSendEmailTool {
		return true
	}
	for _, action := range []string{
		"SEND_EMAIL",
		"SEND_MAIL",
		"SEND_DRAFT",
		"REPLY_TO_THREAD",
		"REPLY_EMAIL",
		"FORWARD_MESSAGE",
		"FORWARD_EMAIL",
	} {
		if strings.Contains(upper, action) {
			return true
		}
	}
	return false
}

func BuildEmailArguments(to, subject, body, cc, bcc string) map[string]any {
	args := map[string]any{
		"recipient_email": strings.TrimSpace(to),
		"subject":         strings.TrimSpace(subject),
		"body":            body,
	}
	if cc = strings.TrimSpace(cc); cc != "" {
		args["cc"] = splitAddresses(cc)
	}
	if bcc = strings.TrimSpace(bcc); bcc != "" {
		args["bcc"] = splitAddresses(bcc)
	}
	return args
}

// BuildEmailArgumentsWithAttachments builds send/draft email arguments that
// carry attachment file references already uploaded to Composio storage
// (each entry needs name, mimetype, and s3key).
func BuildEmailArgumentsWithAttachments(to, subject, body, cc, bcc string, attachments []map[string]any) map[string]any {
	args := BuildEmailArguments(to, subject, body, cc, bcc)
	if len(attachments) > 0 {
		args["attachment"] = attachments
	}
	return args
}

// UploadEmailAttachment stores file bytes in Composio's file storage and
// returns the s3key that email tools accept in their attachment field. The
// flow is two-step: mint a presigned upload URL, then PUT the bytes there.
func (c *Client) UploadEmailAttachment(ctx context.Context, name, mimetype string, data []byte) (string, error) {
	if c.apiKey == "" {
		return "", errors.New("composio api key is not configured")
	}
	if len(data) == 0 {
		return "", errors.New("attachment is empty")
	}
	if strings.TrimSpace(name) == "" {
		name = "attachment"
	}
	if strings.TrimSpace(mimetype) == "" || !strings.Contains(mimetype, "/") {
		mimetype = "application/octet-stream"
	}

	encoded, err := json.Marshal(map[string]any{
		"name":     name,
		"mimetype": mimetype,
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/files/upload/request", bytes.NewReader(encoded))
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
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if res.StatusCode >= 300 {
		return "", fmt.Errorf("composio file upload request failed: %s %s", res.Status, truncateString(string(raw), 512))
	}
	var parsed struct {
		S3Key        string `json:"s3key"`
		S3KeyAlt     string `json:"s3_key"`
		Key          string `json:"key"`
		PresignedURL string `json:"presigned_url"`
		PresignedAlt string `json:"upload_url"`
		URL          string `json:"url"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", err
	}
	s3key := firstNonEmptyStr(parsed.S3Key, parsed.S3KeyAlt, parsed.Key)
	uploadURL := firstNonEmptyStr(parsed.PresignedURL, parsed.PresignedAlt, parsed.URL)
	if s3key == "" || uploadURL == "" {
		return "", errors.New("composio file upload request returned no upload target")
	}

	put, err := http.NewRequestWithContext(ctx, http.MethodPut, uploadURL, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	put.Header.Set("Content-Type", mimetype)
	putRes, err := c.http.Do(put)
	if err != nil {
		return "", err
	}
	defer putRes.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(putRes.Body, 4096))
	if putRes.StatusCode >= 300 {
		return "", fmt.Errorf("composio attachment upload failed: %s", putRes.Status)
	}
	return s3key, nil
}

// AttachmentNameFromURL derives a friendly attachment file name from a
// stored document URL, stripping query strings and path noise. Files
// without an extension are treated as PDF documents.
func AttachmentNameFromURL(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "document.pdf"
	}
	name := path.Base(parsed.Path)
	if ext := path.Ext(name); ext == "" {
		name += ".pdf"
	}
	if name == ".pdf" || name == "/.pdf" || name == "/" {
		name = "document.pdf"
	}
	return name
}

func splitAddresses(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if address := strings.TrimSpace(part); address != "" {
			out = append(out, address)
		}
	}
	return out
}

func IsWhatsAppTool(slug string) bool {
	upper := strings.ToUpper(strings.TrimSpace(slug))
	return strings.Contains(upper, "WHATSAPP")
}
