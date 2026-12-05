package tenant

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestContactRoundTrip(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	profile := Onboarding{
		UserID: "user_1", FirstName: "Ada", Surname: "Lovelace", BusinessName: "Ada Co",
		Category: "Technology", Currencies: "USD", Country: "South Africa", State: "contact_done",
		Phone: "+27821234567", WhatsApp: "+27821234567", Timezone: "Africa/Johannesburg",
		QuietHoursStart: "21:00", QuietHoursEnd: "08:00", CallEnabled: true, UpdatedAt: now,
	}
	if err := WriteOnboarding(ctx, db, profile); err != nil {
		t.Fatal(err)
	}
	if err := SetPhoneVerified(ctx, db, profile.UserID); err != nil {
		t.Fatal(err)
	}
	if err := SetWhatsAppOptIn(ctx, db, profile.UserID, true); err != nil {
		t.Fatal(err)
	}
	got, err := ReadOnboarding(ctx, db, profile.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Phone != profile.Phone || got.PhoneVerifiedAt == "" || got.WhatsAppOptedInAt == "" {
		t.Fatalf("unexpected contact: %+v", got)
	}

	thread, err := UpsertWhatsAppThread(ctx, db, WhatsAppThread{
		ID: "wat_1", WaID: "+27821234567", DisplayName: "Ada",
		LastInboundAt: now, WindowExpiresAt: now, CreatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if thread.ID != "wat_1" {
		t.Fatalf("unexpected thread: %+v", thread)
	}
	if err := InsertWhatsAppMessage(ctx, db, WhatsAppMessage{ID: "wam_1", ThreadID: thread.ID, Direction: "inbound", Body: "hi", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := InsertCallLog(ctx, db, CallLog{ID: "call_1", ProviderSID: "CA1", To: profile.Phone, Status: "queued", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := UpdateCallLogStatus(ctx, db, "CA1", "completed", 12, ""); err != nil {
		t.Fatal(err)
	}
}
