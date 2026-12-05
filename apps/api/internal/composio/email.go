package composio

import "strings"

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
