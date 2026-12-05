package tenant

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func usageTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedFirstUsage(t *testing.T, db *sql.DB, first time.Time) {
	t.Helper()
	if err := EnsureUsageAnchor(context.Background(), db, first, first.Location()); err != nil {
		t.Fatal(err)
	}
	stamp := first.Format(time.RFC3339Nano)
	if _, err := db.Exec(`UPDATE token_usage_state SET first_usage_at=?, daily_anchor_at=?, monthly_anchor_at=?, daily_tokens=100, monthly_tokens=100 WHERE id='default'`, stamp, stamp, stamp); err != nil {
		t.Fatal(err)
	}
}

func usageCounters(t *testing.T, db *sql.DB) (int64, int64) {
	t.Helper()
	var daily, monthly int64
	if err := db.QueryRow(`SELECT daily_tokens, monthly_tokens FROM token_usage_state WHERE id='default'`).Scan(&daily, &monthly); err != nil {
		t.Fatal(err)
	}
	return daily, monthly
}

func TestUsageResetsAtFirstUseLocalTimeNotUTCMidnight(t *testing.T) {
	db := usageTestDB(t)
	loc, err := time.LoadLocation("Africa/Johannesburg")
	if err != nil {
		t.Fatal(err)
	}
	first := time.Date(2026, 1, 31, 22, 15, 0, 0, loc)
	seedFirstUsage(t, db, first)
	ctx := context.Background()

	// 00:30 UTC on Feb 1 is 02:30 in Johannesburg: past UTC midnight but
	// before the first-use anniversary.
	if err := AdvanceUsageCycles(ctx, db, time.Date(2026, 2, 1, 0, 30, 0, 0, time.UTC), loc); err != nil {
		t.Fatal(err)
	}
	if daily, _ := usageCounters(t, db); daily != 100 {
		t.Fatalf("daily reset at UTC midnight: got %d", daily)
	}

	if err := AdvanceUsageCycles(ctx, db, time.Date(2026, 2, 1, 22, 16, 0, 0, loc), loc); err != nil {
		t.Fatal(err)
	}
	if daily, monthly := usageCounters(t, db); daily != 0 || monthly != 100 {
		t.Fatalf("expected daily reset only: daily=%d monthly=%d", daily, monthly)
	}
}

func TestMonthlyResetKeepsFirstUseDay(t *testing.T) {
	db := usageTestDB(t)
	loc, err := time.LoadLocation("Africa/Johannesburg")
	if err != nil {
		t.Fatal(err)
	}
	first := time.Date(2026, 1, 31, 22, 15, 0, 0, loc)
	seedFirstUsage(t, db, first)
	ctx := context.Background()

	if err := AdvanceUsageCycles(ctx, db, time.Date(2026, 2, 28, 22, 16, 0, 0, loc), loc); err != nil {
		t.Fatal(err)
	}
	if _, monthly := usageCounters(t, db); monthly != 0 {
		t.Fatalf("expected February monthly reset, got %d", monthly)
	}

	if _, err := db.Exec(`UPDATE token_usage_state SET monthly_tokens=50 WHERE id='default'`); err != nil {
		t.Fatal(err)
	}
	if err := AdvanceUsageCycles(ctx, db, time.Date(2026, 3, 28, 22, 16, 0, 0, loc), loc); err != nil {
		t.Fatal(err)
	}
	if _, monthly := usageCounters(t, db); monthly != 50 {
		t.Fatalf("monthly anchor drifted to Feb 28: got %d", monthly)
	}

	if err := AdvanceUsageCycles(ctx, db, time.Date(2026, 3, 31, 22, 16, 0, 0, loc), loc); err != nil {
		t.Fatal(err)
	}
	if _, monthly := usageCounters(t, db); monthly != 0 {
		t.Fatalf("expected March 31 monthly reset, got %d", monthly)
	}
}

func TestRecordModelUsageLogsRequest(t *testing.T) {
	db := usageTestDB(t)
	if err := RecordModelUsage(context.Background(), db, ModelUsage{
		PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15,
		RequestID: "req_1", Model: "test-model", Status: "success",
	}); err != nil {
		t.Fatal(err)
	}
	var prompt, completion, total int64
	var requestID, status string
	if err := db.QueryRow(`SELECT prompt_tokens, completion_tokens, total_tokens, request_id, status FROM token_usage_events`).Scan(&prompt, &completion, &total, &requestID, &status); err != nil {
		t.Fatal(err)
	}
	if prompt != 10 || completion != 5 || total != 15 || requestID != "req_1" || status != "success" {
		t.Fatalf("unexpected usage event: %d %d %d %s %s", prompt, completion, total, requestID, status)
	}
}

func TestRemainingModelTokensStopsAtLimit(t *testing.T) {
	db := usageTestDB(t)
	loc, err := time.LoadLocation("Africa/Johannesburg")
	if err != nil {
		t.Fatal(err)
	}
	seedFirstUsage(t, db, time.Now().In(loc))
	if _, err := db.Exec(`UPDATE token_usage_state SET daily_tokens=?, monthly_tokens=0 WHERE id='default'`, DailyTokenLimit-5); err != nil {
		t.Fatal(err)
	}
	remaining, err := RemainingModelTokens(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if remaining != 5 {
		t.Fatalf("expected 5 remaining, got %d", remaining)
	}
	allowed, err := CanUseModelTokens(context.Background(), db, 6)
	if err != nil {
		t.Fatal(err)
	}
	if allowed {
		t.Fatal("allowed usage beyond the daily limit")
	}
}
