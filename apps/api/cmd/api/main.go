package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"argus-harness/apps/api/internal/agent"
	"argus-harness/apps/api/internal/auth"
	"argus-harness/apps/api/internal/chat"
	"argus-harness/apps/api/internal/composio"
	"argus-harness/apps/api/internal/computer"
	"argus-harness/apps/api/internal/config"
	"argus-harness/apps/api/internal/contact"
	"argus-harness/apps/api/internal/documents"
	"argus-harness/apps/api/internal/geo"
	"argus-harness/apps/api/internal/httpapi"
	"argus-harness/apps/api/internal/memory"
	"argus-harness/apps/api/internal/onboarding"
	"argus-harness/apps/api/internal/scheduler"
	"argus-harness/apps/api/internal/search"
	"argus-harness/apps/api/internal/storage"
	"argus-harness/apps/api/internal/store"
	"argus-harness/apps/api/internal/tenant"
	"argus-harness/apps/api/internal/triggers"
	"argus-harness/apps/api/internal/twilio"
	"argus-harness/apps/api/internal/twiliohook"

	"github.com/clerk/clerk-sdk-go/v2"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}

	clerk.SetKey(cfg.ClerkSecretKey)

	control, err := store.Open(cfg.ControlDatabaseURL, cfg.ControlAuthToken)
	if err != nil {
		log.Fatal(err)
	}
	defer control.Close()

	geoResolver, err := geo.New(cfg.GeoIPDatabasePath, cfg.IPGeolocationEndpoint)
	if err != nil {
		log.Fatal(err)
	}
	defer geoResolver.Close()

	tenants := tenant.New(cfg, control)
	signer := auth.NewTokenSigner(cfg.OnboardingTokenSecret)
	authService := auth.NewService(cfg, control, tenants, geoResolver, signer)
	onboardingService := onboarding.NewService(control, tenants, signer)
	composioClient := composio.NewClient(cfg.ComposioBaseURL, cfg.ComposioAPIKey, cfg.ComposioGoogleAuthID)
	twilioClient := twilio.New(cfg)
	contactService := contact.New(control, tenants, twilioClient, cfg)
	memoryService := memory.NewService(cfg.PineconeAPIKey, cfg.PineconeIndexHost, cfg.PineconeAPIVersion, cfg.PineconeTextField)
	var objectStorage *storage.R2
	if strings.EqualFold(strings.TrimSpace(cfg.StorageProvider), "s3") && strings.TrimSpace(cfg.S3Bucket) != "" {
		objectStorage = storage.NewS3(cfg.S3Region, cfg.S3Bucket, cfg.S3PublicBaseURL)
	} else {
		objectStorage = storage.NewR2(cfg.R2AccountID, cfg.R2AccessKeyID, cfg.R2SecretAccessKey, cfg.R2Bucket, cfg.R2PublicBaseURL)
	}
	exaSearch := search.NewExa(cfg.ExaAPIKey)
	docService := documents.NewService(objectStorage)
	agentRunner := agent.NewRunner(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel, composioClient, memoryService, exaSearch, docService, contactService)
	agentComputer := computer.New(control, tenants, composioClient, memoryService, agentRunner)
	workerCtx, stopWorkers := context.WithCancel(context.Background())
	defer stopWorkers()
	agentComputer.Start(workerCtx)
	routineScheduler := scheduler.New(control, tenants, agentComputer)
	routineScheduler.Start(workerCtx)

	triggersService := triggers.NewService(control, composioClient, agentComputer, cfg.ComposioWebhookSecret, cfg.ComposioWebhookURL, tenants)
	if strings.EqualFold(cfg.Environment, "production") && cfg.ComposioAPIKey != "" && strings.TrimSpace(cfg.ComposioWebhookURL) == "" {
		log.Printf("WARNING: COMPOSIO_WEBHOOK_URL is not set; connected-app watchers cannot receive events")
	}
	triggersService.Start(workerCtx)
	twilioHookService := twiliohook.New(control, tenants, agentComputer, cfg)
	chatService := chat.NewService(control, tenants, composioClient, memoryService, objectStorage, agentRunner, agentComputer, contactService, triggersService)
	server := httpapi.New(cfg, control, tenants, authService, onboardingService, chatService, contactService, triggersService, twilioHookService, geoResolver)

	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           server.Router(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		log.Printf("api listening on %s", cfg.Addr)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	stopWorkers()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		log.Printf("shutdown: %v", err)
	}
	if err := agentComputer.Stop(ctx); err != nil {
		log.Printf("agent shutdown: %v", err)
	}
}
