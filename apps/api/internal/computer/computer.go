package computer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"argus-harness/apps/api/internal/agent"
	"argus-harness/apps/api/internal/composio"
	"argus-harness/apps/api/internal/id"
	"argus-harness/apps/api/internal/memory"
	"argus-harness/apps/api/internal/schedule"
	"argus-harness/apps/api/internal/store"
	"argus-harness/apps/api/internal/tenant"
)

type Computer struct {
	store    *store.Store
	tenants  *tenant.Provisioner
	composio *composio.Client
	memory   *memory.Service
	agent    *agent.Runner
	wakeCh   chan struct{}
	mu       sync.Mutex
	locks    map[string]*sync.Mutex
}

func New(control *store.Store, tenants *tenant.Provisioner, composioClient *composio.Client, memoryService *memory.Service, runner *agent.Runner) *Computer {
	return &Computer{
		store:    control,
		tenants:  tenants,
		composio: composioClient,
		memory:   memoryService,
		agent:    runner,
		wakeCh:   make(chan struct{}, 64),
		locks:    make(map[string]*sync.Mutex),
	}
}

func (c *Computer) Start(ctx context.Context) {
	c.Wake()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-c.wakeCh:
				c.drain(ctx)
			}
		}
	}()
}

func (c *Computer) Wake() {
	select {
	case c.wakeCh <- struct{}{}:
	default:
	}
}

func (c *Computer) tenantLock(tenantID string) *sync.Mutex {
	c.mu.Lock()
	defer c.mu.Unlock()
	lock, ok := c.locks[tenantID]
	if !ok {
		lock = &sync.Mutex{}
		c.locks[tenantID] = lock
	}
	return lock
}

func (c *Computer) drain(rootCtx context.Context) {
	for {
		if rootCtx.Err() != nil {
			return
		}
		job, ok, err := c.store.ClaimNextJob(rootCtx)
		if err != nil {
			log.Printf("agent computer claim: %v", err)
			return
		}
		if !ok {
			return
		}
		c.runJob(rootCtx, job)
	}
}

func (c *Computer) runJob(rootCtx context.Context, job store.AgentJob) {
	lock := c.tenantLock(job.TenantID)
	lock.Lock()
	defer lock.Unlock()

	ctx, cancel := context.WithTimeout(rootCtx, 90*time.Second)
	defer cancel()

	user, err := c.store.UserByID(ctx, job.UserID)
	if err != nil {
		_ = c.store.FailJob(rootCtx, job.ID, err.Error())
		return
	}
	db, _, err := c.tenants.DB(ctx, user)
	if err != nil {
		_ = c.store.FailJob(rootCtx, job.ID, err.Error())
		return
	}
	defer db.Close()

	profile, err := tenant.ReadOnboarding(ctx, db, user.ID)
	if err != nil {
		_ = c.store.FailJob(rootCtx, job.ID, err.Error())
		return
	}

	var runErr error
	switch job.Source {
	case "chat":
		runErr = c.handleChatJob(ctx, db, user, profile, job.Payload)
	case "webhook":
		runErr = c.handleWebhookJob(ctx, db, user, profile, job.Payload)
	case "approval":
		runErr = c.handleApprovalJob(ctx, db, user, profile, job.Payload)
	case "routine":
		runErr = c.handleRoutineJob(ctx, db, user, profile, job.Payload)
	default:
		runErr = fmt.Errorf("unknown job source: %s", job.Source)
	}

	if runErr != nil {
		log.Printf("agent computer job %s (%s): %v", job.ID, job.Source, runErr)
		_ = c.store.FailJob(rootCtx, job.ID, runErr.Error())
		return
	}
	_ = c.store.CompleteJob(rootCtx, job.ID)
}

