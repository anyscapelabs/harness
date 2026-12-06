package triggers

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"argus-harness/apps/api/internal/composio"
	"argus-harness/apps/api/internal/computer"
	"argus-harness/apps/api/internal/events"
	"argus-harness/apps/api/internal/id"
	"argus-harness/apps/api/internal/store"
	"argus-harness/apps/api/internal/tenant"
)

type Service struct {
	store         *store.Store
	composio      *composio.Client
	computer      *computer.Computer
	webhookSecret string
	webhookURL    string
	tenants       *tenant.Provisioner

	// secretMu guards liveSecret, the authoritative signing secret fetched
	// from the project's webhook subscription. Composio signs deliveries
	// with the subscription secret, so it outranks the static env value.
	secretMu   sync.RWMutex
	liveSecret string
}

func NewService(control *store.Store, composioClient *composio.Client, comp *computer.Computer, webhookSecret, webhookURL string, tenants *tenant.Provisioner) *Service {
	return &Service{
		store:         control,
		composio:      composioClient,
		computer:      comp,
		webhookSecret: strings.TrimSpace(webhookSecret),
		webhookURL:    strings.TrimSpace(webhookURL),
		tenants:       tenants,
	}
}

// Start runs the watcher reconciliation loop: it ensures the project webhook
// subscription exists and every connected integration has live trigger
// instances, healing integrations connected before this feature existed and
// instances Composio dropped. It runs at startup and every 15 minutes.
func (s *Service) Start(ctx context.Context) {
	go func() {
		// Small startup delay so the API is fully ready before outbound calls.
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
		s.Reconcile(ctx)
		ticker := time.NewTicker(15 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.Reconcile(ctx)
			}
		}
	}()
}

// Reconcile makes delivery and trigger instances converge on the desired
// state. Every step is resilient: one failing user or trigger never blocks
// the rest, and failures are recorded on the watcher rows for the UI.
func (s *Service) Reconcile(ctx context.Context) {
	if !s.composio.Configured() {
		return
	}
	if s.webhookURL == "" {
		log.Printf("watcher reconcile skipped: COMPOSIO_WEBHOOK_URL is not configured; events cannot be delivered")
		return
	}

	// 1. Ensure the project webhook subscription points at us and learn the
	// live signing secret so verification self-heals.
	subCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	secret, err := s.composio.EnsureWebhookSubscription(subCtx, s.webhookURL)
	cancel()
	if err != nil {
		log.Printf("watcher reconcile webhook subscription: %v", err)
	} else {
		if usable := usableSecret(secret); usable != "" {
			s.secretMu.Lock()
			s.liveSecret = usable
			s.secretMu.Unlock()
		}
	}

	// 2. What is already live on Composio's side.
	listCtx, cancelList := context.WithTimeout(ctx, 30*time.Second)
	active, err := s.composio.ListActiveTriggerInstances(listCtx)
	cancelList()
	if err != nil {
		log.Printf("watcher reconcile list active: %v", err)
		active = nil
	}
	activeByKey := make(map[string]bool, len(active))
	for _, item := range active {
		activeByKey[item.ConnectedAccountID+"|"+strings.ToUpper(item.TriggerSlug)] = true
	}

	// 3. For each provisioned user, ensure every connected integration has
	// its trigger types registered.
	users, err := s.store.ListUsers(ctx)
	if err != nil {
		log.Printf("watcher reconcile list users: %v", err)
		return
	}
	for _, user := range users {
		if user.OnboardingState != "provisioned" {
			continue
		}
		if err := s.reconcileUser(ctx, user, activeByKey); err != nil {
			log.Printf("watcher reconcile user %s: %v", user.ID, err)
		}
	}
}

