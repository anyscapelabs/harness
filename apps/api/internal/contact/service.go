package contact

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"argus-harness/apps/api/internal/config"
	"argus-harness/apps/api/internal/id"
	"argus-harness/apps/api/internal/store"
	"argus-harness/apps/api/internal/tenant"
	"argus-harness/apps/api/internal/twilio"
	"argus-harness/apps/api/internal/validate"
)

type Service struct {
	store   *store.Store
	tenants *tenant.Provisioner
	twilio  *twilio.Client
	cfg     config.Config

	mu       sync.Mutex
	lastSent map[string]time.Time
}

type Status struct {
	Phone                string `json:"phone"`
	PhoneVerified        bool   `json:"phone_verified"`
	CallConsent          bool   `json:"call_consent"`
	CallEnabled          bool   `json:"call_enabled"`
	WhatsApp             string `json:"whatsapp"`
	WhatsAppOptedIn      bool   `json:"whatsapp_opted_in"`
	WhatsAppConsent      bool   `json:"whatsapp_consent"`
	WhatsAppPending      bool   `json:"whatsapp_pending"`
	Timezone             string `json:"timezone"`
	QuietHoursStart      string `json:"quiet_hours_start"`
	QuietHoursEnd        string `json:"quiet_hours_end"`
	CallsAvailable       bool   `json:"calls_available"`
	WhatsAppAvailable    bool   `json:"whatsapp_available"`
	WhatsAppInstructions string `json:"whatsapp_instructions,omitempty"`
}

type SaveInput struct {
	Phone           string `json:"phone"`
	WhatsApp        string `json:"whatsapp"`
	CallConsent     bool   `json:"call_consent"`
	WhatsAppConsent bool   `json:"whatsapp_consent"`
	Timezone        string `json:"timezone"`
	QuietHoursStart string `json:"quiet_hours_start"`
	QuietHoursEnd   string `json:"quiet_hours_end"`
}

type CallOutcome struct {
	Status string `json:"status"`
	SID    string `json:"sid,omitempty"`
	Reason string `json:"reason,omitempty"`
}

func New(control *store.Store, tenants *tenant.Provisioner, client *twilio.Client, cfg config.Config) *Service {
	return &Service{
		store:    control,
		tenants:  tenants,
		twilio:   client,
		cfg:      cfg,
		lastSent: make(map[string]time.Time),
	}
}

func (s *Service) Get(ctx context.Context, clerkUserID string) (Status, error) {
	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return Status{}, err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return Status{}, err
	}
	defer db.Close()
	profile, err := tenant.ReadOnboarding(ctx, db, user.ID)
	if err != nil {
		return Status{}, err
	}
	return statusFromProfile(profile, s.cfg), nil
}

func (s *Service) Save(ctx context.Context, clerkUserID string, input SaveInput) (Status, error) {
	phone, ok := validate.Phone(input.Phone)
	if !ok {
		return Status{}, errors.New("invalid phone number")
	}
	whatsapp := phone
	if strings.TrimSpace(input.WhatsApp) != "" {
		whatsapp, ok = validate.Phone(input.WhatsApp)
		if !ok {
			return Status{}, errors.New("invalid WhatsApp number")
		}
	}
	timezone := strings.TrimSpace(input.Timezone)
	if timezone == "" {
		timezone = "Africa/Johannesburg"
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return Status{}, errors.New("invalid timezone")
	}
	quietStart := strings.TrimSpace(input.QuietHoursStart)
	if quietStart == "" {
		quietStart = "21:00"
	}
	quietEnd := strings.TrimSpace(input.QuietHoursEnd)
	if quietEnd == "" {
		quietEnd = "08:00"
	}
	if _, err := time.Parse("15:04", quietStart); err != nil {
		return Status{}, errors.New("invalid quiet hours start")
	}
	if _, err := time.Parse("15:04", quietEnd); err != nil {
		return Status{}, errors.New("invalid quiet hours end")
	}

	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return Status{}, err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return Status{}, err
	}
	defer db.Close()

	profile, err := tenant.ReadOnboarding(ctx, db, user.ID)
	if err != nil {
		return Status{}, err
	}
	if profile.Phone != phone {
		_ = tenant.ClearPhoneVerification(ctx, db, user.ID)
	}
	if profile.WhatsApp != whatsapp {
		_ = tenant.ClearWhatsAppOptIn(ctx, db, user.ID)
	}
	if err := tenant.SetContact(ctx, db, user.ID, phone, whatsapp, timezone, quietStart, quietEnd, input.CallConsent, input.WhatsAppConsent); err != nil {
		return Status{}, err
	}
	if !input.CallConsent {
		_ = tenant.SetCallEnabled(ctx, db, user.ID, false)
	}
	if !input.WhatsAppConsent {
		_ = tenant.SetWhatsAppOptIn(ctx, db, user.ID, false)
	}
	profile, err = tenant.ReadOnboarding(ctx, db, user.ID)
	if err != nil {
		return Status{}, err
	}
	return statusFromProfile(profile, s.cfg), nil
}

