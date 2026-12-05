package contact

import (
	"testing"
	"time"

	"argus-harness/apps/api/internal/config"
	"argus-harness/apps/api/internal/tenant"
)

func TestInAllowedHours(t *testing.T) {
	profile := tenant.Onboarding{Timezone: "Africa/Johannesburg", QuietHoursStart: "21:00", QuietHoursEnd: "08:00"}
	loc, err := time.LoadLocation(profile.Timezone)
	if err != nil {
		t.Fatal(err)
	}
	if !inAllowedHours(profile, time.Date(2026, 1, 1, 10, 0, 0, 0, loc)) {
		t.Fatal("10:00 should be allowed")
	}
	if inAllowedHours(profile, time.Date(2026, 1, 1, 22, 0, 0, 0, loc)) {
		t.Fatal("22:00 should be quiet")
	}
	if inAllowedHours(profile, time.Date(2026, 1, 1, 7, 0, 0, 0, loc)) {
		t.Fatal("07:00 should be quiet")
	}
}

func TestStatusFromProfile(t *testing.T) {
	status := statusFromProfile(tenant.Onboarding{
		Phone: "+27821234567", PhoneVerifiedAt: "now", CallConsentAt: "now", CallEnabled: true,
		WhatsApp: "+27821234567", WhatsAppOptedInAt: "now", WhatsAppConsentAt: "now",
	}, config.Config{TwilioAccountSID: "AC123", TwilioVoiceFrom: "+15550001111", TwilioWhatsAppFrom: "whatsapp:+15550001111"})
	if !status.CallsAvailable || !status.WhatsAppAvailable || !status.PhoneVerified || !status.WhatsAppOptedIn {
		t.Fatalf("unexpected status: %+v", status)
	}
}
