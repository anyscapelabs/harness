package tenant

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"argus-harness/apps/api/internal/id"
)

const (
	DailyTokenLimit   int64 = 3_000_000
	MonthlyTokenLimit int64 = 60_000_000
)

var ErrTokenQuotaExceeded = errors.New("token quota exceeded")

type ModelUsage struct {
	PromptTokens     int64
	CompletionTokens int64
	TotalTokens      int64
	ReportedTotal    int64
	CachedTokens     int64
	Estimated        bool
	RequestID        string
	Model            string
	Status           string
	Error            string
}

type TokenUsage struct {
	DailyUsed         int64   `json:"daily_used"`
	DailyUsedTokens   int64   `json:"daily_used_tokens"`
	DailyLimit        int64   `json:"daily_limit"`
	DailyRemaining    int64   `json:"daily_remaining"`
	DailyPercent      float64 `json:"daily_percent"`
	DailyResetAt      string  `json:"daily_reset_at"`
	MonthlyUsed       int64   `json:"monthly_used"`
	MonthlyUsedTokens int64   `json:"monthly_used_tokens"`
	MonthlyLimit      int64   `json:"monthly_limit"`
	MonthlyRemaining  int64   `json:"monthly_remaining"`
	MonthlyPercent    float64 `json:"monthly_percent"`
	MonthlyResetAt    string  `json:"monthly_reset_at"`
	FirstUsageAt      string  `json:"first_usage_at"`
	Timezone          string  `json:"timezone"`
}