func (c *Computer) handleChatJob(ctx context.Context, db tenant.SQLDB, user store.User, profile tenant.Onboarding, rawPayload string) error {
	var payload struct {
		Content string `json:"content"`
	}
	_ = json.Unmarshal([]byte(rawPayload), &payload)

	reply := "Set LLM_API_KEY on the API server to enable live responses."
	if c.agent.Configured() {
		summary, history, memories := c.prepareContext(ctx, db, user.TenantID, payload.Content)
		integrations, _ := tenant.ListIntegrations(ctx, db)
		generated, err := c.agent.Run(ctx, db, agent.RunInput{
			UserID:        user.ID,
			TenantID:      user.TenantID,
			Profile:       profile,
			ThreadSummary: summary,
			Memories:      memories,
			History:       history,
			Integrations:  integrations,
			Acknowledge:   true,
		})
		if err != nil {
			return err
		}
		if generated != "" {
			reply = generated
		}
	}

	if err := tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
		ID:        id.New("msg"),
		Role:      "assistant",
		Kind:      "text",
		Content:   reply,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return err
	}

	if !profile.AgentOnboarding {
		_ = tenant.SetAgentOnboarding(ctx, db, user.ID, true)
	}
	return nil
}

func (c *Computer) handleRoutineJob(ctx context.Context, db tenant.SQLDB, user store.User, profile tenant.Onboarding, rawPayload string) error {
	var payload struct {
		RoutineID string `json:"routine_id"`
	}
	if err := json.Unmarshal([]byte(rawPayload), &payload); err != nil {
		return err
	}
	routine, err := tenant.ReadRoutine(ctx, db, payload.RoutineID)
	if err != nil {
		return err
	}
	if routine.Status != "active" {
		return nil
	}

	reply := "Set LLM_API_KEY on the API server to enable scheduled routines."
	status := "ok"
	if c.agent.Configured() {
		summary, history, memories := c.prepareContext(ctx, db, user.TenantID, routine.Title)
		integrations, _ := tenant.ListIntegrations(ctx, db)
		directive := fmt.Sprintf(
			"This is the scheduled routine %q. Instructions: %s. Execute it now using tools where needed. "+
				"If the result needs the owner's attention or someone must handle something, call create_inbox_item. "+
				"Then finish with a short plain-text report of what you did.",
			routine.Title, routine.Instructions,
		)
		generated, runErr := c.agent.Run(ctx, db, agent.RunInput{
			UserID:        user.ID,
			TenantID:      user.TenantID,
			Profile:       profile,
			ThreadSummary: summary,
			Memories:      memories,
			History:       history,
			Integrations:  integrations,
			Directive:     directive,
		})
		if runErr != nil {
			status = "failed"
			reply = fmt.Sprintf("Routine %s failed: %s", routine.Title, runErr.Error())
		} else if generated != "" {
			reply = generated
		}
	}

	now := time.Now().UTC()
	if err := tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
		ID:        id.New("msg"),
		Role:      "assistant",
		Kind:      "text",
		Content:   reply,
		CreatedAt: now.Format(time.RFC3339Nano),
	}); err != nil {
		return err
	}

	nextRun := ""
	if loc, locErr := time.LoadLocation(routine.Timezone); locErr == nil {
		if next, nextErr := schedule.Next(routine.Cron, now, loc); nextErr == nil {
			nextRun = next.Format(time.RFC3339Nano)
		} else {
			status = "invalid schedule"
		}
	}
	_ = tenant.UpdateRoutineRun(ctx, db, routine.ID, now.Format(time.RFC3339Nano), nextRun, status)
	return nil
}

func (c *Computer) handleWebhookJob(ctx context.Context, db tenant.SQLDB, user store.User, profile tenant.Onboarding, rawPayload string) error {
	var event struct {
		Channel     string `json:"channel"`
		TriggerSlug string `json:"trigger_slug"`
		Summary     string `json:"summary"`
		Data        any    `json:"data"`
	}
	_ = json.Unmarshal([]byte(rawPayload), &event)
	if event.Channel == "" {
		event.Channel = "email"
	}
	if event.Summary == "" {
		event.Summary = "New incoming event from " + event.TriggerSlug
	}

	cardPayload, _ := json.Marshal(map[string]string{
		"channel": event.Channel,
		"summary": event.Summary,
	})
	_ = tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
		ID:        id.New("msg"),
		Role:      "assistant",
		Kind:      "channel_source_card",
		Content:   event.Summary,
		Payload:   string(cardPayload),
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	})

	eventJSON, _ := json.Marshal(event.Data)
	_ = tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
		ID:         id.New("msg"),
		Role:       "tool",
		Kind:       "hidden",
		ToolName:   "webhook_event",
		ToolCallID: id.New("call"),
		Content:    string(eventJSON),
		CreatedAt:  time.Now().UTC().Format(time.RFC3339Nano),
	})

	if !c.agent.Configured() {
		return nil
	}

	summary, history, memories := c.prepareContext(ctx, db, user.TenantID, event.Summary)
	integrations, _ := tenant.ListIntegrations(ctx, db)
	directive := fmt.Sprintf(
		"A background %s watcher (%s) just woke you up with a new event: %s. "+
			"Review it, save any useful customer/finance/user facts with save_memory, and either handle safe follow-ups or briefly update the owner in plain text.",
		event.Channel, event.TriggerSlug, event.Summary,
	)
	reply, err := c.agent.Run(ctx, db, agent.RunInput{
		UserID:        user.ID,
		TenantID:      user.TenantID,
		Profile:       profile,
		ThreadSummary: summary,
		Memories:      memories,
		History:       history,
		Integrations:  integrations,
		Directive:     directive,
	})
	if err != nil {
		return err
	}
	if reply != "" {
		_ = tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
			ID:        id.New("msg"),
			Role:      "assistant",
			Kind:      "text",
			Content:   reply,
			CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		})
	}
	return nil
}

