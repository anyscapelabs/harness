package chat

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"argus-harness/apps/api/internal/agent"
	"argus-harness/apps/api/internal/composio"
	"argus-harness/apps/api/internal/computer"
	"argus-harness/apps/api/internal/id"
	"argus-harness/apps/api/internal/memory"
	"argus-harness/apps/api/internal/storage"
	"argus-harness/apps/api/internal/store"
	"argus-harness/apps/api/internal/tenant"
	"argus-harness/apps/api/internal/triggers"
)

type Service struct {
	store    *store.Store
	tenants  *tenant.Provisioner
	composio *composio.Client
	memory   *memory.Service
	r2       *storage.R2
	agent    *agent.Runner
	computer *computer.Computer
	triggers *triggers.Service
}

type StateResult struct {
	AgentOnboarding bool                 `json:"agent_onboarding"`
	JustSeeded      bool                 `json:"just_seeded"`
	JobActive       bool                 `json:"job_active"`
	FirstName       string               `json:"first_name"`
	BusinessName    string               `json:"business_name"`
	Messages        []tenant.ChatMessage `json:"messages"`
	Integrations    []tenant.Integration `json:"integrations"`
}

type ConnectResult struct {
	Provider string `json:"provider"`
	Status   string `json:"status"`
	AuthURL  string `json:"auth_url,omitempty"`
}

func NewService(control *store.Store, tenants *tenant.Provisioner, composioClient *composio.Client, memoryService *memory.Service, r2 *storage.R2, runner *agent.Runner, comp *computer.Computer, trig *triggers.Service) *Service {
	return &Service{
		store:    control,
		tenants:  tenants,
		composio: composioClient,
		memory:   memoryService,
		r2:       r2,
		agent:    runner,
		computer: comp,
		triggers: trig,
	}
}

func (s *Service) State(ctx context.Context, clerkUserID string) (StateResult, error) {
	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return StateResult{}, err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return StateResult{}, err
	}
	defer db.Close()

	profile, err := tenant.ReadOnboarding(ctx, db, user.ID)
	if err != nil {
		return StateResult{}, err
	}

	messages, err := tenant.ListChatMessages(ctx, db)
	if err != nil {
		return StateResult{}, err
	}

	justSeeded := false
	if !profile.AgentOnboarding && len(messages) == 0 {
		if err := s.seedOnboardingMessages(ctx, db, profile); err != nil {
			return StateResult{}, err
		}
		justSeeded = true
		messages, err = tenant.ListChatMessages(ctx, db)
		if err != nil {
			return StateResult{}, err
		}
	}

	s.enrichConnectionCards(ctx, db, messages)

	integrations, err := tenant.ListIntegrations(ctx, db)
	if err != nil {
		return StateResult{}, err
	}
	jobActive, _ := s.store.HasActiveJob(ctx, user.TenantID)

	return StateResult{
		AgentOnboarding: profile.AgentOnboarding,
		JustSeeded:      justSeeded,
		JobActive:       jobActive,
		FirstName:       profile.FirstName,
		BusinessName:    profile.BusinessName,
		Messages:        visibleMessages(messages),
		Integrations:    integrations,
	}, nil
}

func (s *Service) ConnectIntegration(ctx context.Context, clerkUserID, provider, redirectURL string) (ConnectResult, error) {
	provider = normalizeProvider(provider)
	if provider == "" {
		return ConnectResult{}, errors.New("provider is required")
	}
	if !s.composio.Configured() {
		return ConnectResult{}, errors.New("composio api key is not configured")
	}

	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return ConnectResult{}, err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return ConnectResult{}, err
	}
	defer db.Close()

	if _, err := s.composio.Toolkit(ctx, provider); err != nil {
		return ConnectResult{}, err
	}
	authConfigID, err := s.composio.ResolveAuthConfigID(ctx, provider)
	if err != nil {
		return ConnectResult{}, err
	}
	link, err := s.composio.CreateLink(ctx, authConfigID, user.ID, redirectURL)
	if err != nil {
		return ConnectResult{}, err
	}

	if err := tenant.UpsertIntegration(ctx, db, tenant.Integration{
		Provider:   provider,
		Status:     "pending",
		ExternalID: link.ConnectedAccountID,
		AuthURL:    link.RedirectURL,
		UpdatedAt:  time.Now().UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return ConnectResult{}, err
	}
	return ConnectResult{Provider: provider, Status: "pending", AuthURL: link.RedirectURL}, nil
}