func UsageTimezone(ctx context.Context, db *sql.DB, userID string) *time.Location {
	var name string
	_ = db.QueryRowContext(ctx, `SELECT timezone FROM onboarding WHERE user_id = ?`, userID).Scan(&name)
	if strings.TrimSpace(name) == "" {
		name = "Africa/Johannesburg"
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}

func EnsureUsageAnchor(ctx context.Context, db *sql.DB, now time.Time, loc *time.Location) error {
	_, err := db.ExecContext(ctx, `
		INSERT OR IGNORE INTO token_usage_state (id, daily_anchor_at, monthly_anchor_at, daily_tokens, monthly_tokens, first_usage_at, updated_at)
		VALUES ('default', '', '', 0, 0, '', ?)`, now.In(loc).Format(time.RFC3339Nano))
	return err
}

// AdvanceUsageCycles applies resets anchored to first model usage, preserving
// local time-of-day and never resetting at UTC midnight.
func AdvanceUsageCycles(ctx context.Context, db *sql.DB, now time.Time, loc *time.Location) error {
	var dailyAnchor, monthlyAnchor, firstUsage string
	err := db.QueryRowContext(ctx, `SELECT daily_anchor_at, monthly_anchor_at, first_usage_at FROM token_usage_state WHERE id='default'`).Scan(&dailyAnchor, &monthlyAnchor, &firstUsage)
	if err != nil {
		return err
	}
	local := now.In(loc)
	if strings.TrimSpace(firstUsage) == "" {
		return nil
	}
	first, err := time.ParseInLocation(time.RFC3339Nano, firstUsage, loc)
	if err != nil {
		first = local
	}
	if strings.TrimSpace(dailyAnchor) == "" {
		dailyAnchor = firstUsage
	}
	lastDaily, err := time.ParseInLocation(time.RFC3339Nano, dailyAnchor, loc)
	if err != nil {
		lastDaily = first
	}
	for {
		next := nextDaily(lastDaily, first, loc)
		if local.Before(next) {
			break
		}
		lastDaily = next
		if _, err := db.ExecContext(ctx, `UPDATE token_usage_state SET daily_anchor_at=?, daily_tokens=0, updated_at=? WHERE id='default'`, lastDaily.Format(time.RFC3339Nano), local.Format(time.RFC3339Nano)); err != nil {
			return err
		}
	}
	if strings.TrimSpace(monthlyAnchor) == "" {
		monthlyAnchor = firstUsage
	}
	lastMonthly, err := time.ParseInLocation(time.RFC3339Nano, monthlyAnchor, loc)
	if err != nil {
		lastMonthly = first
	}
	latest := lastMonthly
	for months := 1; ; months++ {
		next := addMonthsFrom(first, months, loc)
		if local.Before(next) {
			break
		}
		latest = next
	}
	if latest.After(lastMonthly) {
		if _, err := db.ExecContext(ctx, `UPDATE token_usage_state SET monthly_anchor_at=?, monthly_tokens=0, updated_at=? WHERE id='default'`, latest.Format(time.RFC3339Nano), local.Format(time.RFC3339Nano)); err != nil {
			return err
		}
	}
	return nil
}

func nextDaily(anchor, first time.Time, loc *time.Location) time.Time {
	year, month, day := anchor.In(loc).Date()
	hour, minute, second := first.In(loc).Clock()
	return time.Date(year, month, day+1, hour, minute, second, first.Nanosecond(), loc)
}

func addMonthsFrom(first time.Time, months int, loc *time.Location) time.Time {
	local := first.In(loc)
	year, month := local.Year(), int(local.Month())+months
	year += (month - 1) / 12
	month = (month-1)%12 + 1
	day := local.Day()
	last := time.Date(year, time.Month(month+1), 0, 0, 0, 0, 0, loc).Day()
	if day > last {
		day = last
	}
	return time.Date(year, time.Month(month), day, local.Hour(), local.Minute(), local.Second(), local.Nanosecond(), loc)
}

func addMonthClamped(t time.Time, loc *time.Location) time.Time {
	local := t.In(loc)
	year, month := local.Year(), int(local.Month())+1
	if month > 12 {
		year++
		month = 1
	}
	day := local.Day()
	last := time.Date(year, time.Month(month+1), 0, 0, 0, 0, 0, loc).Day()
	if day > last {
		day = last
	}
	return time.Date(year, time.Month(month), day, local.Hour(), local.Minute(), local.Second(), local.Nanosecond(), loc)
}

func RemainingModelTokens(ctx context.Context, db *sql.DB) (int64, error) {
	loc, err := tenantUsageLocation(ctx, db)
	if err != nil {
		return 0, err
	}
	now := time.Now()
	if err := EnsureUsageAnchor(ctx, db, now, loc); err != nil {
		return 0, err
	}
	if err := AdvanceUsageCycles(ctx, db, now, loc); err != nil {
		return 0, err
	}
	var daily, monthly int64
	if err := db.QueryRowContext(ctx, `SELECT daily_tokens, monthly_tokens FROM token_usage_state WHERE id='default'`).Scan(&daily, &monthly); err != nil {
		return 0, err
	}
	remaining := min64(DailyTokenLimit-daily, MonthlyTokenLimit-monthly)
	if remaining < 0 {
		remaining = 0
	}
	return remaining, nil
}

func CanUseModelTokens(ctx context.Context, db *sql.DB, want int64) (bool, error) {
	remaining, err := RemainingModelTokens(ctx, db)
	if err != nil {
		return false, err
	}
	return want <= remaining, nil
}

func RecordModelUsage(ctx context.Context, db *sql.DB, usage ModelUsage) error {
	tokens := usage.TotalTokens
	if tokens < 0 {
		tokens = 0
	}
	loc, err := tenantUsageLocation(ctx, db)
	if err != nil {
		return err
	}
	now := time.Now()
	if err := EnsureUsageAnchor(ctx, db, now, loc); err != nil {
		return err
	}
	var firstUsage string
	if err := db.QueryRowContext(ctx, `SELECT first_usage_at FROM token_usage_state WHERE id='default'`).Scan(&firstUsage); err != nil {
		return err
	}
	if strings.TrimSpace(firstUsage) == "" {
		firstUsage = now.In(loc).Format(time.RFC3339Nano)
		if _, err := db.ExecContext(ctx, `UPDATE token_usage_state SET first_usage_at=?, daily_anchor_at=?, monthly_anchor_at=? WHERE id='default'`, firstUsage, firstUsage, firstUsage); err != nil {
			return err
		}
	}
	if err := AdvanceUsageCycles(ctx, db, now, loc); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `UPDATE token_usage_state SET daily_tokens=daily_tokens+?, monthly_tokens=monthly_tokens+?, updated_at=? WHERE id='default'`, tokens, tokens, now.In(loc).Format(time.RFC3339Nano)); err != nil {
		return err
	}
	return LogModelUsageEvent(ctx, db, usage, now.In(loc))
}

