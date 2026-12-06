package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	Environment               string
	Addr                      string
	WebOrigins                []string
	ClerkSecretKey            string
	ClerkAPIBaseURL           string
	ClerkAPIVersion           string
	ControlDatabaseURL        string
	ControlAuthToken          string
	TursoPlatformToken        string
	TursoOrganization         string
	TursoGroup                string
	TenantDataDir             string
	OnboardingTokenSecret     string
	GeoIPDatabasePath         string
	IPGeolocationEndpoint     string
	AuthRequestLimit          int
	AuthRequestWindow         time.Duration
	AuthVerifyLimit           int
	AuthVerifyWindow          time.Duration
	ChallengeTTL              time.Duration
	SessionCookieName         string
	ComposioAPIKey            string
	ComposioBaseURL           string
	ComposioGoogleAuthID      string
	ComposioWebhookSecret     string
	ComposioWebhookURL        string
	LLMAPIKey                 string
	LLMBaseURL                string
	LLMModel                  string
	PineconeAPIKey            string
	PineconeIndexHost         string
	PineconeAPIVersion        string
	PineconeTextField         string
	R2AccountID               string
	R2AccessKeyID             string
	R2SecretAccessKey         string
	R2Bucket                  string
	R2PublicBaseURL           string
	StorageProvider           string
	S3Bucket                  string
	S3Region                  string
	S3PublicBaseURL           string
	ExaAPIKey                 string
	TwilioAccountSID          string
	TwilioAuthToken           string
	TwilioVoiceFrom           string
	TwilioWhatsAppFrom        string
	TwilioVerifyServiceSID    string
	TwilioWebhookBaseURL      string
	TwilioWhatsAppTemplateSID string
	TwilioSandboxJoinCode     string
	TwilioDefaultTenantID     string
}

