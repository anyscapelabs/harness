package httpapi

import (
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"strings"

	"argus-harness/apps/api/internal/auth"
	"argus-harness/apps/api/internal/chat"
	"argus-harness/apps/api/internal/config"
	"argus-harness/apps/api/internal/geo"
	"argus-harness/apps/api/internal/onboarding"
	"argus-harness/apps/api/internal/ratelimit"
	"argus-harness/apps/api/internal/store"
	"argus-harness/apps/api/internal/tenant"
	"argus-harness/apps/api/internal/triggers"

	"github.com/clerk/clerk-sdk-go/v2"
	"github.com/go-chi/chi/v5"
)

type Server struct {
	cfg           config.Config
	store         *store.Store
	tenants       *tenant.Provisioner
	auth          *auth.Service
	onboarding    *onboarding.Service
	chat          *chat.Service
	triggers      *triggers.Service
	geo           *geo.Resolver
	startLimiter  *ratelimit.Limiter
	verifyLimiter *ratelimit.Limiter
}

func New(cfg config.Config, control *store.Store, tenants *tenant.Provisioner, authService *auth.Service, onboardingService *onboarding.Service, chatService *chat.Service, triggersService *triggers.Service, geoResolver *geo.Resolver) *Server {
	return &Server{
		cfg:           cfg,
		store:         control,
		tenants:       tenants,
		auth:          authService,
		onboarding:    onboardingService,
		chat:          chatService,
		triggers:      triggersService,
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
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireAuth())
		r.Get("/v1/auth/me", s.me)
		r.Post("/v1/onboarding/about", s.onboardingAbout)
		r.Post("/v1/onboarding/business", s.onboardingBusiness)
		r.Post("/v1/onboarding/complete", s.onboardingComplete)
		r.Get("/v1/chat/state", s.chatState)
		r.Post("/v1/chat/messages", s.chatSend)
		r.Post("/v1/chat/approvals/{id}/resolve", s.chatResolveApproval)
		r.Post("/v1/integrations/connect", s.integrationConnect)
		r.Post("/v1/integrations/confirm", s.integrationConfirm)
		r.Post("/v1/integrations/activate", s.integrationActivate)
		r.Get("/v1/permissions", s.permissionsList)
		r.Put("/v1/permissions", s.permissionsUpdate)
		r.Post("/v1/assets/logo", s.uploadLogo)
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
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, OPTIONS")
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
	if err := s.triggers.HandleComposioWebhook(r.Context(), sig, raw); err != nil {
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
	if contentType == "" {
		contentType = "image/png"
	}
	logoURL, err := s.chat.UploadLogo(r.Context(), claims.Subject, contentType, data)
	if err != nil {
		log.Printf("upload logo: %v", err)
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"logo_url": logoURL})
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
