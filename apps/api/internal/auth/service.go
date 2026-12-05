package auth

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"argus-harness/apps/api/internal/config"
	"argus-harness/apps/api/internal/geo"
	"argus-harness/apps/api/internal/id"
	"argus-harness/apps/api/internal/store"
	"argus-harness/apps/api/internal/tenant"
	"argus-harness/apps/api/internal/validate"

	"github.com/clerk/clerk-sdk-go/v2"
	clerkemail "github.com/clerk/clerk-sdk-go/v2/emailaddress"
	clerkhttp "github.com/clerk/clerk-sdk-go/v2/http"
	"github.com/clerk/clerk-sdk-go/v2/signintoken"
	clerkuser "github.com/clerk/clerk-sdk-go/v2/user"
)

type Service struct {
	cfg     config.Config
	store   *store.Store
	tenants *tenant.Provisioner
	geo     *geo.Resolver
	signer  *TokenSigner
	http    *http.Client
}

type StartRequest struct {
	Email      string
	DeviceID   string
	DeviceName string
	IP         string
	UserAgent  string
}

type StartResult struct {
	ChallengeID string
	Email       string
}

type VerifyRequest struct {
	ChallengeID string
	Code        string
	DeviceID    string
	DeviceName  string
	IP          string
	UserAgent   string
}

type VerifyResult struct {
	Ticket    string
	NextPath  string
	Created   bool
	TenantID  string
	FlowToken string
	Email     string
}

type MeResult struct {
	User     store.User
	NextPath string
	Created  bool
	TenantID string
}

func NewService(cfg config.Config, control *store.Store, tenants *tenant.Provisioner, geoResolver *geo.Resolver, signer *TokenSigner) *Service {
	return &Service{
		cfg:     cfg,
		store:   control,
		tenants: tenants,
		geo:     geoResolver,
		signer:  signer,
		http:    &http.Client{Timeout: 15 * time.Second},
	}
}

func (s *Service) StartEmail(ctx context.Context, request StartRequest) (StartResult, error) {
	email, ok := validate.Email(request.Email)
	if !ok {
		return StartResult{}, errors.New("invalid email")
	}
	if _, ok := validate.DeviceID(request.DeviceID); !ok {
		return StartResult{}, errors.New("invalid device id")
	}
	if _, ok := validate.Text(request.DeviceName, 120); !ok {
		return StartResult{}, errors.New("invalid device name")
	}

	clerkUser, err := s.findOrCreateClerkUser(ctx, email)
	if err != nil {
		return StartResult{}, err
	}
	emailAddressID, err := s.emailAddressID(ctx, clerkUser, email)
	if err != nil {
		return StartResult{}, err
	}

	verification, err := s.prepareVerification(ctx, emailAddressID)
	if err != nil {
		return StartResult{}, err
	}

	now := time.Now().UTC()
	challenge := store.Challenge{
		ID:             id.New("chl"),
		Email:          email,
		ClerkUserID:    clerkUser.ID,
		EmailAddressID: emailAddressID,
		VerificationID: verification.ID,
		ExpiresAt:      now.Add(s.cfg.ChallengeTTL).Format(time.RFC3339Nano),
		CreatedAt:      now.Format(time.RFC3339Nano),
	}
	if err := s.store.CreateChallenge(ctx, challenge); err != nil {
		return StartResult{}, err
	}

	return StartResult{ChallengeID: challenge.ID, Email: email}, nil
}