func (s *Service) StartVerification(ctx context.Context, clerkUserID string) (Status, error) {
	user, profile, db, err := s.profile(ctx, clerkUserID)
	if err != nil {
		return Status{}, err
	}
	defer db.Close()
	if profile.Phone == "" {
		return Status{}, errors.New("add a phone number first")
	}
	if !s.twilio.VerifyConfigured() {
		return Status{}, errors.New("phone verification is not configured")
	}
	if !s.allowSend(user.ID, "verify", 30*time.Second) {
		return Status{}, errors.New("please wait before requesting another code")
	}
	if err := s.twilio.StartVerification(ctx, profile.Phone); err != nil {
		return Status{}, err
	}
	return statusFromProfile(profile, s.cfg), nil
}

func (s *Service) CheckVerification(ctx context.Context, clerkUserID, code string) (Status, error) {
	user, profile, db, err := s.profile(ctx, clerkUserID)
	if err != nil {
		return Status{}, err
	}
	defer db.Close()
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return Status{}, errors.New("enter the 6-digit code")
	}
	for _, r := range code {
		if r < '0' || r > '9' {
			return Status{}, errors.New("enter the 6-digit code")
		}
	}
	ok, err := s.twilio.CheckVerification(ctx, profile.Phone, code)
	if err != nil {
		return Status{}, err
	}
	if !ok {
		return Status{}, errors.New("that code did not match")
	}
	if err := tenant.SetPhoneVerified(ctx, db, user.ID); err != nil {
		return Status{}, err
	}
	profile, err = tenant.ReadOnboarding(ctx, db, user.ID)
	if err != nil {
		return Status{}, err
	}
	return statusFromProfile(profile, s.cfg), nil
}

func (s *Service) StartWhatsAppOptIn(ctx context.Context, clerkUserID string) (Status, error) {
	user, profile, db, err := s.profile(ctx, clerkUserID)
	if err != nil {
		return Status{}, err
	}
	defer db.Close()
	if profile.PhoneVerifiedAt == "" {
		return Status{}, errors.New("verify your phone number first")
	}
	if profile.WhatsAppConsentAt == "" {
		return Status{}, errors.New("enable WhatsApp consent first")
	}
	if profile.WhatsApp == "" {
		return Status{}, errors.New("add a WhatsApp number first")
	}
	if !s.twilio.WhatsAppConfigured() {
		return Status{}, errors.New("WhatsApp is not configured")
	}
	if !s.allowSend(user.ID, "whatsapp-opt-in", 30*time.Second) {
		return Status{}, errors.New("please wait before trying again")
	}
	s.ensureSender(ctx, user)
	if s.twilio.TemplateConfigured() {
		if _, err := s.twilio.SendWhatsAppTemplate(ctx, profile.WhatsApp, nil); err != nil {
			return Status{}, err
		}
		return statusFromProfile(profile, s.cfg), nil
	}
	instructions := "Open WhatsApp and send the sandbox join code to the Argus WhatsApp number."
	if strings.TrimSpace(s.cfg.TwilioSandboxJoinCode) != "" {
		instructions = fmt.Sprintf("Open WhatsApp and send \"join %s\" to %s.", s.cfg.TwilioSandboxJoinCode, s.cfg.TwilioWhatsAppFrom)
	}
	status := statusFromProfile(profile, s.cfg)
	status.WhatsAppInstructions = instructions
	return status, nil
}

func (s *Service) TestCall(ctx context.Context, clerkUserID string) (CallOutcome, error) {
	user, profile, db, err := s.profile(ctx, clerkUserID)
	if err != nil {
		return CallOutcome{}, err
	}
	defer db.Close()
	return s.CallOwner(ctx, db, user.ID, user.TenantID, profile, "test call", "normal", "This is a test call from Argus. Your urgent call setup is working.")
}

func (s *Service) TestWhatsApp(ctx context.Context, clerkUserID string) (Status, error) {
	_, profile, db, err := s.profile(ctx, clerkUserID)
	if err != nil {
		return Status{}, err
	}
	defer db.Close()
	if profile.WhatsAppOptedInAt == "" {
		return Status{}, errors.New("WhatsApp is not connected yet")
	}
	if _, err := s.twilio.SendWhatsApp(ctx, profile.WhatsApp, "Argus test message. WhatsApp is connected and ready."); err != nil {
		return Status{}, err
	}
	return statusFromProfile(profile, s.cfg), nil
}