func (s *Service) reconcileUser(ctx context.Context, user store.User, activeByKey map[string]bool) error {
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return err
	}
	defer db.Close()

	integrations, err := tenant.ListIntegrations(ctx, db)
	if err != nil {
		return err
	}
	for _, item := range integrations {
		if item.Status != "connected" {
			continue
		}
		provider := strings.ToLower(strings.TrimSpace(item.Provider))
		if provider == "gmail" {
			provider = "googlesuper"
		}
		if provider == "" {
			continue
		}
		s.EnsureWatchers(ctx, user.ID, provider, item.ExternalID, activeByKey)
	}
	return nil
}

// defaultTriggerSlugs are used when Composio cannot list trigger types for a
// provider; gmail watching must never silently degrade to nothing.
var defaultTriggerSlugs = map[string][]string{
	"googlesuper": {"GMAIL_NEW_GMAIL_MESSAGE"},
}

// EnsureWatchers registers real-time watchers for EVERYTHING a connected
// provider can emit: it enumerates every Composio trigger type for the
// provider's toolkit and upserts each one. Upserts are idempotent, so this
// is safe to run repeatedly (reconciliation, re-activation). Trigger types
// that require configuration we cannot supply are skipped. Every state is
// recorded in the watchers table and published live.
func (s *Service) EnsureWatchers(ctx context.Context, userID, provider, accountID string, activeByKey map[string]bool) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "gmail" {
		provider = "googlesuper"
	}
	if provider == "" {
		return
	}

	triggerSlugs := s.triggerSlugsFor(ctx, provider)

	now := time.Now().UTC().Format(time.RFC3339Nano)
	if !s.composio.Configured() {
		for _, triggerSlug := range triggerSlugs {
			watcher := store.Watcher{UserID: userID, Provider: provider, TriggerSlug: triggerSlug, Status: "not_watching", Error: "composio api key is not configured", UpdatedAt: now}
			_ = s.store.UpsertWatcher(ctx, watcher)
			s.publishWatcher(userID, watcher)
		}
		return
	}
	if s.webhookURL == "" {
		for _, triggerSlug := range triggerSlugs {
			watcher := store.Watcher{UserID: userID, Provider: provider, TriggerSlug: triggerSlug, Status: "not_watching", Error: "event delivery is not configured (COMPOSIO_WEBHOOK_URL missing)", UpdatedAt: now}
			_ = s.store.UpsertWatcher(ctx, watcher)
			s.publishWatcher(userID, watcher)
		}
		return
	}
	for _, triggerSlug := range triggerSlugs {
		if activeByKey != nil && activeByKey[accountID+"|"+strings.ToUpper(triggerSlug)] {
			// Already live on Composio's side: keep the local record healthy
			// without another round trip.
			existing, _ := s.store.ListWatchers(ctx, userID, provider)
			triggerID := ""
			for _, w := range existing {
				if w.TriggerSlug == triggerSlug {
					triggerID = w.TriggerID
					break
				}
			}
			watcher := store.Watcher{UserID: userID, Provider: provider, TriggerSlug: triggerSlug, TriggerID: triggerID, Status: "watching", Error: "", UpdatedAt: now}
			_ = s.store.UpsertWatcher(ctx, watcher)
			s.publishWatcher(userID, watcher)
			continue
		}
		if !s.triggerTypeConfigurable(ctx, provider, triggerSlug) {
			continue
		}
		triggerID, err := s.composio.UpsertTriggerInstance(ctx, triggerSlug, accountID, userID, map[string]any{})
		status := "watching"
		errText := ""
		if err != nil {
			status = "not_watching"
			errText = err.Error()
		}
		watcher := store.Watcher{UserID: userID, Provider: provider, TriggerSlug: triggerSlug, TriggerID: triggerID, Status: status, Error: errText, UpdatedAt: now}
		_ = s.store.UpsertWatcher(ctx, watcher)
		s.publishWatcher(userID, watcher)
	}
}

