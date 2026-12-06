package chat

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"argus-harness/apps/api/internal/agent"
	"argus-harness/apps/api/internal/composio"
	"argus-harness/apps/api/internal/computer"
	"argus-harness/apps/api/internal/contact"
	"argus-harness/apps/api/internal/events"
	"argus-harness/apps/api/internal/id"
	"argus-harness/apps/api/internal/memory"
	"argus-harness/apps/api/internal/schedule"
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
	contact  *contact.Service
	triggers *triggers.Service

	draftMu      sync.Mutex
	draftSending map[string]struct{}
	waMu         sync.Mutex
	waSending    map[string]struct{}
}

type StateResult struct {
	AgentOnboarding bool                 `json:"agent_onboarding"`
	JustSeeded      bool                 `json:"just_seeded"`
	JobActive       bool                 `json:"job_active"`
	Activity        string               `json:"activity,omitempty"`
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

func NewService(control *store.Store, tenants *tenant.Provisioner, composioClient *composio.Client, memoryService *memory.Service, r2 *storage.R2, runner *agent.Runner, comp *computer.Computer, contactService *contact.Service, trig *triggers.Service) *Service {
	return &Service{
		store:    control,
		tenants:  tenants,
		composio: composioClient,
		memory:   memoryService,
		r2:       r2,
		agent:    runner,
		computer: comp,
		contact:  contactService,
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
	activity := ""
	if jobActive {
		threadState, _ := tenant.ReadThreadState(ctx, db)
		activity = strings.TrimSpace(threadState.Activity)
		if activity == "" {
			activity = "Thinking"
		}
	}

	return StateResult{
		AgentOnboarding: profile.AgentOnboarding,
		JustSeeded:      justSeeded,
		JobActive:       jobActive,
		Activity:        activity,
		FirstName:       profile.FirstName,
		BusinessName:    profile.BusinessName,
		Messages:        visibleMessages(messages),
		Integrations:    integrations,
	}, nil
}

func (s *Service) ListToolkits(ctx context.Context) ([]composio.Toolkit, error) {
	return s.composio.ListToolkits(ctx)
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

	events.Emit(user.ID, events.TypeIntegrationUpdate, events.TopicIntegrations, map[string]any{"provider": provider, "status": "connected"})
	events.Emit(user.ID, events.TypeChatUpdated, events.TopicChat, nil)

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
		s.triggers.EnsureWatchers(ctx, user.ID, provider, existing.ExternalID, nil)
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
		suggestion = fmt.Sprintf("Your %s connection is live. Want me to take a first look inside for you?", provider)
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

	events.Emit(user.ID, events.TypeIntegrationUpdate, events.TopicIntegrations, map[string]any{"provider": provider, "status": "connected"})
	events.Emit(user.ID, events.TypeChatUpdated, events.TopicChat, nil)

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
	events.Emit(user.ID, events.TypeChatUpdated, events.TopicChat, nil)
	events.Emit(user.ID, events.TypeJobUpdated, events.TopicJobs, map[string]any{"status": "queued", "source": "chat"})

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

func (s *Service) ListInbox(ctx context.Context, clerkUserID, filter string) ([]tenant.InboxItem, error) {
	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return nil, err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return tenant.ListInboxItems(ctx, db, filter)
}

func (s *Service) InboxAction(ctx context.Context, clerkUserID, itemID, action string) ([]tenant.InboxItem, error) {
	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return nil, err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	item, err := tenant.ReadInboxItem(ctx, db, itemID)
	if err != nil {
		return nil, err
	}
	switch action {
	case "done", "dismissed":
		if err := tenant.UpdateInboxStatus(ctx, db, itemID, action); err != nil {
			return nil, err
		}
	case "ask":
		content := fmt.Sprintf("Inbox task: %s. %s Please handle it and close it when done.", item.Title, item.Body)
		if err := tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
			ID:        id.New("msg"),
			Role:      "user",
			Kind:      "text",
			Content:   content,
			CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		}); err != nil {
			return nil, err
		}
		if err := tenant.UpdateInboxStatus(ctx, db, itemID, "in_progress"); err != nil {
			return nil, err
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
			return nil, err
		}
		s.computer.Wake()
	default:
		return nil, errors.New("action must be ask, done, or dismissed")
	}
	events.Emit(user.ID, events.TypeInboxUpdated, events.TopicInbox, map[string]any{"id": itemID, "action": action})
	return tenant.ListInboxItems(ctx, db, "all")
}

func (s *Service) ListRoutines(ctx context.Context, clerkUserID string) ([]tenant.Routine, error) {
	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return nil, err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return tenant.ListRoutines(ctx, db)
}

func (s *Service) SetRoutineStatus(ctx context.Context, clerkUserID, routineID, status string) ([]tenant.Routine, error) {
	if status != "active" && status != "paused" {
		return nil, errors.New("status must be active or paused")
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
	routine, err := tenant.ReadRoutine(ctx, db, routineID)
	if err != nil {
		return nil, err
	}
	if status == "active" {
		loc, locErr := time.LoadLocation(routine.Timezone)
		if locErr != nil {
			loc = time.UTC
		}
		next, nextErr := schedule.Next(routine.Cron, time.Now(), loc)
		if nextErr != nil {
			return nil, nextErr
		}
		if err := tenant.UpdateRoutineNextRun(ctx, db, routineID, next.Format(time.RFC3339Nano)); err != nil {
			return nil, err
		}
	}
	if err := tenant.UpdateRoutineStatus(ctx, db, routineID, status); err != nil {
		return nil, err
	}
	events.Emit(user.ID, events.TypeRoutineUpdated, events.TopicRoutines, map[string]any{"routine_id": routineID, "status": status})
	return tenant.ListRoutines(ctx, db)
}

func (s *Service) RunRoutine(ctx context.Context, clerkUserID, routineID string) ([]tenant.Routine, error) {
	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return nil, err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if _, err := tenant.ReadRoutine(ctx, db, routineID); err != nil {
		return nil, err
	}
	payload, _ := json.Marshal(map[string]string{"routine_id": routineID})
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if err := s.store.EnqueueJob(ctx, store.AgentJob{
		ID:          id.New("job"),
		TenantID:    user.TenantID,
		ClerkUserID: user.ClerkUserID,
		UserID:      user.ID,
		Source:      "routine",
		Payload:     string(payload),
		Status:      "queued",
		CreatedAt:   now,
		UpdatedAt:   now,
	}); err != nil {
		return nil, err
	}
	s.computer.Wake()
	return tenant.ListRoutines(ctx, db)
}

func (s *Service) DeleteRoutine(ctx context.Context, clerkUserID, routineID string) ([]tenant.Routine, error) {
	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return nil, err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if err := tenant.DeleteRoutine(ctx, db, routineID); err != nil {
		return nil, err
	}
	events.Emit(user.ID, events.TypeRoutineUpdated, events.TopicRoutines, map[string]any{"routine_id": routineID, "deleted": true})
	return tenant.ListRoutines(ctx, db)
}

type RoutineInput struct {
	Title        string `json:"title"`
	Instructions string `json:"instructions"`
	Cron         string `json:"cron"`
	Schedule     string `json:"schedule"`
	Timezone     string `json:"timezone"`
}

func (s *Service) CreateRoutine(ctx context.Context, clerkUserID string, input RoutineInput) ([]tenant.Routine, error) {
	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return nil, err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	profile, _ := tenant.ReadOnboarding(ctx, db, user.ID)
	input.Title = strings.TrimSpace(input.Title)
	input.Instructions = strings.TrimSpace(input.Instructions)
	input.Cron = strings.TrimSpace(input.Cron)
	if input.Title == "" || input.Instructions == "" || input.Cron == "" {
		return nil, errors.New("title, instructions, and cron are required")
	}
	if input.Timezone == "" {
		input.Timezone = profile.Timezone
	}
	if input.Timezone == "" {
		input.Timezone = "Africa/Johannesburg"
	}
	loc, locErr := time.LoadLocation(input.Timezone)
	if locErr != nil {
		return nil, errors.New("invalid timezone")
	}
	next, nextErr := schedule.Next(input.Cron, time.Now(), loc)
	if nextErr != nil {
		return nil, nextErr
	}
	if err := tenant.InsertRoutine(ctx, db, tenant.Routine{
		ID:           id.New("routine"),
		Title:        input.Title,
		Instructions: input.Instructions,
		Schedule:     strings.TrimSpace(input.Schedule),
		Cron:         input.Cron,
		Timezone:     input.Timezone,
		Status:       "active",
		NextRunAt:    next.Format(time.RFC3339Nano),
	}); err != nil {
		return nil, err
	}
	events.Emit(user.ID, events.TypeRoutineUpdated, events.TopicRoutines, map[string]any{"status": "created"})
	return tenant.ListRoutines(ctx, db)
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
	if decision == "approve" && composio.IsEmailSendTool(approval.ToolSlug) {
		return StateResult{}, errors.New("email must be sent from a draft card; ask Argus to prepare the email again")
	}
	if decision == "approve" && composio.IsWhatsAppTool(approval.ToolSlug) {
		return StateResult{}, errors.New("WhatsApp messages must be sent from a draft card; ask Argus to prepare the message again")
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

type SendDraftInput struct {
	To      string `json:"to"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
	CC      string `json:"cc"`
	BCC     string `json:"bcc"`
}

type draftReplyPayload struct {
	DraftID    string           `json:"draft_id"`
	To         string           `json:"to"`
	Subject    string           `json:"subject"`
	Body       string           `json:"body"`
	CC         string           `json:"cc,omitempty"`
	BCC        string           `json:"bcc,omitempty"`
	ToolSlug   string           `json:"tool_slug,omitempty"`
	Status     string           `json:"status"`
	Error      string           `json:"error,omitempty"`
	Attachment *draftAttachment `json:"attachment,omitempty"`
}

type draftAttachment struct {
	URL  string `json:"url"`
	Name string `json:"name"`
}

func (s *Service) SendDraft(ctx context.Context, clerkUserID, draftID string, input SendDraftInput) (StateResult, error) {
	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return StateResult{}, err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return StateResult{}, err
	}
	defer db.Close()

	messages, err := tenant.ListChatMessages(ctx, db)
	if err != nil {
		return StateResult{}, err
	}
	var draftMsg tenant.ChatMessage
	found := false
	for _, msg := range messages {
		if msg.ID == draftID {
			draftMsg = msg
			found = true
			break
		}
	}
	if !found || draftMsg.Kind != "draft_reply_card" {
		return StateResult{}, errors.New("email draft not found")
	}

	s.draftMu.Lock()
	if s.draftSending == nil {
		s.draftSending = make(map[string]struct{})
	}
	if _, busy := s.draftSending[draftID]; busy {
		s.draftMu.Unlock()
		return StateResult{}, errors.New("email draft is already sending")
	}
	s.draftSending[draftID] = struct{}{}
	s.draftMu.Unlock()
	defer func() {
		s.draftMu.Lock()
		delete(s.draftSending, draftID)
		s.draftMu.Unlock()
	}()

	var draft draftReplyPayload
	if err := json.Unmarshal([]byte(draftMsg.Payload), &draft); err != nil {
		return StateResult{}, errors.New("email draft is invalid")
	}
	if draft.Status == "sent" {
		return StateResult{}, errors.New("email draft was already sent")
	}
	if !s.composio.Configured() {
		return StateResult{}, errors.New("composio api key is not configured")
	}

	if strings.TrimSpace(input.To) != "" {
		draft.To = strings.TrimSpace(input.To)
	}
	if strings.TrimSpace(input.Subject) != "" {
		draft.Subject = strings.TrimSpace(input.Subject)
	}
	if strings.TrimSpace(input.Body) != "" {
		draft.Body = input.Body
	}
	draft.CC = strings.TrimSpace(input.CC)
	draft.BCC = strings.TrimSpace(input.BCC)

	if draft.To == "" || draft.Subject == "" || strings.TrimSpace(draft.Body) == "" {
		return StateResult{}, errors.New("to, subject, and body are required")
	}

	integrations, _ := tenant.ListIntegrations(ctx, db)
	providers := make([]string, 0, len(integrations))
	for _, item := range integrations {
		if item.Status == "connected" {
			providers = append(providers, item.Provider)
		}
	}
	toolSlug := composio.SendEmailToolFor(providers)
	draft.ToolSlug = toolSlug

	draft.Status = "sending"
	draft.Error = ""
	if encoded, mErr := json.Marshal(draft); mErr == nil {
		_ = tenant.UpdateChatMessagePayload(ctx, db, draftMsg.ID, string(encoded))
	}

	args := composio.BuildEmailArguments(
		draft.To,
		draft.Subject,
		draft.Body,
		draft.CC,
		draft.BCC,
	)
	if draft.Attachment != nil && strings.TrimSpace(draft.Attachment.URL) != "" {
		if attached := attachDraftFile(ctx, s.composio, draft.Attachment); attached != nil {
			args = composio.BuildEmailArgumentsWithAttachments(
				draft.To, draft.Subject, draft.Body, draft.CC, draft.BCC, attached,
			)
		} else {
			// The attachment could not be staged; include a download link so
			// the email still carries the document instead of failing.
			draft.Body = strings.TrimSpace(draft.Body) + "\n\nDocument: " + strings.TrimSpace(draft.Attachment.URL)
			args = composio.BuildEmailArguments(
				draft.To, draft.Subject, draft.Body, draft.CC, draft.BCC,
			)
		}
	}

	out, execErr := s.composio.ExecuteTool(ctx, toolSlug, user.ID, args)
	if execErr != nil {
		draft.Status = "failed"
		draft.Error = execErr.Error()
		out = fmt.Sprintf(`{"error":%q}`, execErr.Error())
	} else {
		draft.Status = "sent"
	}
	if encoded, mErr := json.Marshal(draft); mErr == nil {
		_ = tenant.UpdateChatMessagePayload(ctx, db, draftMsg.ID, string(encoded))
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	_ = tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
		ID:         id.New("msg"),
		Role:       "tool",
		Kind:       "hidden",
		ToolName:   toolSlug,
		ToolCallID: id.New("call"),
		Content:    out,
		CreatedAt:  now,
	})

	if execErr == nil {
		_ = tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
			ID:        id.New("msg"),
			Role:      "assistant",
			Kind:      "text",
			Content:   fmt.Sprintf("Email sent to %s.", draft.To),
			CreatedAt: now,
		})
	}

	return s.State(ctx, clerkUserID)
}

type SendWhatsAppDraftInput struct {
	To       string `json:"to"`
	Body     string `json:"body"`
	ThreadID string `json:"thread_id"`
}

type whatsappDraftPayload struct {
	DraftID         string `json:"draft_id"`
	To              string `json:"to"`
	Body            string `json:"body"`
	ThreadID        string `json:"thread_id,omitempty"`
	TemplateName    string `json:"template_name,omitempty"`
	WindowExpiresAt string `json:"window_expires_at,omitempty"`
	Status          string `json:"status"`
	Error           string `json:"error,omitempty"`
}

func (s *Service) SendWhatsAppDraft(ctx context.Context, clerkUserID, draftID string, input SendWhatsAppDraftInput) (StateResult, error) {
	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return StateResult{}, err
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return StateResult{}, err
	}
	defer db.Close()

	messages, err := tenant.ListChatMessages(ctx, db)
	if err != nil {
		return StateResult{}, err
	}
	var draftMsg tenant.ChatMessage
	found := false
	for _, msg := range messages {
		if msg.ID == draftID {
			draftMsg = msg
			found = true
			break
		}
	}
	if !found || draftMsg.Kind != "whatsapp_draft_card" {
		return StateResult{}, errors.New("WhatsApp draft not found")
	}

	s.waMu.Lock()
	if s.waSending == nil {
		s.waSending = make(map[string]struct{})
	}
	if _, busy := s.waSending[draftID]; busy {
		s.waMu.Unlock()
		return StateResult{}, errors.New("WhatsApp draft is already sending")
	}
	s.waSending[draftID] = struct{}{}
	s.waMu.Unlock()
	defer func() {
		s.waMu.Lock()
		delete(s.waSending, draftID)
		s.waMu.Unlock()
	}()

	var draft whatsappDraftPayload
	if err := json.Unmarshal([]byte(draftMsg.Payload), &draft); err != nil {
		return StateResult{}, errors.New("WhatsApp draft is invalid")
	}
	if draft.Status == "sent" {
		return StateResult{}, errors.New("WhatsApp draft was already sent")
	}
	if strings.TrimSpace(input.To) != "" {
		draft.To = strings.TrimSpace(input.To)
	}
	if strings.TrimSpace(input.Body) != "" {
		draft.Body = input.Body
	}
	if strings.TrimSpace(input.ThreadID) != "" {
		draft.ThreadID = strings.TrimSpace(input.ThreadID)
	}
	if draft.To == "" || strings.TrimSpace(draft.Body) == "" {
		return StateResult{}, errors.New("to and body are required")
	}
	if draft.ThreadID != "" {
		thread, threadErr := tenant.WhatsAppThreadByID(ctx, db, draft.ThreadID)
		if threadErr == nil && thread.WindowExpiresAt != "" {
			if expires, parseErr := time.Parse(time.RFC3339Nano, thread.WindowExpiresAt); parseErr == nil && time.Now().UTC().After(expires) && draft.TemplateName == "" {
				return StateResult{}, errors.New("the 24-hour WhatsApp window has closed; use an approved template")
			}
		}
	}

	draft.Status = "sending"
	draft.Error = ""
	if encoded, mErr := json.Marshal(draft); mErr == nil {
		_ = tenant.UpdateChatMessagePayload(ctx, db, draftMsg.ID, string(encoded))
	}
	var sid string
	var sendErr error
	if draft.TemplateName != "" {
		sid, sendErr = s.contact.SendWhatsAppTemplate(ctx, db, draft.ThreadID, draft.To, draft.TemplateName)
	} else {
		sid, sendErr = s.contact.SendWhatsApp(ctx, db, draft.ThreadID, draft.To, draft.Body)
	}
	if sendErr != nil {
		draft.Status = "failed"
		draft.Error = sendErr.Error()
	} else {
		draft.Status = "sent"
	}
	if encoded, mErr := json.Marshal(draft); mErr == nil {
		_ = tenant.UpdateChatMessagePayload(ctx, db, draftMsg.ID, string(encoded))
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_ = tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
		ID:         id.New("msg"),
		Role:       "tool",
		Kind:       "hidden",
		ToolName:   "send_whatsapp",
		ToolCallID: id.New("call"),
		Content:    fmt.Sprintf(`{"sid":%q,"status":%q}`, sid, draft.Status),
		CreatedAt:  now,
	})
	if sendErr == nil {
		_ = tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
			ID:        id.New("msg"),
			Role:      "assistant",
			Kind:      "text",
			Content:   fmt.Sprintf("WhatsApp message sent to %s.", draft.To),
			CreatedAt: now,
		})
	}
	return s.State(ctx, clerkUserID)
}

type AssetResult struct {
	URL         string `json:"url"`
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
	Size        int    `json:"size"`
}

type assetType struct {
	ext  string
	mime string
}

var imageTypes = map[string]assetType{
	"image/png":     {ext: "png", mime: "image/png"},
	"image/jpeg":    {ext: "jpg", mime: "image/jpeg"},
	"image/jpg":     {ext: "jpg", mime: "image/jpeg"},
	"image/webp":    {ext: "webp", mime: "image/webp"},
	"image/svg+xml": {ext: "svg", mime: "image/svg+xml"},
	"image/gif":     {ext: "gif", mime: "image/gif"},
}

var assetTypesByMime = map[string]assetType{
	"application/pdf":          {ext: "pdf", mime: "application/pdf"},
	"text/csv":                 {ext: "csv", mime: "text/csv"},
	"application/csv":          {ext: "csv", mime: "text/csv"},
	"text/plain":               {ext: "txt", mime: "text/plain"},
	"application/vnd.ms-excel": {ext: "xls", mime: "application/vnd.ms-excel"},
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet": {
		ext: "xlsx", mime: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	},
}

var assetTypesByExt = map[string]assetType{
	".pdf":  {ext: "pdf", mime: "application/pdf"},
	".csv":  {ext: "csv", mime: "text/csv"},
	".txt":  {ext: "txt", mime: "text/plain"},
	".xls":  {ext: "xls", mime: "application/vnd.ms-excel"},
	".xlsx": {ext: "xlsx", mime: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"},
}

func baseContentType(contentType string) string {
	return strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
}

func resolveAssetType(contentType, filename string) (assetType, bool) {
	if t, ok := imageTypes[baseContentType(contentType)]; ok {
		return t, true
	}
	if t, ok := assetTypesByMime[baseContentType(contentType)]; ok {
		return t, true
	}
	if t, ok := assetTypesByExt[strings.ToLower(filepath.Ext(filename))]; ok {
		return t, true
	}
	return assetType{}, false
}

func (s *Service) UploadLogo(ctx context.Context, clerkUserID, contentType string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("logo file is empty")
	}
	ct := baseContentType(contentType)
	logoType, ok := imageTypes[ct]
	if !ok {
		if ct == "" {
			logoType = imageTypes["image/png"]
		} else {
			return "", errors.New("logo must be a png, jpg, webp, gif or svg image")
		}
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

	key := fmt.Sprintf("tenants/%s/assets/logo.%s", user.TenantID, logoType.ext)
	logoURL, err := s.r2.Upload(ctx, key, logoType.mime, data)
	if err != nil {
		return "", err
	}
	if err := tenant.SetBusinessLogoURL(ctx, db, user.ID, logoURL); err != nil {
		return "", err
	}
	return logoURL, nil
}

func (s *Service) UploadAsset(ctx context.Context, clerkUserID, filename, contentType string, data []byte) (AssetResult, error) {
	if len(data) == 0 {
		return AssetResult{}, errors.New("file is empty")
	}
	asset, ok := resolveAssetType(contentType, filename)
	if !ok {
		return AssetResult{}, errors.New("unsupported file type: upload a pdf, csv, xls, xlsx, txt or image file")
	}

	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return AssetResult{}, err
	}

	name := strings.TrimSpace(filepath.Base(filename))
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = "upload." + asset.ext
	}

	key := fmt.Sprintf("tenants/%s/uploads/%s.%s", user.TenantID, id.New("ast"), asset.ext)
	assetURL, err := s.r2.Upload(ctx, key, asset.mime, data)
	if err != nil {
		return AssetResult{}, err
	}
	return AssetResult{
		URL:         assetURL,
		Name:        name,
		ContentType: asset.mime,
		Size:        len(data),
	}, nil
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
			if nextSummary, sumErr := s.agent.Summarize(ctx, db, state.Summary, older); sumErr == nil && nextSummary != "" {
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

// maxDraftAttachmentBytes matches the email providers' attachment ceiling
// with margin for base64 encoding (20 MiB raw).
const maxDraftAttachmentBytes = 18 << 20

var draftHTTPClient = &http.Client{Timeout: 45 * time.Second}

// attachDraftFile downloads the draft's document and stages it in Composio
// file storage for the email tools' attachment field. Any failure returns
// nil so the caller self-heals with a download link instead of failing.
func attachDraftFile(ctx context.Context, client *composio.Client, attachment *draftAttachment) []map[string]any {
	if client == nil || attachment == nil {
		return nil
	}
	downloadURL := strings.TrimSpace(attachment.URL)
	if !strings.HasPrefix(downloadURL, "http://") && !strings.HasPrefix(downloadURL, "https://") {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return nil
	}
	res, err := draftHTTPClient.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxDraftAttachmentBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxDraftAttachmentBytes {
		return nil
	}
	name := strings.TrimSpace(attachment.Name)
	if name == "" {
		name = composio.AttachmentNameFromURL(downloadURL)
	}
	mimetype := draftMimeType(name, res.Header.Get("Content-Type"))
	s3key, err := client.UploadEmailAttachment(ctx, name, mimetype, data)
	if err != nil {
		log.Printf("draft attachment upload: %v", err)
		return nil
	}
	return []map[string]any{{
		"name":     name,
		"mimetype": mimetype,
		"s3key":    s3key,
	}}
}

// draftMimeType resolves the attachment MIME type from the file name, with
// the response content type as a hint. Email tools require a "/" in it.
func draftMimeType(name, contentType string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".pdf":
		return "application/pdf"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".csv":
		return "text/csv"
	case ".txt":
		return "text/plain"
	case ".doc":
		return "application/msword"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".xls":
		return "application/vnd.ms-excel"
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	}
	if ct := strings.TrimSpace(strings.Split(contentType, ";")[0]); strings.Contains(ct, "/") {
		return ct
	}
	return "application/octet-stream"
}

func findIntegration(ctx context.Context, db *sql.DB, provider string) tenant.Integration {	items, err := tenant.ListIntegrations(ctx, db)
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