// ConfirmIntegration acknowledges the connection immediately without waiting for Composio MCP activation.
func (s *Service) ConfirmIntegration(ctx context.Context, clerkUserID, provider string) (StateResult, error) {
	provider = normalizeProvider(provider)
	if provider == "" {
		return StateResult{}, errors.New("provider is required")
	}

	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return StateResult{}, err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return StateResult{}, err
	}
	defer db.Close()

	profile, err := tenant.ReadOnboarding(ctx, db, user.ID)
	if err != nil {
		return StateResult{}, err
	}

	existing := findIntegration(ctx, db, provider)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if err := tenant.UpsertIntegration(ctx, db, tenant.Integration{
		Provider:   provider,
		Status:     "activating",
		ExternalID: existing.ExternalID,
		AuthURL:    existing.AuthURL,
		UpdatedAt:  now,
	}); err != nil {
		return StateResult{}, err
	}

	displayName := provider
	logo := composio.LogoURL(provider)
	if tk, tkErr := s.composio.Toolkit(ctx, provider); tkErr == nil {
		displayName = tk.Name
		logo = tk.Logo
	} else if provider == "googlesuper" {
		displayName = "Google Super"
	}

	messages, err := tenant.ListChatMessages(ctx, db)
	if err != nil {
		return StateResult{}, err
	}
	for _, msg := range messages {
		if msg.Kind == "connection_card" {
			var card map[string]string
			if json.Unmarshal([]byte(msg.Payload), &card) == nil && normalizeProvider(card["provider"]) == provider {
				payload, _ := json.Marshal(map[string]string{
					"provider": provider,
					"name":     displayName,
					"icon":     provider,
					"logo":     logo,
					"status":   "connected",
				})
				_ = tenant.UpdateChatMessagePayload(ctx, db, msg.ID, string(payload))
			}
		}
	}

	ack := fmt.Sprintf("Got it, %s is connected.", displayName)
	if err := tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
		ID:        id.New("msg"),
		Role:      "assistant",
		Kind:      "text",
		Content:   ack,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return StateResult{}, err
	}

	finalMessages, err := tenant.ListChatMessages(ctx, db)
	if err != nil {
		return StateResult{}, err
	}
	integrations, err := tenant.ListIntegrations(ctx, db)
	if err != nil {
		return StateResult{}, err
	}

	return StateResult{
		AgentOnboarding: profile.AgentOnboarding,
		FirstName:       profile.FirstName,
		BusinessName:    profile.BusinessName,
		Messages:        visibleMessages(finalMessages),
		Integrations:    integrations,
	}, nil
}

// ActivateIntegration waits for Composio to become ACTIVE, then triggers the model's proactive follow-up suggestion.
func (s *Service) ActivateIntegration(ctx context.Context, clerkUserID, provider string) (StateResult, error) {
	provider = normalizeProvider(provider)
	if provider == "" {
		return StateResult{}, errors.New("provider is required")
	}

	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return StateResult{}, err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return StateResult{}, err
	}
	defer db.Close()

	profile, err := tenant.ReadOnboarding(ctx, db, user.ID)
	if err != nil {
		return StateResult{}, err
	}

	existing := findIntegration(ctx, db, provider)
	_, _ = s.composio.WaitForActive(ctx, user.ID, provider, existing.ExternalID, 15*time.Second)

	now := time.Now().UTC().Format(time.RFC3339Nano)
	if err := tenant.UpsertIntegration(ctx, db, tenant.Integration{
		Provider:   provider,
		Status:     "connected",
		ExternalID: existing.ExternalID,
		UpdatedAt:  now,
	}); err != nil {
		return StateResult{}, err
	}
	if s.triggers != nil {
		s.triggers.EnsureWatchers(ctx, user.ID, provider, existing.ExternalID)
	}

	_ = tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
		ID:         id.New("msg"),
		Role:       "tool",
		Kind:       "hidden",
		ToolName:   "integration_active",
		ToolCallID: id.New("call"),
		Content:    fmt.Sprintf(`{"provider":%q,"status":"ACTIVE"}`, provider),
		CreatedAt:  now,
	})

	suggestion := "Would you like me to take a look at your emails?"
	if provider != "googlesuper" {
		suggestion = fmt.Sprintf("Your %s tools are active now. Want me to check anything in there for you?", provider)
	}
	if s.agent.Configured() {
		summary, history, memories := s.prepareContext(ctx, db, user.TenantID, provider+" connected")
		integrations, _ := tenant.ListIntegrations(ctx, db)
		directive := fmt.Sprintf("The user's %s integration is now ACTIVE in Composio. Do not repeat the acknowledgement you just sent. In one short raw-text sentence, suggest a helpful first action (for Google, e.g. 'Would you like me to take a look at your emails?').", provider)
		if generated, genErr := s.agent.Run(ctx, db, agent.RunInput{
			UserID:        user.ID,
			TenantID:      user.TenantID,
			Profile:       profile,
			ThreadSummary: summary,
			Memories:      memories,
			History:       history,
			Integrations:  integrations,
			Directive:     directive,
		}); genErr == nil && generated != "" {
			suggestion = generated
		}
	}

	if err := tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
		ID:        id.New("msg"),
		Role:      "assistant",
		Kind:      "text",
		Content:   suggestion,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return StateResult{}, err
	}

	if !profile.AgentOnboarding {
		if err := tenant.SetAgentOnboarding(ctx, db, user.ID, true); err != nil {
			return StateResult{}, err
		}
		profile.AgentOnboarding = true
	}

	finalMessages, err := tenant.ListChatMessages(ctx, db)
	if err != nil {
		return StateResult{}, err
	}
	integrations, err := tenant.ListIntegrations(ctx, db)
	if err != nil {
		return StateResult{}, err
	}

	return StateResult{
		AgentOnboarding: profile.AgentOnboarding,
		FirstName:       profile.FirstName,
		BusinessName:    profile.BusinessName,
		Messages:        visibleMessages(finalMessages),
		Integrations:    integrations,
	}, nil
}