func (c *Computer) handleApprovalJob(ctx context.Context, db tenant.SQLDB, user store.User, profile tenant.Onboarding, rawPayload string) error {
	var payload struct {
		ApprovalID string `json:"approval_id"`
		Decision   string `json:"decision"`
	}
	if err := json.Unmarshal([]byte(rawPayload), &payload); err != nil {
		return err
	}

	approval, err := tenant.ReadPendingApproval(ctx, db, payload.ApprovalID)
	if err != nil {
		return err
	}
	if approval.Status != "approved" {
		return nil
	}
	if composio.IsEmailSendTool(approval.ToolSlug) {
		return errors.New("email sends must go through draft cards")
	}
	if composio.IsWhatsAppTool(approval.ToolSlug) {
		return errors.New("WhatsApp sends must go through draft cards")
	}

	var args map[string]any
	_ = json.Unmarshal([]byte(approval.Arguments), &args)
	out, execErr := c.composio.ExecuteTool(ctx, approval.ToolSlug, user.ID, args)
	if execErr != nil {
		out = fmt.Sprintf(`{"error":%q}`, execErr.Error())
	}

	_ = tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
		ID:         id.New("msg"),
		Role:       "tool",
		Kind:       "hidden",
		ToolName:   approval.ToolSlug,
		ToolCallID: id.New("call"),
		Content:    out,
		CreatedAt:  time.Now().UTC().Format(time.RFC3339Nano),
	})

	reply := fmt.Sprintf("Done, I ran %s.", approval.ToolSlug)
	if execErr != nil {
		reply = fmt.Sprintf("I tried to run %s, but it returned an error: %s", approval.ToolSlug, execErr.Error())
	} else if c.agent.Configured() {
		summary, history, memories := c.prepareContext(ctx, db, user.TenantID, approval.ToolSlug)
		integrations, _ := tenant.ListIntegrations(ctx, db)
		if generated, genErr := c.agent.Run(ctx, db, agent.RunInput{
			UserID:        user.ID,
			TenantID:      user.TenantID,
			Profile:       profile,
			ThreadSummary: summary,
			Memories:      memories,
			History:       history,
			Integrations:  integrations,
			Directive:     fmt.Sprintf("The user just approved %s and it executed. Briefly confirm the result in plain text.", approval.ToolSlug),
		}); genErr == nil && generated != "" {
			reply = generated
		}
	}

	return tenant.InsertChatMessage(ctx, db, tenant.ChatMessage{
		ID:        id.New("msg"),
		Role:      "assistant",
		Kind:      "text",
		Content:   reply,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	})
}

func (c *Computer) prepareContext(ctx context.Context, db tenant.SQLDB, tenantID, query string) (string, []tenant.ChatMessage, []memory.Record) {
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
			if nextSummary, sumErr := c.agent.Summarize(ctx, db, state.Summary, older); sumErr == nil && nextSummary != "" {
				state.Summary = nextSummary
				state.SummarizedUntil = older[len(older)-1].CreatedAt
				state.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
				_ = tenant.WriteThreadState(ctx, db, state)
				unsummarized = unsummarized[cut:]
			}
		}
	}

	memories, _ := c.memory.Search(ctx, db, tenantID, query, "", 6)
	return state.Summary, unsummarized, memories
}
