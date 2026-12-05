package triggers

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"argus-harness/apps/api/internal/composio"
	"argus-harness/apps/api/internal/computer"
	"argus-harness/apps/api/internal/id"
	"argus-harness/apps/api/internal/store"
)

type Service struct {
	store         *store.Store
	composio      *composio.Client
	computer      *computer.Computer
	webhookSecret string
	webhookURL    string
}

func NewService(control *store.Store, composioClient *composio.Client, comp *computer.Computer, webhookSecret, webhookURL string) *Service {
	return &Service{
		store:         control,
		composio:      composioClient,
		computer:      comp,
		webhookSecret: strings.TrimSpace(webhookSecret),
		webhookURL:    strings.TrimSpace(webhookURL),
	}
}

func (s *Service) EnsureWatchers(ctx context.Context, userID, provider, accountID string) {
	if !s.composio.Configured() {
		return
	}
	if provider != "googlesuper" && provider != "gmail" {
		return
	}
	cfg := map[string]any{}
	if s.webhookURL != "" {
		cfg["webhook_url"] = s.webhookURL
	}
	_, _ = s.composio.EnableTrigger(ctx, "GMAIL_NEW_GMAIL_MESSAGE", accountID, userID, cfg)
}

func (s *Service) HandleComposioWebhook(ctx context.Context, signature string, rawBody []byte) error {
	if s.webhookSecret != "" {
		if !verifySignature(s.webhookSecret, signature, rawBody) {
			return errors.New("invalid webhook signature")
		}
	}

	var envelope struct {
		ID          string `json:"id"`
		DeliveryID  string `json:"delivery_id"`
		Type        string `json:"type"`
		TriggerSlug string `json:"trigger_slug"`
		Metadata    struct {
			ID          string `json:"id"`
			TriggerSlug string `json:"trigger_slug"`
			UserID      string `json:"user_id"`
		} `json:"metadata"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rawBody, &envelope); err != nil {
		return err
	}

	eventID := firstNonEmpty(envelope.DeliveryID, envelope.ID, envelope.Metadata.ID)
	if eventID != "" {
		inserted, err := s.store.RecordWebhookEvent(ctx, eventID, "composio")
		if err != nil {
			return err
		}
		if !inserted {
			return nil
		}
	}

	userID := strings.TrimSpace(envelope.Metadata.UserID)
	if userID == "" {
		if rawUserID, ok := envelope.Data["user_id"].(string); ok {
			userID = strings.TrimSpace(rawUserID)
		}
	}
	if userID == "" {
		return errors.New("missing user_id in webhook payload")
	}

	user, err := s.store.UserByID(ctx, userID)
	if err != nil {
		return err
	}

	triggerSlug := firstNonEmpty(envelope.TriggerSlug, envelope.Metadata.TriggerSlug, envelope.Type, "composio_event")
	channel := "email"
	if strings.Contains(strings.ToLower(triggerSlug), "whatsapp") {
		channel = "whatsapp"
	} else if strings.Contains(strings.ToLower(triggerSlug), "slack") {
		channel = "slack"
	}

	summary := summarizeEvent(triggerSlug, envelope.Data)
	jobPayload, _ := json.Marshal(map[string]any{
		"channel":      channel,
		"trigger_slug": triggerSlug,
		"summary":      summary,
		"data":         envelope.Data,
	})

	now := time.Now().UTC().Format(time.RFC3339Nano)
	if err := s.store.EnqueueJob(ctx, store.AgentJob{
		ID:          id.New("job"),
		TenantID:    user.TenantID,
		ClerkUserID: user.ClerkUserID,
		UserID:      user.ID,
		Source:      "webhook",
		Payload:     string(jobPayload),
		Status:      "queued",
		CreatedAt:   now,
		UpdatedAt:   now,
	}); err != nil {
		return err
	}

	s.computer.Wake()
	return nil
}

func summarizeEvent(triggerSlug string, data map[string]any) string {
	subject, _ := data["subject"].(string)
	sender, _ := data["sender"].(string)
	if sender == "" {
		sender, _ = data["from"].(string)
	}
	if subject != "" && sender != "" {
		return fmt.Sprintf("Email from %s: %s", sender, subject)
	}
	if subject != "" {
		return subject
	}
	return "New event from " + triggerSlug
}

func verifySignature(secret, header string, body []byte) bool {
	if header == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	cleaned := strings.TrimPrefix(strings.TrimSpace(header), "sha256=")
	return hmac.Equal([]byte(strings.ToLower(cleaned)), []byte(strings.ToLower(expected)))
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
