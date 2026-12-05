package twiliohook

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"argus-harness/apps/api/internal/computer"
	"argus-harness/apps/api/internal/config"
	"argus-harness/apps/api/internal/id"
	"argus-harness/apps/api/internal/store"
	"argus-harness/apps/api/internal/tenant"
	"argus-harness/apps/api/internal/twilio"
)

type Service struct {
	store    *store.Store
	tenants  *tenant.Provisioner
	computer *computer.Computer
	cfg      config.Config
}

func New(control *store.Store, tenants *tenant.Provisioner, comp *computer.Computer, cfg config.Config) *Service {
	return &Service{store: control, tenants: tenants, computer: comp, cfg: cfg}
}

func (s *Service) HandleWhatsApp(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		return err
	}
	if !s.validate(r) {
		return errors.New("invalid Twilio signature")
	}
	sid := strings.TrimSpace(r.PostForm.Get("MessageSid"))
	if sid == "" {
		sid = strings.TrimSpace(r.PostForm.Get("SmsMessageSid"))
	}
	body := strings.TrimSpace(r.PostForm.Get("Body"))
	messageStatus := strings.TrimSpace(r.PostForm.Get("MessageStatus"))
	if messageStatus == "" {
		messageStatus = strings.TrimSpace(r.PostForm.Get("SmsStatus"))
	}
	to := normalizePhone(r.PostForm.Get("To"))
	from := normalizePhone(r.PostForm.Get("From"))

	if messageStatus != "" && body == "" {
		if sid != "" {
			inserted, err := s.store.RecordWebhookEvent(r.Context(), sid+"-"+messageStatus, "twilio-whatsapp-status")
			if err != nil {
				return err
			}
			if !inserted {
				return nil
			}
		}
		user, err := s.resolveUser(r.Context(), from)
		if err != nil {
			user, err = s.resolveUser(r.Context(), to)
		}
		if err != nil {
			return err
		}
		db, _, err := s.tenants.DB(r.Context(), user)
		if err != nil {
			return err
		}
		defer db.Close()
		return tenant.UpdateWhatsAppMessageStatus(r.Context(), db, sid, messageStatus, r.PostForm.Get("ErrorCode"))
	}

	if sid != "" {
		inserted, err := s.store.RecordWebhookEvent(r.Context(), sid, "twilio-whatsapp")
		if err != nil {
			return err
		}
		if !inserted {
			return nil
		}
	}

	profileName := strings.TrimSpace(r.PostForm.Get("ProfileName"))
	if from == "" {
		return errors.New("missing sender")
	}

	user, err := s.resolveUser(r.Context(), to)
	if err != nil {
		return err
	}
	db, _, err := s.tenants.DB(r.Context(), user)
	if err != nil {
		return err
	}
	defer db.Close()
	profile, err := tenant.ReadOnboarding(r.Context(), db, user.ID)
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	thread, err := tenant.UpsertWhatsAppThread(r.Context(), db, tenant.WhatsAppThread{
		ID:              id.New("wat"),
		WaID:            from,
		DisplayName:     profileName,
		LastInboundAt:   now.Format(time.RFC3339Nano),
		WindowExpiresAt: now.Add(24 * time.Hour).Format(time.RFC3339Nano),
		CreatedAt:       now.Format(time.RFC3339Nano),
	})
	if err != nil {
		return err
	}
	_ = tenant.InsertWhatsAppMessage(r.Context(), db, tenant.WhatsAppMessage{
		ID:          id.New("wam"),
		ThreadID:    thread.ID,
		Direction:   "inbound",
		ProviderSID: sid,
		From:        from,
		To:          to,
		Body:        body,
		Status:      "received",
		CreatedAt:   now.Format(time.RFC3339Nano),
	})

	isOwner := profile.WhatsApp != "" && samePhone(profile.WhatsApp, from)
	if isOwner {
		if strings.EqualFold(body, "stop") || strings.EqualFold(body, "unsubscribe") {
			_ = tenant.SetWhatsAppOptedOut(r.Context(), db, user.ID)
			return nil
		}
		_ = tenant.SetWhatsAppOptIn(r.Context(), db, user.ID, true)
	}

	summary := "WhatsApp from " + from
	if profileName != "" {
		summary += " (" + profileName + ")"
	}
	if body != "" {
		summary += ": " + body
	}
	jobPayload, _ := json.Marshal(map[string]any{
		"channel":      "whatsapp",
		"trigger_slug": "TWILIO_WHATSAPP_INBOUND",
		"summary":      summary,
		"data": map[string]any{
			"from":         from,
			"to":           to,
			"body":         body,
			"profile_name": profileName,
			"thread_id":    thread.ID,
			"owner":        isOwner,
		},
	})
	jobNow := time.Now().UTC().Format(time.RFC3339Nano)
	if err := s.store.EnqueueJob(r.Context(), store.AgentJob{
		ID:          id.New("job"),
		TenantID:    user.TenantID,
		ClerkUserID: user.ClerkUserID,
		UserID:      user.ID,
		Source:      "webhook",
		Payload:     string(jobPayload),
		Status:      "queued",
		CreatedAt:   jobNow,
		UpdatedAt:   jobNow,
	}); err != nil {
		return err
	}
	s.computer.Wake()
	return nil
}

