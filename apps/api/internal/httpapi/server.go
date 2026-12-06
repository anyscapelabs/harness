package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"argus-harness/apps/api/internal/auth"
	"argus-harness/apps/api/internal/chat"
	"argus-harness/apps/api/internal/config"
	"argus-harness/apps/api/internal/contact"
	"argus-harness/apps/api/internal/events"
	"argus-harness/apps/api/internal/geo"
	"argus-harness/apps/api/internal/onboarding"
	"argus-harness/apps/api/internal/ratelimit"
	"argus-harness/apps/api/internal/store"
	"argus-harness/apps/api/internal/tenant"
	"argus-harness/apps/api/internal/triggers"
	"argus-harness/apps/api/internal/twiliohook"

	"github.com/clerk/clerk-sdk-go/v2"
	clerkhttp "github.com/clerk/clerk-sdk-go/v2/http"
	"github.com/go-chi/chi/v5"
)

type Server struct {
	cfg           config.Config
	store         *store.Store
	tenants       *tenant.Provisioner
	auth          *auth.Service
	onboarding    *onboarding.Service
	chat          *chat.Service
	contact       *contact.Service
	triggers      *triggers.Service
	twilioHook    *twiliohook.Service
	geo           *geo.Resolver
	startLimiter  *ratelimit.Limiter
	verifyLimiter *ratelimit.Limiter
}

func New(cfg config.Config, control *store.Store, tenants *tenant.Provisioner, authService *auth.Service, onboardingService *onboarding.Service, chatService *chat.Service, contactService *contact.Service, triggersService *triggers.Service, twilioHookService *twiliohook.Service, geoResolver *geo.Resolver) *Server {
	return &Server{
		cfg:           cfg,
		store:         control,
		tenants:       tenants,
		auth:          authService,
		onboarding:    onboardingService,
		chat:          chatService,
		contact:       contactService,
		triggers:      triggersService,
		twilioHook:    twilioHookService,
		geo:           geoResolver,
		startLimiter:  ratelimit.New(cfg.AuthRequestLimit, cfg.AuthRequestWindow),
		verifyLimiter: ratelimit.New(cfg.AuthVerifyLimit, cfg.AuthVerifyWindow),
	}
}

func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(s.cors)
	r.Get("/v1/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	r.Post("/v1/auth/email/start", s.startEmail)
	r.Post("/v1/auth/email/verify", s.verifyEmail)
	r.Post("/v1/webhooks/composio", s.composioWebhook)
	r.Post("/v1/webhooks/twilio/whatsapp", s.twilioWhatsAppWebhook)
	r.Post("/v1/webhooks/twilio/voice", s.twilioVoiceWebhook)
	r.Post("/v1/webhooks/twilio/voice/status", s.twilioVoiceStatusWebhook)
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireAuth())
		r.Get("/v1/auth/me", s.me)
		r.Post("/v1/onboarding/about", s.onboardingAbout)
		r.Post("/v1/onboarding/business", s.onboardingBusiness)
		r.Post("/v1/onboarding/contact", s.onboardingContact)
		r.Post("/v1/onboarding/complete", s.onboardingComplete)
		r.Get("/v1/inbox", s.inboxList)
		r.Post("/v1/inbox/{id}/action", s.inboxAction)
		r.Get("/v1/routines", s.routinesList)
		r.Post("/v1/routines", s.routinesCreate)
		r.Post("/v1/routines/{id}/status", s.routinesStatus)
		r.Post("/v1/routines/{id}/run", s.routinesRun)
		r.Delete("/v1/routines/{id}", s.routinesDelete)
		r.Get("/v1/contact", s.contactGet)
		r.Put("/v1/contact", s.contactSave)
		r.Post("/v1/contact/verify/start", s.contactVerifyStart)
		r.Post("/v1/contact/verify/check", s.contactVerifyCheck)
		r.Post("/v1/contact/whatsapp/opt-in", s.contactWhatsAppOptIn)
		r.Post("/v1/contact/whatsapp/disconnect", s.contactWhatsAppDisconnect)
		r.Post("/v1/contact/test-call", s.contactTestCall)
		r.Post("/v1/contact/test-whatsapp", s.contactTestWhatsApp)
		r.Post("/v1/contact/call-enabled", s.contactCallEnabled)
		r.Get("/v1/usage", s.tokenUsage)
		r.Get("/v1/chat/state", s.chatState)
		r.Post("/v1/chat/messages", s.chatSend)
		r.Post("/v1/chat/approvals/{id}/resolve", s.chatResolveApproval)
		r.Post("/v1/chat/drafts/{id}/send", s.chatSendDraft)
		r.Post("/v1/chat/whatsapp-drafts/{id}/send", s.chatSendWhatsAppDraft)
		r.Get("/v1/toolkits", s.toolkitsList)
		r.Get("/v1/triggers/watchers", s.listWatchers)
		r.Post("/v1/integrations/connect", s.integrationConnect)
		r.Post("/v1/integrations/confirm", s.integrationConfirm)
		r.Post("/v1/integrations/activate", s.integrationActivate)
		r.Get("/v1/permissions", s.permissionsList)
		r.Put("/v1/permissions", s.permissionsUpdate)
		r.Post("/v1/assets/logo", s.uploadLogo)
		r.Post("/v1/assets", s.uploadAsset)
	})
	// Real-time stream. Native EventSource cannot send headers, so the Clerk
	// token may be supplied as access_token/token query param.
	r.Group(func(r chi.Router) {
		r.Use(clerkhttp.RequireHeaderAuthorization(clerkhttp.AuthorizationJWTExtractor(sseTokenExtractor)))
		r.Get("/v1/events/stream", s.eventStream)
	})
	return r
}

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && s.originAllowed(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) originAllowed(origin string) bool {
	for _, allowed := range s.cfg.WebOrigins {
		if origin == allowed {
			return true
		}
	}
	return false
}