func Load() (Config, error) {
	_ = godotenv.Load()

	cfg := Config{
		Environment:               env("ENVIRONMENT", env("APP_ENV", "development")),
		Addr:                      env("ADDR", ":8080"),
		WebOrigins:                split(env("WEB_ORIGINS", "http://localhost:3000")),
		ClerkSecretKey:            os.Getenv("CLERK_SECRET_KEY"),
		ClerkAPIBaseURL:           env("CLERK_API_BASE_URL", "https://api.clerk.com/v1"),
		ClerkAPIVersion:           env("CLERK_API_VERSION", "2026-08-20"),
		ControlDatabaseURL:        env("TURSO_DATABASE_URL", "file:data/control.db"),
		ControlAuthToken:          os.Getenv("TURSO_AUTH_TOKEN"),
		TursoPlatformToken:        os.Getenv("TURSO_PLATFORM_TOKEN"),
		TursoOrganization:         os.Getenv("TURSO_ORGANIZATION"),
		TursoGroup:                os.Getenv("TURSO_GROUP"),
		TenantDataDir:             env("TENANT_DATA_DIR", "data/tenants"),
		OnboardingTokenSecret:     os.Getenv("ONBOARDING_TOKEN_SECRET"),
		GeoIPDatabasePath:         os.Getenv("GEOIP_DATABASE_PATH"),
		IPGeolocationEndpoint:     env("IP_GEOLOCATION_ENDPOINT", "http://ip-api.com/json/%s?fields=status,country,city"),
		AuthRequestLimit:          envInt("AUTH_REQUEST_LIMIT", 12),
		AuthRequestWindow:         envDuration("AUTH_REQUEST_WINDOW", time.Minute),
		AuthVerifyLimit:           envInt("AUTH_VERIFY_LIMIT", 8),
		AuthVerifyWindow:          envDuration("AUTH_VERIFY_WINDOW", time.Minute),
		ChallengeTTL:              envDuration("AUTH_CHALLENGE_TTL", 10*time.Minute),
		SessionCookieName:         env("SESSION_COOKIE_NAME", "__session"),
		ComposioAPIKey:            os.Getenv("COMPOSIO_API_KEY"),
		ComposioBaseURL:           env("COMPOSIO_BASE_URL", "https://backend.composio.dev/api/v3"),
		ComposioGoogleAuthID:      os.Getenv("COMPOSIO_GOOGLE_AUTH_CONFIG_ID"),
		ComposioWebhookSecret:     os.Getenv("COMPOSIO_WEBHOOK_SECRET"),
		ComposioWebhookURL:        os.Getenv("COMPOSIO_WEBHOOK_URL"),
		LLMAPIKey:                 os.Getenv("LLM_API_KEY"),
		LLMBaseURL:                env("LLM_BASE_URL", "https://api.openai.com/v1"),
		LLMModel:                  env("LLM_MODEL", "gpt-4o-mini"),
		PineconeAPIKey:            os.Getenv("PINECONE_API_KEY"),
		PineconeIndexHost:         os.Getenv("PINECONE_INDEX_HOST"),
		PineconeAPIVersion:        env("PINECONE_API_VERSION", "2025-10"),
		PineconeTextField:         env("PINECONE_TEXT_FIELD", "chunk_text"),
		R2AccountID:               os.Getenv("R2_ACCOUNT_ID"),
		R2AccessKeyID:             os.Getenv("R2_ACCESS_KEY_ID"),
		R2SecretAccessKey:         os.Getenv("R2_SECRET_ACCESS_KEY"),
		R2Bucket:                  os.Getenv("R2_BUCKET"),
		R2PublicBaseURL:           os.Getenv("R2_PUBLIC_BASE_URL"),
		StorageProvider:           env("STORAGE_PROVIDER", "r2"),
		S3Bucket:                  os.Getenv("S3_BUCKET"),
		S3Region:                  env("S3_REGION", "eu-north-1"),
		S3PublicBaseURL:           os.Getenv("S3_PUBLIC_BASE_URL"),
		ExaAPIKey:                 os.Getenv("EXA_API_KEY"),
		TwilioAccountSID:          os.Getenv("TWILIO_ACCOUNT_SID"),
		TwilioAuthToken:           os.Getenv("TWILIO_AUTH_TOKEN"),
		TwilioVoiceFrom:           os.Getenv("TWILIO_VOICE_FROM"),
		TwilioWhatsAppFrom:        os.Getenv("TWILIO_WHATSAPP_FROM"),
		TwilioVerifyServiceSID:    os.Getenv("TWILIO_VERIFY_SERVICE_SID"),
		TwilioWebhookBaseURL:      os.Getenv("TWILIO_WEBHOOK_BASE_URL"),
		TwilioWhatsAppTemplateSID: os.Getenv("TWILIO_WHATSAPP_TEMPLATE_SID"),
		TwilioSandboxJoinCode:     os.Getenv("TWILIO_SANDBOX_JOIN_CODE"),
		TwilioDefaultTenantID:     os.Getenv("TWILIO_DEFAULT_TENANT_ID"),
	}

	if cfg.ClerkSecretKey == "" {
		return Config{}, errors.New("CLERK_SECRET_KEY is required")
	}

	if cfg.OnboardingTokenSecret == "" {
		return Config{}, errors.New("ONBOARDING_TOKEN_SECRET is required")
	}

	if strings.EqualFold(cfg.Environment, "production") && cfg.ComposioAPIKey != "" && strings.TrimSpace(cfg.ComposioWebhookSecret) == "" {
		return Config{}, errors.New("COMPOSIO_WEBHOOK_SECRET is required in production")
	}
	if strings.EqualFold(cfg.Environment, "production") && strings.TrimSpace(cfg.TwilioAccountSID) != "" && strings.TrimSpace(cfg.TwilioAuthToken) == "" {
		return Config{}, errors.New("TWILIO_AUTH_TOKEN is required in production when Twilio is configured")
	}

	if err := os.MkdirAll(cfg.TenantDataDir, 0o755); err != nil {
		return Config{}, err
	}

	if strings.HasPrefix(cfg.ControlDatabaseURL, "file:") {
		path := strings.TrimPrefix(cfg.ControlDatabaseURL, "file:")
		if dir := filepath.Dir(path); dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return Config{}, err
			}
		}
	}

	return cfg, nil
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func split(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func envInt(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	var parsed int
	if _, err := fmt.Sscanf(value, "%d", &parsed); err != nil {
		return fallback
	}
	return parsed
}

func envDuration(key string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return fallback
	}
	return parsed
}