func (s *Service) SetCallEnabled(ctx context.Context, clerkUserID string, enabled bool) (Status, error) {
	user, profile, db, err := s.profile(ctx, clerkUserID)
	if err != nil {
		return Status{}, err
	}
	defer db.Close()
	if err := tenant.SetCallEnabled(ctx, db, user.ID, enabled); err != nil {
		return Status{}, err
	}
	profile.CallEnabled = enabled
	return statusFromProfile(profile, s.cfg), nil
}

func (s *Service) SetWhatsAppOptIn(ctx context.Context, clerkUserID string, optedIn bool) (Status, error) {
	user, profile, db, err := s.profile(ctx, clerkUserID)
	if err != nil {
		return Status{}, err
	}
	defer db.Close()
	if err := tenant.SetWhatsAppOptIn(ctx, db, user.ID, optedIn); err != nil {
		return Status{}, err
	}
	profile, err = tenant.ReadOnboarding(ctx, db, user.ID)
	if err != nil {
		return Status{}, err
	}
	return statusFromProfile(profile, s.cfg), nil
}

func (s *Service) CallOwner(ctx context.Context, db *sql.DB, userID, tenantID string, profile tenant.Onboarding, reason, urgency, message string) (CallOutcome, error) {
	if !profile.CallEnabled {
		return CallOutcome{}, errors.New("calls are turned off")
	}
	if profile.CallConsentAt == "" {
		return CallOutcome{}, errors.New("the owner has not consented to calls")
	}
	if profile.Phone == "" || profile.PhoneVerifiedAt == "" {
		return CallOutcome{}, errors.New("the owner phone number is not verified")
	}
	if !s.twilio.VoiceConfigured() {
		return CallOutcome{}, errors.New("voice calls are not configured")
	}
	if strings.TrimSpace(message) == "" {
		message = "Argus needs your attention."
	}
	if reason == "" {
		reason = "urgent update"
	}
	if urgency == "" {
		urgency = "normal"
	}
	if !inAllowedHours(profile, time.Now()) {
		return CallOutcome{}, errors.New("quiet hours are active")
	}
	dayCount, _ := tenant.CountRecentCalls(ctx, db, time.Now().UTC().Add(-24*time.Hour).Format(time.RFC3339Nano))
	limit := 3
	if strings.EqualFold(urgency, "critical") {
		limit = 5
	}
	if dayCount >= limit {
		return CallOutcome{}, errors.New("daily call limit reached")
	}
	recent, _ := tenant.HasRecentCall(ctx, db, time.Now().UTC().Add(-30*time.Minute).Format(time.RFC3339Nano))
	if recent && !strings.EqualFold(urgency, "critical") {
		return CallOutcome{}, errors.New("a call was placed recently")
	}

	logID := id.New("call")
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_ = tenant.InsertCallLog(ctx, db, tenant.CallLog{
		ID:        logID,
		To:        profile.Phone,
		Reason:    reason,
		Urgency:   urgency,
		Status:    "queued",
		CreatedAt: now,
	})
	sid, err := s.twilio.PlaceCall(ctx, profile.Phone, message)
	if err != nil {
		_ = tenant.InsertCallLog(ctx, db, tenant.CallLog{
			ID:        id.New("call"),
			To:        profile.Phone,
			Reason:    reason,
			Urgency:   urgency,
			Status:    "failed",
			Error:     err.Error(),
			CreatedAt: now,
		})
		return CallOutcome{}, err
	}
	_ = s.store.RecordCallRoute(ctx, sid, tenantID, userID, now)
	return CallOutcome{Status: "queued", SID: sid}, nil
}

func (s *Service) SendWhatsApp(ctx context.Context, db *sql.DB, threadID, to, body string) (string, error) {
	to, ok := validate.Phone(to)
	if !ok {
		return "", errors.New("invalid WhatsApp number")
	}
	if strings.TrimSpace(body) == "" {
		return "", errors.New("message body is required")
	}
	if !s.twilio.WhatsAppConfigured() {
		return "", errors.New("WhatsApp is not configured")
	}
	sid, err := s.twilio.SendWhatsApp(ctx, to, body)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	msg := tenant.WhatsAppMessage{
		ID:          id.New("wam"),
		ThreadID:    threadID,
		Direction:   "outbound",
		ProviderSID: sid,
		From:        s.cfg.TwilioWhatsAppFrom,
		To:          to,
		Body:        body,
		Status:      "queued",
		CreatedAt:   now,
	}
	if err != nil {
		msg.Status = "failed"
		msg.Error = err.Error()
	}
	_ = tenant.InsertWhatsAppMessage(ctx, db, msg)
	return sid, err
}

