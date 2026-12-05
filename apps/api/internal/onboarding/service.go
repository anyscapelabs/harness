package onboarding

import (
	"context"
	"errors"
	"strings"
	"time"

	"argus-harness/apps/api/internal/auth"
	"argus-harness/apps/api/internal/store"
	"argus-harness/apps/api/internal/tenant"
	"argus-harness/apps/api/internal/validate"
)

var categories = []string{
	"Retail",
	"E-commerce",
	"Food & Beverage",
	"Hospitality",
	"Professional Services",
	"Health & Wellness",
	"Beauty & Personal Care",
	"Fitness",
	"Education",
	"Real Estate",
	"Construction",
	"Creative & Media",
	"Technology",
	"Finance",
	"Transportation",
	"Home Services",
	"Other",
}

var countries = []string{"South Africa", "Zimbabwe", "Zambia", "Botswana"}

var currencies = []string{"USD", "ZWL", "ZAR"}

type Service struct {
	store   *store.Store
	tenants *tenant.Provisioner
	signer  *auth.TokenSigner
}

type AboutRequest struct {
	FirstName string
	Surname   string
	Flow      string
}

type BusinessRequest struct {
	BusinessName   string
	Category       string
	CustomCategory string
	Currencies     []string
	Country        string
	Flow           string
}

type ContactRequest struct {
	Phone           string
	WhatsApp        string
	CallConsent     bool
	WhatsAppConsent bool
	Timezone        string
	QuietHoursStart string
	QuietHoursEnd   string
	Flow            string
}

type Result struct {
	NextPath string
	State    string
}

func NewService(control *store.Store, tenants *tenant.Provisioner, signer *auth.TokenSigner) *Service {
	return &Service{store: control, tenants: tenants, signer: signer}
}

func (s *Service) About(ctx context.Context, clerkUserID string, request AboutRequest) (Result, error) {
	user, err := s.authorizedUser(ctx, clerkUserID, request.Flow)
	if err != nil {
		return Result{}, err
	}
	firstName, ok := validate.Name(request.FirstName)
	if !ok {
		return Result{}, errors.New("invalid first name")
	}
	surname, ok := validate.Name(request.Surname)
	if !ok {
		return Result{}, errors.New("invalid surname")
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return Result{}, err
	}
	defer db.Close()
	profile, _ := tenant.ReadOnboarding(ctx, db, user.ID)
	profile.UserID = user.ID
	profile.FirstName = firstName
	profile.Surname = surname
	profile.State = "about_done"
	profile.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := tenant.WriteOnboarding(ctx, db, profile); err != nil {
		return Result{}, err
	}
	if err := s.store.UpdateOnboardingState(ctx, user.ID, "about_done"); err != nil {
		return Result{}, err
	}
	flowToken, err := s.signer.Sign(user.ClerkUserID, 24*time.Hour)
	if err != nil {
		return Result{}, err
	}
	return Result{NextPath: "/setup?step=business&flow=" + flowToken, State: "about_done"}, nil
}

func (s *Service) Business(ctx context.Context, clerkUserID string, request BusinessRequest) (Result, error) {
	user, err := s.authorizedUser(ctx, clerkUserID, request.Flow)
	if err != nil {
		return Result{}, err
	}
	businessName, ok := validate.Text(request.BusinessName, 160)
	if !ok {
		return Result{}, errors.New("invalid business name")
	}
	category, ok := validate.OneOf(request.Category, categories)
	if !ok {
		return Result{}, errors.New("invalid category")
	}
	customCategory := ""
	if category == "Other" {
		customCategory, ok = validate.Text(request.CustomCategory, 80)
		if !ok {
			return Result{}, errors.New("invalid custom category")
		}
	}
	country, ok := validate.OneOf(request.Country, countries)
	if !ok {
		return Result{}, errors.New("invalid country")
	}
	if len(request.Currencies) == 0 {
		return Result{}, errors.New("currency is required")
	}
	selected := make([]string, 0, len(request.Currencies))
	for _, currency := range request.Currencies {
		value, ok := validate.OneOf(currency, currencies)
		if !ok {
			return Result{}, errors.New("invalid currency")
		}
		selected = append(selected, value)
	}

	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return Result{}, err
	}
	defer db.Close()
	profile, _ := tenant.ReadOnboarding(ctx, db, user.ID)
	profile.UserID = user.ID
	profile.BusinessName = businessName
	profile.Category = category
	profile.CustomCategory = customCategory
	profile.Currencies = strings.Join(selected, ",")
	profile.Country = country
	profile.State = "business_done"
	profile.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := tenant.WriteOnboarding(ctx, db, profile); err != nil {
		return Result{}, err
	}
	if err := s.store.UpdateOnboardingState(ctx, user.ID, "business_done"); err != nil {
		return Result{}, err
	}
	flowToken, err := s.signer.Sign(user.ClerkUserID, 24*time.Hour)
	if err != nil {
		return Result{}, err
	}
	return Result{NextPath: "/setup?step=contact&flow=" + flowToken, State: "business_done"}, nil
}