func (s *Service) VerifyEmail(ctx context.Context, request VerifyRequest) (VerifyResult, error) {
	challengeID := strings.TrimSpace(request.ChallengeID)
	code, ok := validate.Code(request.Code)
	if !ok {
		return VerifyResult{}, errors.New("invalid code")
	}
	if challengeID == "" {
		return VerifyResult{}, errors.New("invalid challenge")
	}
	deviceID, ok := validate.DeviceID(request.DeviceID)
	if !ok {
		return VerifyResult{}, errors.New("invalid device id")
	}
	deviceName, ok := validate.Text(request.DeviceName, 120)
	if !ok {
		return VerifyResult{}, errors.New("invalid device name")
	}

	challenge, err := s.store.ChallengeByID(ctx, challengeID)
	if err != nil {
		return VerifyResult{}, err
	}
	if challenge.ConsumedAt.Valid {
		return VerifyResult{}, errors.New("challenge already used")
	}
	expiresAt, err := time.Parse(time.RFC3339Nano, challenge.ExpiresAt)
	if err != nil || time.Now().After(expiresAt) {
		return VerifyResult{}, errors.New("challenge expired")
	}

	verification, err := s.attemptVerification(ctx, challenge.EmailAddressID, challenge.VerificationID, code)
	if err != nil {
		return VerifyResult{}, err
	}
	if verification.Status != "verified" {
		return VerifyResult{}, fmt.Errorf("verification status: %s", verification.Status)
	}

	if err := s.store.ConsumeChallenge(ctx, challenge.ID); err != nil {
		return VerifyResult{}, err
	}

	tenantID := id.New("tnt")
	user, created, err := s.store.EnsureUser(ctx, challenge.ClerkUserID, challenge.Email, tenantID)
	if err != nil {
		return VerifyResult{}, err
	}
	if _, err := s.tenants.Ensure(ctx, user); err != nil {
		return VerifyResult{}, err
	}

	s.logLogin(ctx, user, created, request.IP, deviceID, deviceName, request.UserAgent)

	ticket, err := signintoken.Create(ctx, &signintoken.CreateParams{
		UserID:           clerk.String(user.ClerkUserID),
		ExpiresInSeconds: clerk.Int64(120),
	})
	if err != nil {
		return VerifyResult{}, err
	}

	flowToken, err := s.signer.Sign(user.ClerkUserID, 24*time.Hour)
	if err != nil {
		return VerifyResult{}, err
	}

	nextPath := nextPathFor(user, created, flowToken)

	return VerifyResult{
		Ticket:    ticket.Token,
		NextPath:  nextPath,
		Created:   created,
		TenantID:  user.TenantID,
		FlowToken: flowToken,
		Email:     user.Email,
	}, nil
}

func (s *Service) Me(ctx context.Context, clerkUserID string, request StartRequest, logEvent bool) (MeResult, error) {
	clerkUser, err := clerkuser.Get(ctx, clerkUserID)
	if err != nil {
		return MeResult{}, err
	}
	email := primaryEmail(clerkUser)
	if email == "" {
		return MeResult{}, errors.New("account has no email address")
	}

	tenantID := id.New("tnt")
	user, created, err := s.store.EnsureUser(ctx, clerkUser.ID, email, tenantID)
	if err != nil {
		return MeResult{}, err
	}
	if _, err := s.tenants.Ensure(ctx, user); err != nil {
		return MeResult{}, err
	}
	if logEvent {
		deviceID, ok := validate.DeviceID(request.DeviceID)
		if !ok {
			return MeResult{}, errors.New("invalid device id")
		}
		deviceName, ok := validate.Text(request.DeviceName, 120)
		if !ok {
			return MeResult{}, errors.New("invalid device name")
		}
		s.logLogin(ctx, user, created, request.IP, deviceID, deviceName, request.UserAgent)
	}

	flowToken, err := s.signer.Sign(user.ClerkUserID, 24*time.Hour)
	if err != nil {
		return MeResult{}, err
	}
	return MeResult{User: user, NextPath: nextPathFor(user, created, flowToken), Created: created, TenantID: user.TenantID}, nil
}

func (s *Service) findOrCreateClerkUser(ctx context.Context, email string) (*clerk.User, error) {
	users, err := clerkuser.List(ctx, &clerkuser.ListParams{EmailAddresses: []string{email}})
	if err == nil && len(users.Users) > 0 {
		return users.Users[0], nil
	}
	if err != nil {
		return nil, err
	}

	user, err := clerkuser.Create(ctx, &clerkuser.CreateParams{
		EmailAddresses:          &[]string{email},
		SkipPasswordRequirement: clerk.Bool(true),
		SkipPasswordChecks:      clerk.Bool(true),
	})
	if err != nil {
		return nil, err
	}
	return user, nil
}

func (s *Service) emailAddressID(ctx context.Context, user *clerk.User, email string) (string, error) {
	for _, address := range user.EmailAddresses {
		if strings.EqualFold(address.EmailAddress, email) {
			return address.ID, nil
		}
	}
	address, err := clerkemail.Create(ctx, &clerkemail.CreateParams{
		UserID:       clerk.String(user.ID),
		EmailAddress: clerk.String(email),
		Primary:      clerk.Bool(true),
	})
	if err != nil {
		return "", err
	}
	return address.ID, nil
}