// triggerTypeConfigurable reports whether a trigger type can be registered
// without owner input. Types that require configuration (owner, repo, ...)
// are skipped rather than registered broken; email triggers need nothing.
func (s *Service) triggerTypeConfigurable(ctx context.Context, provider, triggerSlug string) bool {
	types, err := s.composio.ListTriggerTypes(ctx, provider)
	if err != nil {
		// Cannot inspect: allow the registration attempt (defaults cover it).
		return true
	}
	for _, t := range types {
		if !strings.EqualFold(t.Slug, triggerSlug) {
			continue
		}
		return len(t.RequiredConfig) == 0
	}
	return true
}

// triggerSlugsFor returns every trigger type Composio exposes for the provider,
// falling back to a provider-specific default (or none) when listing fails.
func (s *Service) triggerSlugsFor(ctx context.Context, provider string) []string {
	if s.composio.Configured() {
		if types, err := s.composio.ListTriggerTypes(ctx, provider); err == nil && len(types) > 0 {
			seen := make(map[string]bool, len(types))
			slugs := make([]string, 0, len(types))
			for _, t := range types {
				slug := strings.TrimSpace(t.Slug)
				if slug == "" || seen[slug] {
					continue
				}
				seen[slug] = true
				slugs = append(slugs, slug)
			}
			if len(slugs) > 0 {
				return slugs
			}
		}
	}
	return defaultTriggerSlugs[provider]
}

// usableSecret accepts only real secrets; some responses mask them.
func usableSecret(secret string) string {
	trimmed := strings.TrimSpace(secret)
	if trimmed == "" || strings.Contains(trimmed, "*") {
		return ""
	}
	return trimmed
}

// verificationSecret returns the live subscription secret when known,
// falling back to the configured env secret.
func (s *Service) verificationSecret() string {
	s.secretMu.RLock()
	live := s.liveSecret
	s.secretMu.RUnlock()
	if live != "" {
		return live
	}
	return s.webhookSecret
}

func (s *Service) publishWatcher(userID string, watcher store.Watcher) {
	events.Emit(userID, events.TypeWatcherUpdated, events.TopicWatchers, watcher)
}

func (s *Service) ListWatchers(ctx context.Context, userID, provider string) ([]store.Watcher, error) {
	return s.store.ListWatchers(ctx, userID, provider)
}

