package scheduler

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"argus-harness/apps/api/internal/computer"
	"argus-harness/apps/api/internal/id"
	"argus-harness/apps/api/internal/schedule"
	"argus-harness/apps/api/internal/store"
	"argus-harness/apps/api/internal/tenant"
)

type Service struct {
	store    *store.Store
	tenants  *tenant.Provisioner
	computer *computer.Computer
	interval time.Duration
}

func New(control *store.Store, tenants *tenant.Provisioner, comp *computer.Computer) *Service {
	return &Service{store: control, tenants: tenants, computer: comp, interval: 30 * time.Second}
}

func (s *Service) Start(ctx context.Context) {
	go func() {
		s.RunDue(ctx)
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.RunDue(ctx)
			}
		}
	}()
}

func (s *Service) RunDue(ctx context.Context) {
	users, err := s.store.ListUsers(ctx)
	if err != nil {
		log.Printf("routine scheduler list users: %v", err)
		return
	}
	for _, user := range users {
		if user.OnboardingState != "provisioned" {
			continue
		}
		s.runTenant(ctx, user)
	}
}

func (s *Service) runTenant(ctx context.Context, user store.User) {
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		log.Printf("routine scheduler tenant %s: %v", user.TenantID, err)
		return
	}
	defer db.Close()

	now := time.Now().UTC()
	routines, err := tenant.DueRoutines(ctx, db, now.Format(time.RFC3339Nano), 20)
	if err != nil {
		log.Printf("routine scheduler due %s: %v", user.TenantID, err)
		return
	}
	for _, routine := range routines {
		loc, locErr := time.LoadLocation(routine.Timezone)
		if locErr != nil {
			loc = time.UTC
		}
		next, nextErr := schedule.Next(routine.Cron, now, loc)
		if nextErr != nil {
			_ = tenant.UpdateRoutineStatus(ctx, db, routine.ID, "paused")
			log.Printf("routine scheduler invalid cron %s: %v", routine.ID, nextErr)
			continue
		}
		if err := tenant.UpdateRoutineNextRun(ctx, db, routine.ID, next.Format(time.RFC3339Nano)); err != nil {
			log.Printf("routine scheduler update next %s: %v", routine.ID, err)
			continue
		}
		payload, _ := json.Marshal(map[string]string{"routine_id": routine.ID})
		jobNow := time.Now().UTC().Format(time.RFC3339Nano)
		if err := s.store.EnqueueJob(ctx, store.AgentJob{
			ID:          id.New("job"),
			TenantID:    user.TenantID,
			ClerkUserID: user.ClerkUserID,
			UserID:      user.ID,
			Source:      "routine",
			Payload:     string(payload),
			Status:      "queued",
			CreatedAt:   jobNow,
			UpdatedAt:   jobNow,
		}); err != nil {
			log.Printf("routine scheduler enqueue %s: %v", routine.ID, err)
			continue
		}
		s.computer.Wake()
	}
}
