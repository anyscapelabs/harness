package twilio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"argus-harness/apps/api/internal/config"
)

type Client struct {
	accountSID string
	authToken  string
	voiceFrom  string
	whatsApp   string
	verifySID  string
	templateID string
	baseURL    string
	http       *http.Client
}

func New(cfg config.Config) *Client {
	return &Client{
		accountSID: strings.TrimSpace(cfg.TwilioAccountSID),
		authToken:  strings.TrimSpace(cfg.TwilioAuthToken),
		voiceFrom:  strings.TrimSpace(cfg.TwilioVoiceFrom),
		whatsApp:   normalizeNumber(cfg.TwilioWhatsAppFrom),
		verifySID:  strings.TrimSpace(cfg.TwilioVerifyServiceSID),
		templateID: strings.TrimSpace(cfg.TwilioWhatsAppTemplateSID),
		baseURL:    "https://api.twilio.com",
		http:       &http.Client{Timeout: 20 * time.Second},
	}
}

func (c *Client) Configured() bool {
	return c.accountSID != "" && c.authToken != ""
}

func (c *Client) VoiceConfigured() bool {
	return c.Configured() && c.voiceFrom != ""
}

func (c *Client) WhatsAppConfigured() bool {
	return c.Configured() && c.whatsApp != ""
}

func (c *Client) VerifyConfigured() bool {
	return c.Configured() && c.verifySID != ""
}

func (c *Client) TemplateConfigured() bool {
	return c.templateID != ""
}

func (c *Client) StartVerification(ctx context.Context, to string) error {
	if !c.VerifyConfigured() {
		return errors.New("phone verification is not configured")
	}
	form := url.Values{"To": {to}, "Channel": {"sms"}}
	_, err := c.postForm(ctx, "/v2/Services/"+url.PathEscape(c.verifySID)+"/Verifications", form)
	return err
}

func (c *Client) CheckVerification(ctx context.Context, to, code string) (bool, error) {
	if !c.VerifyConfigured() {
		return false, errors.New("phone verification is not configured")
	}
	form := url.Values{"To": {to}, "Code": {code}}
	body, err := c.postForm(ctx, "/v2/Services/"+url.PathEscape(c.verifySID)+"/VerificationCheck", form)
	if err != nil {
		return false, err
	}
	var out struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return false, err
	}
	return strings.EqualFold(out.Status, "approved"), nil
}

func (c *Client) SendWhatsApp(ctx context.Context, to, body string) (string, error) {
	return c.sendMessage(ctx, to, body, "", nil)
}

func (c *Client) SendWhatsAppTemplate(ctx context.Context, to string, variables map[string]string) (string, error) {
	if !c.TemplateConfigured() {
		return "", errors.New("WhatsApp template is not configured")
	}
	return c.sendMessage(ctx, to, "", c.templateID, variables)
}

func (c *Client) PlaceCall(ctx context.Context, to, message string) (string, error) {
	if !c.VoiceConfigured() {
		return "", errors.New("voice calls are not configured")
	}
	twiml := `<Response><Say voice="alice">` + escapeXML(message) + `</Say></Response>`
	form := url.Values{
		"From":  {c.voiceFrom},
		"To":    {to},
		"Twiml": {twiml},
	}
	body, err := c.postForm(ctx, "/2010-04-01/Accounts/"+url.PathEscape(c.accountSID)+"/Calls.json", form)
	if err != nil {
		return "", err
	}
	var out struct {
		SID string `json:"sid"`
	}
	_ = json.Unmarshal(body, &out)
	return out.SID, nil
}

func (c *Client) sendMessage(ctx context.Context, to, body, contentSID string, variables map[string]string) (string, error) {
	if !c.WhatsAppConfigured() {
		return "", errors.New("WhatsApp is not configured")
	}
	to = normalizeNumber(to)
	if to == "" {
		return "", errors.New("recipient phone number is required")
	}
	form := url.Values{
		"From": {"whatsapp:" + c.whatsApp},
		"To":   {"whatsapp:" + to},
	}
	if contentSID != "" {
		form.Set("ContentSid", contentSID)
		if len(variables) > 0 {
			encoded, _ := json.Marshal(variables)
			form.Set("ContentVariables", string(encoded))
		}
	} else {
		form.Set("Body", body)
	}
	bodyResp, err := c.postForm(ctx, "/2010-04-01/Accounts/"+url.PathEscape(c.accountSID)+"/Messages.json", form)
	if err != nil {
		return "", err
	}
	var out struct {
		SID string `json:"sid"`
	}
	_ = json.Unmarshal(bodyResp, &out)
	return out.SID, nil
}

func (c *Client) postForm(ctx context.Context, path string, form url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.accountSID, c.authToken)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode >= 300 {
		return nil, fmt.Errorf("twilio request failed: %s %s", res.Status, strings.TrimSpace(string(raw)))
	}
	return raw, nil
}

func normalizeNumber(value string) string {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "whatsapp:")
	value = strings.ReplaceAll(value, " ", "")
	return value
}

func escapeXML(value string) string {
	replacer := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return replacer.Replace(value)
}