func (s *Server) startEmail(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email      string `json:"email"`
		DeviceID   string `json:"device_id"`
		DeviceName string `json:"device_name"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	if !s.startLimiter.Allow(clientIP(r) + "|" + strings.ToLower(strings.TrimSpace(body.Email))) {
		writeError(w, http.StatusTooManyRequests, "too many requests")
		return
	}
	result, err := s.auth.StartEmail(r.Context(), auth.StartRequest{
		Email:      body.Email,
		DeviceID:   body.DeviceID,
		DeviceName: body.DeviceName,
		IP:         clientIP(r),
		UserAgent:  r.UserAgent(),
	})
	if err != nil {
		log.Printf("auth start: %v", err)
		writeError(w, http.StatusUnprocessableEntity, "unable to start verification")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"challenge_id": result.ChallengeID,
		"email":        result.Email,
	})
}

func (s *Server) verifyEmail(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ChallengeID string `json:"challenge_id"`
		Code        string `json:"code"`
		DeviceID    string `json:"device_id"`
		DeviceName  string `json:"device_name"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	if !s.verifyLimiter.Allow(clientIP(r) + "|" + body.ChallengeID) {
		writeError(w, http.StatusTooManyRequests, "too many requests")
		return
	}
	result, err := s.auth.VerifyEmail(r.Context(), auth.VerifyRequest{
		ChallengeID: body.ChallengeID,
		Code:        body.Code,
		DeviceID:    body.DeviceID,
		DeviceName:  body.DeviceName,
		IP:          clientIP(r),
		UserAgent:   r.UserAgent(),
	})
	if err != nil {
		log.Printf("auth verify: %v", err)
		writeError(w, http.StatusUnprocessableEntity, "unable to verify code")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ticket":     result.Ticket,
		"next_path":  result.NextPath,
		"created":    result.Created,
		"tenant_id":  result.TenantID,
		"flow_token": result.FlowToken,
		"email":      result.Email,
	})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	logEvent := r.URL.Query().Get("event") == "login"
	result, err := s.auth.Me(r.Context(), claims.Subject, auth.StartRequest{
		DeviceID:   r.URL.Query().Get("device_id"),
		DeviceName: r.URL.Query().Get("device_name"),
		IP:         clientIP(r),
		UserAgent:  r.UserAgent(),
	}, logEvent)
	if err != nil {
		log.Printf("auth me: %v", err)
		writeError(w, http.StatusUnprocessableEntity, "unable to load account")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user": map[string]string{
			"id":               result.User.ID,
			"email":            result.User.Email,
			"tenant_id":        result.User.TenantID,
			"onboarding_state": result.User.OnboardingState,
		},
		"next_path": result.NextPath,
		"created":   result.Created,
		"tenant_id": result.TenantID,
	})
}