func (s *Service) HandleComposioWebhook(ctx context.Context, signature string, rawBody []byte, headerEventID string, headerTimestamp ...string) error {
	secret := s.verificationSecret()
	if secret == "" {
		return errors.New("COMPOSIO_WEBHOOK_SECRET is required")
	}
	if !verifySignature(secret, signature, rawBody, headerEventID, headerTimestamp...) {
		return errors.New("invalid webhook signature")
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

	eventID := firstNonEmpty(headerEventID, envelope.DeliveryID, envelope.ID, envelope.Metadata.ID)
	deliveryID := eventID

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
	job := store.AgentJob{
		ID: id.New("job"), TenantID: user.TenantID, ClerkUserID: user.ClerkUserID,
		UserID: user.ID, Source: "webhook", Payload: string(jobPayload), Status: "queued", CreatedAt: now, UpdatedAt: now,
	}
	if eventID != "" {
		inserted, err := s.store.EnqueueWebhookJob(ctx, eventID, "composio", job)
		if err != nil {
			return err
		}
		if !inserted {
			return nil
		}
	} else if err := s.store.EnqueueJob(ctx, job); err != nil {
		return err
	}

	// Real-time notification that a watcher fired; the agent job that follows
	// will stream its own progress and results.
	events.Emit(user.ID, events.TypeWatcherEvent, events.TopicWatchers, map[string]any{
		"trigger_slug": triggerSlug,
		"channel":      channel,
		"summary":      summary,
		"event_id":     deliveryID,
		"provider":     strings.ToLower(triggerSlug),
	})
	events.Emit(user.ID, events.TypeJobUpdated, events.TopicJobs, map[string]any{
		"status":   "queued",
		"source":   "webhook",
		"event_id": deliveryID,
	})

	s.computer.Wake()
	return nil
}

// summarizeEvent builds the user-visible summary for an inbound event. It
// must always read like plain language for the owner: internal trigger slugs
// and system words never leak into the summary.
func summarizeEvent(triggerSlug string, data map[string]any) string {
	label := humanEventLabel(triggerSlug)
	subject, _ := data["subject"].(string)
	subject = strings.TrimSpace(subject)
	sender, _ := data["sender"].(string)
	if sender == "" {
		sender, _ = data["from"].(string)
	}
	sender = strings.TrimSpace(sender)
	switch {
	case sender != "" && subject != "":
		return fmt.Sprintf("%s from %s: %s", label, sender, subject)
	case sender != "":
		return fmt.Sprintf("%s from %s", label, sender)
	case subject != "":
		return fmt.Sprintf("%s: %s", label, subject)
	default:
		return label
	}
}

// humanEventLabel maps a trigger slug to a short human phrase.
func humanEventLabel(triggerSlug string) string {
	slug := strings.ToLower(strings.TrimSpace(triggerSlug))
	switch {
	case strings.Contains(slug, "whatsapp"):
		return "New WhatsApp message received"
	case strings.Contains(slug, "slack"):
		return "New Slack message received"
	case strings.Contains(slug, "calendar") || strings.Contains(slug, "event_created"):
		return "New calendar event received"
	case strings.Contains(slug, "mail") || strings.Contains(slug, "email"):
		return "New email received"
	case strings.Contains(slug, "contact") || strings.Contains(slug, "lead"):
		return "New contact received"
	default:
		return "New activity received"
	}
}

func verifySignature(secret, header string, body []byte, suppliedEventID string, suppliedTimestamp ...string) bool {
	var envelope struct {
		ID         string `json:"id"`
		DeliveryID string `json:"delivery_id"`
		Timestamp  any    `json:"timestamp"`
	}
	_ = json.Unmarshal(body, &envelope)
	eventID := firstNonEmpty(suppliedEventID, envelope.ID, envelope.DeliveryID)
	timestamp := strings.TrimSpace(fmt.Sprint(envelope.Timestamp))
	if len(suppliedTimestamp) > 0 && strings.TrimSpace(suppliedTimestamp[0]) != "" {
		timestamp = strings.TrimSpace(suppliedTimestamp[0])
	}

	// Standard Webhooks: id.timestamp.body, base64 signature, v1 version.
	if eventID != "" && timestamp != "" && timestamp != "<nil>" {
		seconds, err := strconv.ParseInt(timestamp, 10, 64)
		if err != nil {
			return false
		}
		age := time.Since(time.Unix(seconds, 0))
		if age > 5*time.Minute || age < -5*time.Minute {
			return false
		}
		signed := []byte(eventID + "." + timestamp + "." + string(body))
		keys := [][]byte{[]byte(secret)}
		if strings.HasPrefix(secret, "whsec_") {
			if decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_")); err == nil {
				keys = append(keys, decoded)
			}
		}
		for _, key := range keys {
			mac := hmac.New(sha256.New, key)
			mac.Write(signed)
			expected := base64.StdEncoding.EncodeToString(mac.Sum(nil))
			for _, field := range strings.Fields(header) {
				version, signature, ok := strings.Cut(field, ",")
				if ok && version == "v1" && hmac.Equal([]byte(signature), []byte(expected)) {
					return true
				}
			}
		}
	}

	// Legacy body-only HMAC-SHA256 (hex or base64) for existing installations.
	for _, cleaned := range []string{strings.TrimPrefix(strings.TrimSpace(header), "sha256=")} {
		legacyMac := hmac.New(sha256.New, []byte(secret))
		legacyMac.Write(body)
		sum := legacyMac.Sum(nil)
		hexSig := hex.EncodeToString(sum)
		base64Sig := base64.StdEncoding.EncodeToString(sum)
		if hmac.Equal([]byte(cleaned), []byte(hexSig)) || hmac.Equal([]byte(cleaned), []byte(base64Sig)) {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