func (s *Service) SendMessage(ctx context.Context, clerkUserID, content string) (StateResult, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return StateResult{}, errors.New("message cannot be empty")
	}

	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return StateResult{}, err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return StateResult{}, err
	}
	defer db.Close()

	profile, err := tenant.ReadOnboarding(ctx, db, user.ID)
	if err != nil {
		return StateResult{}, err
	}

	if err := tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
		ID:        id.New("msg"),
		Role:      "user",
		Kind:      "text",
		Content:   content,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return StateResult{}, err
	}

	jobPayload, _ := json.Marshal(map[string]string{"content": content})
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if err := s.store.EnqueueJob(ctx, store.AgentJob{
		ID:          id.New("job"),
		TenantID:    user.TenantID,
		ClerkUserID: user.ClerkUserID,
		UserID:      user.ID,
		Source:      "chat",
		Payload:     string(jobPayload),
		Status:      "queued",
		CreatedAt:   now,
		UpdatedAt:   now,
	}); err != nil {
		return StateResult{}, err
	}
	s.computer.Wake()

	integrations, err := tenant.ListIntegrations(ctx, db)
	if err != nil {
		return StateResult{}, err
	}
	finalMessages, err := tenant.ListChatMessages(ctx, db)
	if err != nil {
		return StateResult{}, err
	}

	return StateResult{
		AgentOnboarding: profile.AgentOnboarding,
		JobActive:       true,
		FirstName:       profile.FirstName,
		BusinessName:    profile.BusinessName,
		Messages:        visibleMessages(finalMessages),
		Integrations:    integrations,
	}, nil
}