func (s *Server) onboardingAbout(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body struct {
		FirstName string `json:"first_name"`
		Surname   string `json:"surname"`
		Flow      string `json:"flow"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	result, err := s.onboarding.About(r.Context(), claims.Subject, onboarding.AboutRequest{
		FirstName: body.FirstName,
		Surname:   body.Surname,
		Flow:      body.Flow,
	})
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid onboarding data")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"next_path": result.NextPath, "state": result.State})
}

func (s *Server) onboardingBusiness(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body struct {
		BusinessName   string   `json:"business_name"`
		Category       string   `json:"category"`
		CustomCategory string   `json:"custom_category"`
		Currencies     []string `json:"currencies"`
		Country        string   `json:"country"`
		Flow           string   `json:"flow"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	result, err := s.onboarding.Business(r.Context(), claims.Subject, onboarding.BusinessRequest{
		BusinessName:   body.BusinessName,
		Category:       body.Category,
		CustomCategory: body.CustomCategory,
		Currencies:     body.Currencies,
		Country:        body.Country,
		Flow:           body.Flow,
	})
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid onboarding data")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"next_path": result.NextPath, "state": result.State})
}

func (s *Server) onboardingContact(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body struct {
		Phone           string `json:"phone"`
		WhatsApp        string `json:"whatsapp"`
		CallConsent     bool   `json:"call_consent"`
		WhatsAppConsent bool   `json:"whatsapp_consent"`
		Timezone        string `json:"timezone"`
		QuietHoursStart string `json:"quiet_hours_start"`
		QuietHoursEnd   string `json:"quiet_hours_end"`
		Flow            string `json:"flow"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	result, err := s.onboarding.Contact(r.Context(), claims.Subject, onboarding.ContactRequest{
		Phone: body.Phone, WhatsApp: body.WhatsApp, CallConsent: body.CallConsent,
		WhatsAppConsent: body.WhatsAppConsent, Timezone: body.Timezone,
		QuietHoursStart: body.QuietHoursStart, QuietHoursEnd: body.QuietHoursEnd, Flow: body.Flow,
	})
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"next_path": result.NextPath, "state": result.State})
}

func (s *Server) inboxList(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	filter := r.URL.Query().Get("filter")
	if filter == "" {
		filter = "open"
	}
	items, err := s.chat.ListInbox(r.Context(), claims.Subject, filter)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) inboxAction(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body struct {
		Action string `json:"action"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	items, err := s.chat.InboxAction(r.Context(), claims.Subject, chi.URLParam(r, "id"), body.Action)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) routinesList(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	items, err := s.chat.ListRoutines(r.Context(), claims.Subject)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"routines": items})
}

func (s *Server) routinesCreate(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body chat.RoutineInput
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	items, err := s.chat.CreateRoutine(r.Context(), claims.Subject, body)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"routines": items})
}

func (s *Server) routinesStatus(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	items, err := s.chat.SetRoutineStatus(r.Context(), claims.Subject, chi.URLParam(r, "id"), body.Status)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"routines": items})
}

func (s *Server) routinesRun(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	items, err := s.chat.RunRoutine(r.Context(), claims.Subject, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"routines": items})
}

func (s *Server) routinesDelete(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	items, err := s.chat.DeleteRoutine(r.Context(), claims.Subject, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"routines": items})
}

func (s *Server) contactGet(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	status, err := s.contact.Get(r.Context(), claims.Subject)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) contactSave(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body contact.SaveInput
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	status, err := s.contact.Save(r.Context(), claims.Subject, body)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) contactVerifyStart(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	status, err := s.contact.StartVerification(r.Context(), claims.Subject)
	if err != nil {
		log.Printf("contact verify start: %v", err)
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) contactVerifyCheck(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	status, err := s.contact.CheckVerification(r.Context(), claims.Subject, body.Code)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) contactWhatsAppOptIn(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	status, err := s.contact.StartWhatsAppOptIn(r.Context(), claims.Subject)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) contactWhatsAppDisconnect(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	status, err := s.contact.SetWhatsAppOptIn(r.Context(), claims.Subject, false)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) contactTestCall(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	outcome, err := s.contact.TestCall(r.Context(), claims.Subject)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, outcome)
}