func LogModelUsageEvent(ctx context.Context, db *sql.DB, usage ModelUsage, at time.Time) error {
	_, err := db.ExecContext(ctx, `INSERT INTO token_usage_events (id, prompt_tokens, completion_tokens, total_tokens, cached_tokens, estimated, request_id, model, status, error, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id.New("usage"), usage.PromptTokens, usage.CompletionTokens, usage.TotalTokens, usage.CachedTokens, usage.Estimated, usage.RequestID, usage.Model, usage.Status, usage.Error, at.Format(time.RFC3339Nano))
	return err
}

func ReadTokenUsage(ctx context.Context, db *sql.DB, userID string) (TokenUsage, error) {
	loc := UsageTimezone(ctx, db, userID)
	now := time.Now()
	if err := EnsureUsageAnchor(ctx, db, now, loc); err != nil {
		return TokenUsage{}, err
	}
	if err := AdvanceUsageCycles(ctx, db, now, loc); err != nil {
		return TokenUsage{}, err
	}
	var u TokenUsage
	var dailyAnchor, monthlyAnchor, firstUsage string
	if err := db.QueryRowContext(ctx, `SELECT daily_tokens, monthly_tokens, daily_anchor_at, monthly_anchor_at, first_usage_at FROM token_usage_state WHERE id='default'`).Scan(&u.DailyUsed, &u.MonthlyUsed, &dailyAnchor, &monthlyAnchor, &firstUsage); err != nil {
		return TokenUsage{}, err
	}
	u.DailyUsedTokens = u.DailyUsed
	u.MonthlyUsedTokens = u.MonthlyUsed
	u.DailyLimit = DailyTokenLimit
	u.MonthlyLimit = MonthlyTokenLimit
	u.DailyRemaining = max64(0, u.DailyLimit-u.DailyUsed)
	u.MonthlyRemaining = max64(0, u.MonthlyLimit-u.MonthlyUsed)
	u.DailyPercent = percent(u.DailyUsed, u.DailyLimit)
	u.MonthlyPercent = percent(u.MonthlyUsed, u.MonthlyLimit)
	u.Timezone = loc.String()
	u.FirstUsageAt = firstUsage
	if first, err := time.ParseInLocation(time.RFC3339Nano, firstUsage, loc); err == nil {
		if anchor, err := time.ParseInLocation(time.RFC3339Nano, dailyAnchor, loc); err == nil {
			u.DailyResetAt = nextDaily(anchor, first, loc).Format(time.RFC3339)
		}
		_ = monthlyAnchor
		for months := 1; ; months++ {
			next := addMonthsFrom(first, months, loc)
			if next.After(now.In(loc)) {
				u.MonthlyResetAt = next.Format(time.RFC3339)
				break
			}
		}
	}
	if u.DailyResetAt == "" {
		u.DailyResetAt = now.In(loc).Add(24 * time.Hour).Format(time.RFC3339)
	}
	if u.MonthlyResetAt == "" {
		u.MonthlyResetAt = addMonthClamped(now.In(loc), loc).Format(time.RFC3339)
	}
	return u, nil
}

func tenantUsageLocation(ctx context.Context, db *sql.DB) (*time.Location, error) {
	var userID string
	if err := db.QueryRowContext(ctx, `SELECT user_id FROM onboarding LIMIT 1`).Scan(&userID); err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	return UsageTimezone(ctx, db, userID), nil
}

func percent(used, limit int64) float64 {
	if limit <= 0 {
		return 100
	}
	value := float64(used) / float64(limit) * 100
	if value < 0 {
		return 0
	}
	if value > 100 {
		return 100
	}
	return value
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