func (s *Service) ListPermissions(ctx context.Context, clerkUserID string) ([]tenant.ToolPermission, error) {
	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return nil, err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	saved, err := tenant.ListToolPermissions(ctx, db)
	if err != nil {
		return nil, err
	}
	defaults := []string{"send_message", "financial_action", "delete_record", "external_write"}
	byAction := make(map[string]tenant.ToolPermission, len(saved))
	for _, item := range saved {
		byAction[item.Action] = item
	}
	out := make([]tenant.ToolPermission, 0, len(defaults)+len(saved))
	for _, action := range defaults {
		if item, ok := byAction[action]; ok {
			out = append(out, item)
			delete(byAction, action)
		} else {
			out = append(out, tenant.ToolPermission{Action: action, Mode: "ask_always"})
		}
	}
	for _, item := range byAction {
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) UpdatePermission(ctx context.Context, clerkUserID, action, mode string) ([]tenant.ToolPermission, error) {
	action = strings.TrimSpace(action)
	if action == "" {
		return nil, errors.New("action is required")
	}
	if mode != "ask_always" && mode != "never_ask" {
		return nil, errors.New("mode must be ask_always or never_ask")
	}
	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return nil, err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if err := tenant.UpsertToolPermission(ctx, db, action, mode); err != nil {
		return nil, err
	}
	return s.ListPermissions(ctx, clerkUserID)
}

func (s *Service) ResolveApproval(ctx context.Context, clerkUserID, approvalID, decision string) (StateResult, error) {
	if decision != "approve" && decision != "decline" {
		return StateResult{}, errors.New("decision must be approve or decline")
	}
	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return StateResult{}, err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return StateResult{}, err
	}
	defer db.Close()

	approval, err := tenant.ReadPendingApproval(ctx, db, approvalID)
	if err != nil {
		return StateResult{}, err
	}
	if approval.Status != "pending" {
		return StateResult{}, errors.New("approval already resolved")
	}

	status := "declined"
	if decision == "approve" {
		status = "approved"
	}
	if err := tenant.ResolvePendingApproval(ctx, db, approvalID, status); err != nil {
		return StateResult{}, err
	}

	messages, _ := tenant.ListChatMessages(ctx, db)
	for _, msg := range messages {
		if msg.ID == approval.MessageID {
			var card map[string]any
			if json.Unmarshal([]byte(msg.Payload), &card) == nil {
				card["status"] = status
				if updated, mErr := json.Marshal(card); mErr == nil {
					_ = tenant.UpdateChatMessagePayload(ctx, db, msg.ID, string(updated))
				}
			}
			break
		}
	}

	jobActive := false
	if status == "approved" {
		jobPayload, _ := json.Marshal(map[string]string{
			"approval_id": approvalID,
			"decision":    decision,
		})
		now := time.Now().UTC().Format(time.RFC3339Nano)
		if err := s.store.EnqueueJob(ctx, store.AgentJob{
			ID:          id.New("job"),
			TenantID:    user.TenantID,
			ClerkUserID: user.ClerkUserID,
			UserID:      user.ID,
			Source:      "approval",
			Payload:     string(jobPayload),
			Status:      "queued",
			CreatedAt:   now,
			UpdatedAt:   now,
		}); err != nil {
			return StateResult{}, err
		}
		s.computer.Wake()
		jobActive = true
	}

	profile, _ := tenant.ReadOnboarding(ctx, db, user.ID)
	finalMessages, _ := tenant.ListChatMessages(ctx, db)
	integrations, _ := tenant.ListIntegrations(ctx, db)

	return StateResult{
		AgentOnboarding: profile.AgentOnboarding,
		JobActive:       jobActive,
		FirstName:       profile.FirstName,
		BusinessName:    profile.BusinessName,
		Messages:        visibleMessages(finalMessages),
		Integrations:    integrations,
	}, nil
}

func (s *Service) UploadLogo(ctx context.Context, clerkUserID, contentType string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("logo file is empty")
	}
	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return "", err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return "", err
	}
	defer db.Close()

	ext := "png"
	if strings.Contains(contentType, "jpeg") || strings.Contains(contentType, "jpg") {
		ext = "jpg"
	} else if strings.Contains(contentType, "webp") {
		ext = "webp"
	} else if strings.Contains(contentType, "svg") {
		ext = "svg"
	}

	key := fmt.Sprintf("tenants/%s/assets/logo.%s", user.TenantID, ext)
	logoURL, err := s.r2.Upload(ctx, key, contentType, data)
	if err != nil {
		return "", err
	}
	if err := tenant.SetBusinessLogoURL(ctx, db, user.ID, logoURL); err != nil {
		return "", err
	}
	return logoURL, nil
}