func (s *Server) contactTestWhatsApp(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	status, err := s.contact.TestWhatsApp(r.Context(), claims.Subject)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) contactCallEnabled(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	status, err := s.contact.SetCallEnabled(r.Context(), claims.Subject, body.Enabled)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) twilioWhatsAppWebhook(w http.ResponseWriter, r *http.Request) {
	if err := s.twilioHook.HandleWhatsApp(w, r); err != nil {
		log.Printf("twilio whatsapp webhook: %v", err)
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "accepted"})
}

func (s *Server) twilioVoiceWebhook(w http.ResponseWriter, r *http.Request) {
	if err := s.twilioHook.HandleVoice(w, r); err != nil {
		log.Printf("twilio voice webhook: %v", err)
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
}

func (s *Server) twilioVoiceStatusWebhook(w http.ResponseWriter, r *http.Request) {
	if err := s.twilioHook.HandleVoiceStatus(w, r); err != nil {
		log.Printf("twilio voice status webhook: %v", err)
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) onboardingComplete(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body struct {
		Flow string `json:"flow"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	result, err := s.onboarding.Complete(r.Context(), claims.Subject, body.Flow)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "unable to complete onboarding")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"next_path": result.NextPath, "state": result.State})
}

func (s *Server) tokenUsage(w http.ResponseWriter, r *http.Request) {
	claims, err := s.auth.SessionClaims(r.Context())
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	user, err := s.store.UserByClerkID(r.Context(), claims.Subject)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	db, _, err := s.tenants.DB(r.Context(), user)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to open tenant")
		return
	}
	defer db.Close()
	usage, err := tenant.ReadTokenUsage(r.Context(), db, user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load usage")
		return
	}
	writeJSON(w, http.StatusOK, usage)
}

func (s *Server) chatState(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	result, err := s.chat.State(r.Context(), claims.Subject)
	if err != nil {
		log.Printf("chat state: %v", err)
		writeError(w, http.StatusUnprocessableEntity, "unable to load chat")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) chatSend(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body struct {
		Content string `json:"content"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	result, err := s.chat.SendMessage(r.Context(), claims.Subject, body.Content)
	if err != nil {
		log.Printf("chat send: %v", err)
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) toolkitsList(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	toolkits, err := s.chat.ListToolkits(r.Context())
	if err != nil {
		log.Printf("toolkits list: %v", err)
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"toolkits": toolkits})
}

func (s *Server) integrationConnect(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body struct {
		Provider    string `json:"provider"`
		RedirectURL string `json:"redirect_url"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	result, err := s.chat.ConnectIntegration(r.Context(), claims.Subject, body.Provider, body.RedirectURL)
	if err != nil {
		log.Printf("integration connect: %v", err)
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) integrationConfirm(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body struct {
		Provider string `json:"provider"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	result, err := s.chat.ConfirmIntegration(r.Context(), claims.Subject, body.Provider)
	if err != nil {
		log.Printf("integration confirm: %v", err)
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) integrationActivate(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body struct {
		Provider string `json:"provider"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	result, err := s.chat.ActivateIntegration(r.Context(), claims.Subject, body.Provider)
	if err != nil {
		log.Printf("integration activate: %v", err)
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) chatResolveApproval(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body struct {
		Decision string `json:"decision"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	approvalID := chi.URLParam(r, "id")
	result, err := s.chat.ResolveApproval(r.Context(), claims.Subject, approvalID, body.Decision)
	if err != nil {
		log.Printf("chat resolve approval: %v", err)
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) chatSendDraft(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body chat.SendDraftInput
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	draftID := chi.URLParam(r, "id")
	result, err := s.chat.SendDraft(r.Context(), claims.Subject, draftID, body)
	if err != nil {
		log.Printf("chat send draft: %v", err)
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) chatSendWhatsAppDraft(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body chat.SendWhatsAppDraftInput
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	draftID := chi.URLParam(r, "id")
	result, err := s.chat.SendWhatsAppDraft(r.Context(), claims.Subject, draftID, body)
	if err != nil {
		log.Printf("chat send whatsapp draft: %v", err)
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) permissionsList(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	items, err := s.chat.ListPermissions(r.Context(), claims.Subject)
	if err != nil {
		log.Printf("permissions list: %v", err)
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"permissions": items})
}

func (s *Server) permissionsUpdate(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body struct {
		Action string `json:"action"`
		Mode   string `json:"mode"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid request")
		return
	}
	items, err := s.chat.UpdatePermission(r.Context(), claims.Subject, body.Action, body.Mode)
	if err != nil {
		log.Printf("permissions update: %v", err)
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"permissions": items})
}

func (s *Server) listWatchers(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	user, err := s.store.UserByClerkID(r.Context(), claims.Subject)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	watchers, err := s.triggers.ListWatchers(r.Context(), user.ID, r.URL.Query().Get("provider"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load watchers")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"watchers": watchers})
}

func (s *Server) composioWebhook(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	sig := r.Header.Get("webhook-signature")
	if sig == "" {
		sig = r.Header.Get("X-Composio-Signature")
	}
	if err := s.triggers.HandleComposioWebhook(r.Context(), sig, raw, strings.TrimSpace(r.Header.Get("webhook-id")), strings.TrimSpace(r.Header.Get("webhook-timestamp"))); err != nil {
		log.Printf("composio webhook: %v", err)
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "accepted"})
}

func (s *Server) uploadLogo(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if err := r.ParseMultipartForm(5 << 20); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid multipart upload")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "file is required")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 5<<20))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "unable to read file")
		return
	}
	contentType := header.Header.Get("Content-Type")
	logoURL, err := s.chat.UploadLogo(r.Context(), claims.Subject, contentType, data)
	if err != nil {
		log.Printf("upload logo: %v", err)
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"logo_url": logoURL})
}

func (s *Server) uploadAsset(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid multipart upload")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "file is required")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 10<<20))
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "unable to read file")
		return
	}
	contentType := header.Header.Get("Content-Type")
	result, err := s.chat.UploadAsset(r.Context(), claims.Subject, header.Filename, contentType, data)
	if err != nil {
		log.Printf("upload asset: %v", err)
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func readJSON(r *http.Request, target any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func clientIP(r *http.Request) string {
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		if first, _, ok := strings.Cut(forwarded, ","); ok {
			return strings.TrimSpace(first)
		}
		return strings.TrimSpace(forwarded)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) Shutdown() error {
	return s.store.Close()
}

func sseTokenExtractor(r *http.Request) string {
	if h := strings.TrimSpace(r.Header.Get("Authorization")); h != "" {
		return strings.TrimPrefix(h, "Bearer ")
	}
	if t := strings.TrimSpace(r.URL.Query().Get("access_token")); t != "" {
		return t
	}
	return strings.TrimSpace(r.URL.Query().Get("token"))
}

// eventStream is a Server-Sent Events stream of real-time updates. Events are
// hints to re-fetch authoritative state; a resync event asks clients to reload.
func (s *Server) eventStream(w http.ResponseWriter, r *http.Request) {
	claims, ok := clerk.SessionClaimsFromContext(r.Context())
	if !ok || claims == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	user, err := s.store.UserByClerkID(r.Context(), claims.Subject)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	// Long-lived stream: clear the server write timeout for this connection.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "retry: 3000\n\n")
	flusher.Flush()

	ch, cancel := events.Default.Subscribe(user.ID)
	defer cancel()

	// Send an initial resync so a (re)connecting client always syncs state.
	writeSSE(w, events.Event{Type: events.TypeResync, UserID: user.ID, TenantID: user.TenantID, Time: time.Now().UTC().Format(time.RFC3339Nano)})
	flusher.Flush()

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if err := writeSSE(w, ev); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeSSE(w http.ResponseWriter, ev events.Event) error {
	data, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	if ev.ID != "" {
		if _, err := fmt.Fprintf(w, "id: %s\n", ev.ID); err != nil {
			return err
		}
	}
	if ev.Type != "" {
		if _, err := fmt.Fprintf(w, "event: %s\n", ev.Type); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(w, "data: %s\n\n", data)
	return err
}