func (s *Service) Contact(ctx context.Context, clerkUserID string, request ContactRequest) (Result, error) {
	user, err := s.authorizedUser(ctx, clerkUserID, request.Flow)
	if err != nil {
		return Result{}, err
	}
	phone, ok := validate.Phone(request.Phone)
	if !ok {
		return Result{}, errors.New("invalid phone number")
	}
	whatsapp := phone
	if strings.TrimSpace(request.WhatsApp) != "" {
		whatsapp, ok = validate.Phone(request.WhatsApp)
		if !ok {
			return Result{}, errors.New("invalid WhatsApp number")
		}
	}
	timezone := strings.TrimSpace(request.Timezone)
	if timezone == "" {
		timezone = "Africa/Johannesburg"
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return Result{}, errors.New("invalid timezone")
	}
	quietStart := strings.TrimSpace(request.QuietHoursStart)
	if quietStart == "" {
		quietStart = "21:00"
	}
	quietEnd := strings.TrimSpace(request.QuietHoursEnd)
	if quietEnd == "" {
		quietEnd = "08:00"
	}
	if _, err := time.Parse("15:04", quietStart); err != nil {
		return Result{}, errors.New("invalid quiet hours start")
	}
	if _, err := time.Parse("15:04", quietEnd); err != nil {
		return Result{}, errors.New("invalid quiet hours end")
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return Result{}, err
	}
	defer db.Close()
	profile, _ := tenant.ReadOnboarding(ctx, db, user.ID)
	profile.UserID = user.ID
	if profile.Timezone == "" {
		profile.Timezone = "Africa/Johannesburg"
	}
	if profile.QuietHoursStart == "" {
		profile.QuietHoursStart = "21:00"
	}
	if profile.QuietHoursEnd == "" {
		profile.QuietHoursEnd = "08:00"
	}
	profile.Phone = phone
	profile.WhatsApp = whatsapp
	profile.Timezone = timezone
	profile.QuietHoursStart = quietStart
	profile.QuietHoursEnd = quietEnd
	profile.State = "contact_done"
	profile.CallEnabled = request.CallConsent
	profile.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	now := profile.UpdatedAt
	if request.CallConsent {
		profile.CallConsentAt = now
	}
	if request.WhatsAppConsent {
		profile.WhatsAppConsentAt = now
	}
	if err := tenant.WriteOnboarding(ctx, db, profile); err != nil {
		return Result{}, err
	}
	if err := tenant.SetContact(ctx, db, user.ID, phone, whatsapp, timezone, quietStart, quietEnd, request.CallConsent, request.WhatsAppConsent); err != nil {
		return Result{}, err
	}
	if err := s.store.UpdateOnboardingState(ctx, user.ID, "contact_done"); err != nil {
		return Result{}, err
	}
	flowToken, err := s.signer.Sign(user.ClerkUserID, 24*time.Hour)
	if err != nil {
		return Result{}, err
	}
	return Result{NextPath: "/setup?step=ready&flow=" + flowToken, State: "contact_done"}, nil
}

func (s *Service) Complete(ctx context.Context, clerkUserID, flow string) (Result, error) {
	user, err := s.authorizedUser(ctx, clerkUserID, flow)
	if err != nil {
		return Result{}, err
	}
	db, tenantRecord, err := s.tenants.DB(ctx, user)
	if err != nil {
		return Result{}, err
	}
	defer db.Close()
	profile, err := tenant.ReadOnboarding(ctx, db, user.ID)
	if err != nil {
		return Result{}, err
	}
	if profile.State != "business_done" && profile.State != "contact_done" && profile.State != "provisioned" {
		return Result{}, errors.New("onboarding is not ready")
	}
	profile.State = "provisioned"
	profile.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := tenant.WriteOnboarding(ctx, db, profile); err != nil {
		return Result{}, err
	}
	if err := s.store.UpdateOnboardingState(ctx, user.ID, "provisioned"); err != nil {
		return Result{}, err
	}
	return Result{NextPath: "/chat?tenant=" + tenantRecord.ID, State: "provisioned"}, nil
}

func (s *Service) authorizedUser(ctx context.Context, clerkUserID, flow string) (store.User, error) {
	subject, err := s.signer.Verify(flow)
	if err != nil || subject != clerkUserID {
		return store.User{}, errors.New("invalid onboarding flow")
	}
	user, err := s.store.UserByClerkID(ctx, clerkUserID)
	if err != nil {
		return store.User{}, err
	}
	return user, nil
}