type verificationResponse struct {
	clerk.APIResource
	Object   string `json:"object"`
	ID       string `json:"id"`
	Status   string `json:"status"`
	Strategy string `json:"strategy"`
	Attempts *int64 `json:"attempts"`
	ExpireAt *int64 `json:"expire_at"`
}

func (s *Service) prepareVerification(ctx context.Context, emailAddressID string) (verificationResponse, error) {
	return s.clerkVerification(ctx, "/email_addresses/"+emailAddressID+"/prepare_verification", nil)
}

func (s *Service) attemptVerification(ctx context.Context, emailAddressID, verificationID, code string) (verificationResponse, error) {
	body := map[string]string{"verification_id": verificationID, "code": code}
	return s.clerkVerification(ctx, "/email_addresses/"+emailAddressID+"/attempt_verification", body)
}

func (s *Service) clerkVerification(ctx context.Context, path string, body any) (verificationResponse, error) {
	var payload io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return verificationResponse{}, err
		}
		payload = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.ClerkAPIBaseURL+path, payload)
	if err != nil {
		return verificationResponse{}, err
	}
	req.Header.Set("Authorization", "Bearer "+s.cfg.ClerkSecretKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Clerk-API-Version", s.cfg.ClerkAPIVersion)
	response, err := s.http.Do(req)
	if err != nil {
		return verificationResponse{}, err
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return verificationResponse{}, fmt.Errorf("clerk verification failed: %s %s", response.Status, string(message))
	}
	var verification verificationResponse
	if err := json.NewDecoder(response.Body).Decode(&verification); err != nil {
		return verificationResponse{}, err
	}
	return verification, nil
}

func (s *Service) logLogin(ctx context.Context, user store.User, created bool, ip, deviceID, deviceName, userAgent string) {
	location := s.geo.Lookup(ctx, ip)
	eventType := "login"
	if created {
		eventType = "signup"
	}
	db, _, err := s.tenants.DB(ctx, user)
	if err != nil {
		return
	}
	defer db.Close()
	_ = tenant.WriteLoginEvent(ctx, db, tenant.LoginEvent{
		ID:         id.New("evt"),
		UserID:     user.ID,
		Email:      user.Email,
		EventType:  eventType,
		IP:         ip,
		Country:    location.Country,
		City:       location.City,
		DeviceID:   deviceID,
		DeviceName: deviceName,
		UserAgent:  userAgent,
		CreatedAt:  time.Now().UTC().Format(time.RFC3339Nano),
	})
}

func nextPathFor(user store.User, created bool, flowToken string) string {
	if created || user.OnboardingState == "signed_up" || user.OnboardingState == "about_done" || user.OnboardingState == "business_done" || user.OnboardingState == "contact_done" {
		step := "about"
		if user.OnboardingState == "about_done" {
			step = "business"
		}
		if user.OnboardingState == "business_done" {
			step = "contact"
		}
		if user.OnboardingState == "contact_done" {
			step = "ready"
		}
		return "/setup?step=" + step + "&flow=" + flowToken
	}
	return "/chat?tenant=" + user.TenantID
}

func primaryEmail(user *clerk.User) string {
	if user.PrimaryEmailAddressID != nil {
		for _, address := range user.EmailAddresses {
			if address.ID == *user.PrimaryEmailAddressID {
				return strings.ToLower(address.EmailAddress)
			}
		}
	}
	if len(user.EmailAddresses) > 0 {
		return strings.ToLower(user.EmailAddresses[0].EmailAddress)
	}
	return ""
}

func (s *Service) SessionClaims(ctx context.Context) (*clerk.SessionClaims, error) {
	claims, ok := clerk.SessionClaimsFromContext(ctx)
	if !ok || claims == nil {
		return nil, errors.New("missing session")
	}
	return claims, nil
}

func RequireAuth() func(http.Handler) http.Handler {
	return clerkhttp.RequireHeaderAuthorization()
}

func IsNotFound(err error) bool {
	return errors.Is(err, sql.ErrNoRows)
}