func (s *Service) ensureSender(ctx context.Context, user store.User) {
	from := strings.TrimPrefix(strings.TrimSpace(s.cfg.TwilioWhatsAppFrom), "whatsapp:")
	if from == "" {
		return
	}
	if _, err := s.store.TwilioSenderByPhone(ctx, from); err == nil {
		return
	}
	_ = s.store.UpsertTwilioSender(ctx, store.TwilioSender{
		Phone:     from,
		TenantID:  user.TenantID,
		UserID:    user.ID,
		Kind:      "whatsapp",
		Status:    "active",
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	})
}

func (s *Service) SendWhatsAppTemplate(ctx context.Context, db *sql.DB, threadID, to, templateName string) (string, error) {
	to, ok := validate.Phone(to)
	if !ok {
		return "", errors.New("invalid WhatsApp number")
	}
	if !s.twilio.TemplateConfigured() {
		return "", errors.New("WhatsApp template is not configured")
	}
	sid, err := s.twilio.SendWhatsAppTemplate(ctx, to, nil)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	msg := tenant.WhatsAppMessage{
		ID:           id.New("wam"),
		ThreadID:     threadID,
		Direction:    "outbound",
		ProviderSID:  sid,
		From:         s.cfg.TwilioWhatsAppFrom,
		To:           to,
		TemplateName: templateName,
		Status:       "queued",
		CreatedAt:    now,
	}
	if err != nil {
		msg.Status = "failed"
		msg.Error = err.Error()
	}
	_ = tenant.InsertWhatsAppMessage(ctx, db, msg)
	return sid, err
}

func (s *Service) MarkWhatsAppOptedIn(ctx context.Context, db *sql.DB, userID string) error {
	return tenant.SetWhatsAppOptIn(ctx, db, userID, true)
}

func (s *Service) profile(ctx context.Context, clerkUserID string) (store.User, tenant.Onboarding, *sql.DB, error) {
	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return store.User{}, tenant.Onboarding{}, nil, err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return store.User{}, tenant.Onboarding{}, nil, err
	}
	profile, err := tenant.ReadOnboarding(ctx, db, user.ID)
	if err != nil {
		db.Close()
		return store.User{}, tenant.Onboarding{}, nil, err
	}
	return user, profile, db, nil
}

func (s *Service) allowSend(userID, action string, window time.Duration) bool {
	key := userID + "|" + action
	s.mu.Lock()
	defer s.mu.Unlock()
	last, ok := s.lastSent[key]
	if ok && time.Since(last) < window {
		return false
	}
	s.lastSent[key] = time.Now()
	return true
}

func statusFromProfile(profile tenant.Onboarding, cfg config.Config) Status {
	status := Status{
		Phone:             profile.Phone,
		PhoneVerified:     profile.PhoneVerifiedAt != "",
		CallConsent:       profile.CallConsentAt != "",
		CallEnabled:       profile.CallEnabled,
		WhatsApp:          profile.WhatsApp,
		WhatsAppOptedIn:   profile.WhatsAppOptedInAt != "",
		WhatsAppConsent:   profile.WhatsAppConsentAt != "",
		WhatsAppPending:   profile.WhatsAppConsentAt != "" && profile.WhatsAppOptedInAt == "" && profile.WhatsAppOptedOutAt == "",
		Timezone:          profile.Timezone,
		QuietHoursStart:   profile.QuietHoursStart,
		QuietHoursEnd:     profile.QuietHoursEnd,
		CallsAvailable:    profile.PhoneVerifiedAt != "" && profile.CallConsentAt != "" && profile.CallEnabled && cfg.TwilioAccountSID != "" && cfg.TwilioVoiceFrom != "",
		WhatsAppAvailable: profile.WhatsAppOptedInAt != "" && cfg.TwilioAccountSID != "" && cfg.TwilioWhatsAppFrom != "",
	}
	if status.Timezone == "" {
		status.Timezone = "Africa/Johannesburg"
	}
	if status.QuietHoursStart == "" {
		status.QuietHoursStart = "21:00"
	}
	if status.QuietHoursEnd == "" {
		status.QuietHoursEnd = "08:00"
	}
	return status
}

func inAllowedHours(profile tenant.Onboarding, now time.Time) bool {
	loc, err := time.LoadLocation(profile.Timezone)
	if err != nil || loc == nil {
		loc = time.UTC
	}
	local := now.In(loc)
	start, err := time.Parse("15:04", profile.QuietHoursStart)
	if err != nil {
		return true
	}
	end, err := time.Parse("15:04", profile.QuietHoursEnd)
	if err != nil {
		return true
	}
	current := local.Hour()*60 + local.Minute()
	startMin := start.Hour()*60 + start.Minute()
	endMin := end.Hour()*60 + end.Minute()
	if startMin == endMin {
		return true
	}
	if startMin < endMin {
		return current < startMin || current >= endMin
	}
	return current < startMin && current >= endMin
}