func (s *Service) HandleVoiceStatus(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		return err
	}
	if !s.validate(r) {
		return errors.New("invalid Twilio signature")
	}
	callSID := strings.TrimSpace(r.PostForm.Get("CallSid"))
	if callSID == "" {
		return nil
	}
	inserted, err := s.store.RecordWebhookEvent(r.Context(), "voice-status-"+callSID+"-"+r.PostForm.Get("CallStatus"), "twilio-voice")
	if err != nil {
		return err
	}
	if !inserted {
		return nil
	}
	tenantID, userID, err := s.store.CallRoute(r.Context(), callSID)
	if err != nil {
		log.Printf("twilio voice status: no route for %s", callSID)
		return nil
	}
	user, err := s.store.UserByID(r.Context(), userID)
	if err != nil {
		return err
	}
	if user.TenantID != tenantID {
		return nil
	}
	db, _, err := s.tenants.DB(r.Context(), user)
	if err != nil {
		return err
	}
	defer db.Close()
	duration, _ := strconv.Atoi(r.PostForm.Get("CallDuration"))
	if err := tenant.UpdateCallLogStatus(r.Context(), db, callSID, r.PostForm.Get("CallStatus"), duration, ""); err != nil {
		return err
	}
	messages, _ := tenant.ListChatMessages(r.Context(), db)
	for _, message := range messages {
		if message.Kind != "call_card" {
			continue
		}
		var payload map[string]any
		if json.Unmarshal([]byte(message.Payload), &payload) != nil {
			continue
		}
		if payload["sid"] != callSID {
			continue
		}
		payload["status"] = r.PostForm.Get("CallStatus")
		if encoded, marshalErr := json.Marshal(payload); marshalErr == nil {
			_ = tenant.UpdateChatMessagePayload(r.Context(), db, message.ID, string(encoded))
		}
		break
	}
	return nil
}

func (s *Service) HandleVoice(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		return err
	}
	if !s.validate(r) {
		return errors.New("invalid Twilio signature")
	}
	w.Header().Set("Content-Type", "text/xml")
	_, err := w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><Response><Say voice="alice">Argus is not available on this line. Please use WhatsApp or the app.</Say></Response>`))
	return err
}

func (s *Service) validate(r *http.Request) bool {
	if strings.TrimSpace(s.cfg.TwilioAuthToken) == "" {
		return true
	}
	requestURL := s.requestURL(r)
	signature := r.Header.Get("X-Twilio-Signature")
	return twilio.ValidateSignature(s.cfg.TwilioAuthToken, requestURL, r.PostForm, signature)
}

func (s *Service) requestURL(r *http.Request) string {
	base := strings.TrimRight(strings.TrimSpace(s.cfg.TwilioWebhookBaseURL), "/")
	if base != "" {
		return base + r.URL.RequestURI()
	}
	scheme := "https"
	if forwarded := r.Header.Get("X-Forwarded-Proto"); forwarded != "" {
		scheme = strings.TrimSpace(strings.Split(forwarded, ",")[0])
	} else if r.TLS == nil {
		scheme = "http"
	}
	return scheme + "://" + r.Host + r.URL.RequestURI()
}

func (s *Service) resolveUser(ctx context.Context, to string) (store.User, error) {
	if to != "" {
		sender, err := s.store.TwilioSenderByPhone(ctx, to)
		if err == nil {
			return s.store.UserByID(ctx, sender.UserID)
		}
	}
	if strings.TrimSpace(s.cfg.TwilioDefaultTenantID) != "" {
		return s.store.UserByTenantID(ctx, s.cfg.TwilioDefaultTenantID)
	}
	return store.User{}, errors.New("no tenant is mapped to this Twilio number")
}

func normalizePhone(value string) string {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "whatsapp:")
	return value
}

func samePhone(a, b string) bool {
	return normalizePhone(a) == normalizePhone(b)
}