func (s *Service) seedOnboardingMessages(ctx context.Context, db *sql.DB, profile tenant.Onboarding) error {
	greeting := "Hey there, I'm Argus."
	if strings.TrimSpace(profile.FirstName) != "" {
		greeting = fmt.Sprintf("Hey %s, I'm Argus.", strings.TrimSpace(profile.FirstName))
	}

	name := "Google Super"
	logo := composio.LogoURL("googlesuper")
	if tk, err := s.composio.Toolkit(ctx, "googlesuper"); err == nil {
		name = tk.Name
		logo = tk.Logo
	}
	cardPayload, _ := json.Marshal(map[string]string{
		"provider": "googlesuper",
		"name":     name,
		"icon":     "googlesuper",
		"logo":     logo,
		"status":   "disconnected",
	})

	base := time.Now().UTC()
	seed := []tenant.ChatMessage{
		{
			ID:        id.New("msg"),
			Role:      "assistant",
			Kind:      "text",
			Content:   greeting,
			CreatedAt: base.Format(time.RFC3339Nano),
		},
		{
			ID:        id.New("msg"),
			Role:      "assistant",
			Kind:      "text",
			Content:   "I keep track of your business and customers and your personal life, so you don't have to worry about having an assistant.",
			CreatedAt: base.Add(1 * time.Millisecond).Format(time.RFC3339Nano),
		},
		{
			ID:        id.New("msg"),
			Role:      "assistant",
			Kind:      "text",
			Content:   "With your permission, I will connect to your WhatsApp Business and email or calendar and catch up with your business. Also, you can send me a catalog of things you sell or services you offer.",
			CreatedAt: base.Add(2 * time.Millisecond).Format(time.RFC3339Nano),
		},
		{
			ID:         id.New("msg"),
			Role:       "assistant",
			Kind:       "connection_card",
			Content:    "Presented Google Super connection card.",
			ToolName:   "present_connection_card",
			ToolCallID: "call_init_google",
			Payload:    string(cardPayload),
			CreatedAt:  base.Add(3 * time.Millisecond).Format(time.RFC3339Nano),
		},
		{
			ID:         id.New("msg"),
			Role:       "tool",
			Kind:       "hidden",
			ToolName:   "present_connection_card",
			ToolCallID: "call_init_google",
			Content:    `{"provider":"googlesuper","status":"awaiting_user_connection"}`,
			CreatedAt:  base.Add(4 * time.Millisecond).Format(time.RFC3339Nano),
		},
	}

	for _, msg := range seed {
		if err := tenant.InsertChatMessage(ctx, db, msg); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) enrichConnectionCards(ctx context.Context, db *sql.DB, messages []tenant.ChatMessage) {
	for i := range messages {
		if messages[i].Kind != "connection_card" {
			continue
		}
		var payload map[string]string
		if err := json.Unmarshal([]byte(messages[i].Payload), &payload); err != nil {
			continue
		}
		provider := normalizeProvider(payload["provider"])
		if provider == "" {
			provider = "googlesuper"
		}
		if payload["logo"] != "" && payload["provider"] == provider {
			continue
		}
		name := payload["name"]
		if name == "" || name == "Google" {
			name = "Google Super"
		}
		logo := composio.LogoURL(provider)
		if tk, err := s.composio.Toolkit(ctx, provider); err == nil {
			name = tk.Name
			logo = tk.Logo
		}
		payload["provider"] = provider
		payload["icon"] = provider
		payload["name"] = name
		payload["logo"] = logo
		if updated, err := json.Marshal(payload); err == nil {
			messages[i].Payload = string(updated)
			_ = tenant.UpdateChatMessagePayload(ctx, db, messages[i].ID, messages[i].Payload)
		}
	}
}

func visibleMessages(messages []tenant.ChatMessage) []tenant.ChatMessage {
	out := make([]tenant.ChatMessage, 0, len(messages))
	for _, msg := range messages {
		if msg.Kind == "hidden" || msg.Role == "tool" {
			continue
		}
		out = append(out, msg)
	}
	return out
}

func normalizeProvider(provider string) string {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "google" {
		return "googlesuper"
	}
	return provider
}

func (s *Service) prepareContext(ctx context.Context, db *sql.DB, tenantID, query string) (string, []tenant.ChatMessage, []memory.Record) {
	const (
		maxUnsummarized = 24
		keepRecent      = 16
	)

	state, _ := tenant.ReadThreadState(ctx, db)
	all, err := tenant.ListChatMessages(ctx, db)
	if err != nil {
		all = nil
	}

	unsummarized := make([]tenant.ChatMessage, 0, len(all))
	for _, msg := range all {
		if state.SummarizedUntil == "" || msg.CreatedAt > state.SummarizedUntil {
			unsummarized = append(unsummarized, msg)
		}
	}

	if len(unsummarized) > maxUnsummarized {
		cut := len(unsummarized) - keepRecent
		for cut < len(unsummarized) && unsummarized[cut].Role == "tool" {
			cut++
		}
		if cut > 0 && cut < len(unsummarized) {
			older := unsummarized[:cut]
			if nextSummary, sumErr := s.agent.Summarize(ctx, state.Summary, older); sumErr == nil && nextSummary != "" {
				state.Summary = nextSummary
				state.SummarizedUntil = older[len(older)-1].CreatedAt
				state.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
				_ = tenant.WriteThreadState(ctx, db, state)
				unsummarized = unsummarized[cut:]
			}
		}
	}

	memories, _ := s.memory.Search(ctx, db, tenantID, query, "", 6)
	return state.Summary, unsummarized, memories
}

func findIntegration(ctx context.Context, db *sql.DB, provider string) tenant.Integration {
	items, err := tenant.ListIntegrations(ctx, db)
	if err != nil {
		return tenant.Integration{}
	}
	for _, item := range items {
		if item.Provider == provider {
			return item
		}
	}
	return tenant.Integration{}
}
