package wemini

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/migrations"
)

const usageTestTenant uint64 = 10000

func usageCaller() Caller {
	return Caller{TenantID: usageTestTenant, ExternalType: types.ExternalTypeWechat, ExternalID: "openid-1"}
}

func newUsageTestService(t *testing.T, now time.Time) (*ProfileService, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"))
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	migration, err := migrations.SQLiteFS.ReadFile("sqlite/000059_model_governance.up.sql")
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(migration)).Error)

	svc := NewProfileService(&fakeProfileRepo{}, &fakePhoneExchange{}, &stubFileService{}, db)
	svc.now = func() time.Time { return now }
	return svc, db
}

func seedLedgerDay(t *testing.T, db *gorm.DB, tenant uint64, scope, target, day, currency string, tokens int64) {
	t.Helper()
	require.NoError(t, db.Exec(
		`INSERT INTO model_usage_days (tenant_id, scope, target, day, currency, calls, tokens, micros)
		 VALUES (?, ?, ?, ?, ?, 1, ?, 0)`,
		tenant, scope, target, day, currency, tokens,
	).Error)
}

func seedUsageEvent(
	t *testing.T, db *gorm.DB, id string, tenant uint64, principal string, started time.Time,
	status, quality, reason string, totalTokens, reservedTokens int64,
) {
	t.Helper()
	require.NoError(t, db.Exec(
		`INSERT INTO model_usage_events (
			id, tenant_id, call_id, started_ms, day, duration_ms, model_id, primary_id, model_name,
			provider, kind, attempt, trigger_reason, status, reason, source, purpose, principal,
			api_key_id, channel_id, agent_id, session_id, kb_id, document_id, data_source_id,
			task_id, automation_id, quality, input_tokens, output_tokens, total_tokens, cache_read,
			cache_write, audio_ms, cost_micros, currency, price, reserved_tokens, reserved_micros
		) VALUES (?, ?, ?, ?, ?, 0, 'm1', 'm1', 'model', 'provider', 'chat', 1, '', ?, ?, 'chat', '',
			?, '', '', '', '', '', '', '', '', '', ?, 0, 0, ?, 0, 0, 0, 0, '', '', ?, 0)`,
		id, tenant, id, started.UTC().UnixMilli(), started.UTC().Format("2006-01-02"),
		status, reason, principal, quality, totalTokens, reservedTokens,
	).Error)
}

func TestUsageAllTimeUsesLedgerAndTodayUsesBeijingDay(t *testing.T) {
	// 00:30 Beijing on Dec 22 is still 16:30 UTC on Dec 21.
	now := time.Date(2026, 12, 22, 0, 30, 0, 0, usageLocation)
	svc, db := newUsageTestService(t, now)
	principal := "api_external_user:10000:openid-1"

	seedLedgerDay(t, db, usageTestTenant, "principal", principal, "2026-12-20", "", 100)
	seedLedgerDay(t, db, usageTestTenant, "principal", principal, "2026-12-21", "", 200)
	seedLedgerDay(t, db, usageTestTenant, "principal", principal, "2026-12-21", "USD", 50)
	// Other principals, tenants and scopes must not be included.
	seedLedgerDay(t, db, usageTestTenant, "principal", "api_external_user:10000:other", "2026-12-21", "", 1000)
	seedLedgerDay(t, db, 20000, "principal", principal, "2026-12-21", "", 1000)
	seedLedgerDay(t, db, usageTestTenant, "model", "m1", "2026-12-21", "", 1000)

	// Today (Beijing Dec 22) covers UTC [Dec 21 16:00, Dec 22 16:00).
	seedUsageEvent(t, db, "today-success", usageTestTenant, principal,
		time.Date(2026, 12, 21, 16, 10, 0, 0, time.UTC), "success", "reported", "", 10, 99)
	seedUsageEvent(t, db, "today-pending", usageTestTenant, principal,
		time.Date(2026, 12, 21, 17, 0, 0, 0, time.UTC), "pending", "unknown", "", 0, 3)
	seedUsageEvent(t, db, "today-transport", usageTestTenant, principal,
		time.Date(2026, 12, 21, 18, 0, 0, 0, time.UTC), "failed", "unknown", "transport", 0, 7)
	seedUsageEvent(t, db, "today-server", usageTestTenant, principal,
		time.Date(2026, 12, 21, 19, 0, 0, 0, time.UTC), "failed", "unknown", "server", 0, 9)
	seedUsageEvent(t, db, "today-blocked", usageTestTenant, principal,
		time.Date(2026, 12, 21, 20, 0, 0, 0, time.UTC), "blocked", "unknown", "budget", 0, 5)
	// Just before Beijing midnight: yesterday.
	seedUsageEvent(t, db, "yesterday", usageTestTenant, principal,
		time.Date(2026, 12, 21, 15, 59, 59, 0, time.UTC), "success", "reported", "", 40, 0)
	// Just after the next Beijing midnight: tomorrow.
	seedUsageEvent(t, db, "tomorrow", usageTestTenant, principal,
		time.Date(2026, 12, 22, 16, 5, 0, 0, time.UTC), "success", "reported", "", 20, 0)
	// Other principals and tenants are excluded from today as well.
	seedUsageEvent(t, db, "other-user", usageTestTenant, "api_external_user:10000:other",
		time.Date(2026, 12, 21, 17, 0, 0, 0, time.UTC), "success", "reported", "", 500, 0)
	seedUsageEvent(t, db, "other-tenant", 20000, principal,
		time.Date(2026, 12, 21, 17, 0, 0, 0, time.UTC), "success", "reported", "", 500, 0)

	view, err := svc.Usage(context.Background(), usageCaller(), "", "")
	require.NoError(t, err)
	assert.Equal(t, int64(20), view.TodayTokens, "10 success + 3 pending + 7 transport; server/blocked/out-of-day excluded")
	assert.Equal(t, int64(350), view.TotalTokens, "all ledger days/currencies for the caller's principal")
}

func TestUsageRangeUsesFullLedgerDaysAndBeijingBoundaryEvents(t *testing.T) {
	now := time.Date(2026, 12, 22, 21, 0, 0, 0, usageLocation)
	svc, db := newUsageTestService(t, now)
	principal := "api_external_user:10000:openid-1"

	// Full UTC day Dec 21 is inside the Beijing range Dec 21..Dec 22.
	seedLedgerDay(t, db, usageTestTenant, "principal", principal, "2026-12-21", "", 500)
	// Dec 20 and Dec 22 UTC days are only partly covered; they must come from events.
	seedLedgerDay(t, db, usageTestTenant, "principal", principal, "2026-12-20", "", 9999)
	seedLedgerDay(t, db, usageTestTenant, "principal", principal, "2026-12-22", "", 8888)

	// Head: Beijing Dec 21 00:00-08:00 = UTC Dec 20 16:00-24:00.
	seedUsageEvent(t, db, "head-in", usageTestTenant, principal,
		time.Date(2026, 12, 20, 16, 30, 0, 0, time.UTC), "success", "reported", "", 11, 0)
	seedUsageEvent(t, db, "head-before", usageTestTenant, principal,
		time.Date(2026, 12, 20, 15, 59, 59, 0, time.UTC), "success", "reported", "", 99, 0)
	// Boundary exactly at 00:00 UTC Dec 21 belongs to the full ledger day, not head.
	seedUsageEvent(t, db, "head-end", usageTestTenant, principal,
		time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC), "success", "reported", "", 77, 0)

	// Tail: Beijing Dec 22 08:00-24:00 = UTC Dec 22 00:00-16:00.
	seedUsageEvent(t, db, "tail-in", usageTestTenant, principal,
		time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC), "success", "reported", "", 13, 0)
	seedUsageEvent(t, db, "tail-before", usageTestTenant, principal,
		time.Date(2026, 12, 21, 23, 59, 0, 0, time.UTC), "success", "reported", "", 88, 0)
	// Boundary exactly at 16:00 UTC Dec 22 is Beijing Dec 23 00:00, outside the range.
	seedUsageEvent(t, db, "tail-end", usageTestTenant, principal,
		time.Date(2026, 12, 22, 16, 0, 0, 0, time.UTC), "success", "reported", "", 66, 0)

	view, err := svc.Usage(context.Background(), usageCaller(), "2026-12-21", "2026-12-22")
	require.NoError(t, err)
	assert.Equal(t, int64(524), view.TotalTokens, "500 full UTC day + 11 head + 13 tail")
}

func TestUsageSingleDayRangeEqualsToday(t *testing.T) {
	now := time.Date(2026, 12, 22, 21, 0, 0, 0, usageLocation)
	svc, db := newUsageTestService(t, now)
	principal := "api_external_user:10000:openid-1"

	seedUsageEvent(t, db, "in-early", usageTestTenant, principal,
		time.Date(2026, 12, 21, 17, 0, 0, 0, time.UTC), "success", "reported", "", 5, 0)
	seedUsageEvent(t, db, "in-now", usageTestTenant, principal,
		time.Date(2026, 12, 22, 13, 0, 0, 0, time.UTC), "success", "reported", "", 6, 0)
	seedUsageEvent(t, db, "out", usageTestTenant, principal,
		time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC), "success", "reported", "", 20, 0)

	view, err := svc.Usage(context.Background(), usageCaller(), "2026-12-22", "2026-12-22")
	require.NoError(t, err)
	assert.Equal(t, int64(11), view.TodayTokens)
	assert.Equal(t, int64(11), view.TotalTokens)
}

func TestUsageEmptyReportsZero(t *testing.T) {
	svc, _ := newUsageTestService(t, time.Date(2026, 12, 22, 12, 0, 0, 0, usageLocation))

	view, err := svc.Usage(context.Background(), usageCaller(), "", "")
	require.NoError(t, err)
	require.NotNil(t, view)
	assert.Zero(t, view.TodayTokens)
	assert.Zero(t, view.TotalTokens)

	view, err = svc.Usage(context.Background(), usageCaller(), "2026-01-01", "2026-01-02")
	require.NoError(t, err)
	assert.Zero(t, view.TodayTokens)
	assert.Zero(t, view.TotalTokens)
}

func TestUsageRejectsInvalidRange(t *testing.T) {
	svc, _ := newUsageTestService(t, time.Date(2026, 12, 22, 12, 0, 0, 0, usageLocation))

	cases := []struct {
		name       string
		start, end string
	}{
		{"start only", "2026-12-21", ""},
		{"end only", "", "2026-12-22"},
		{"malformed start", "2026-2-3", "2026-12-22"},
		{"malformed end", "2026-12-21", "12/22/2026"},
		{"impossible date", "2026-02-30", "2026-03-01"},
		{"reversed", "2026-12-23", "2026-12-22"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			view, err := svc.Usage(context.Background(), usageCaller(), tc.start, tc.end)
			require.Error(t, err)
			assert.Nil(t, view)
			assert.Equal(t, 400, errStatusCode(t, err))
		})
	}
}

func seedBillTables(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Exec(`CREATE TABLE sessions (
		id text primary key, tenant_id integer, user_id text, deleted_at datetime
	)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE messages (
		id text primary key, session_id text, role text, content text DEFAULT '',
		created_at datetime, deleted_at datetime
	)`).Error)
}

func seedBillQuestion(
	t *testing.T, db *gorm.DB, id, sessionID, role string, at time.Time,
) {
	t.Helper()
	require.NoError(t, db.Exec(
		`INSERT INTO messages (id, session_id, role, created_at) VALUES (?, ?, ?, ?)`,
		id, sessionID, role, at,
	).Error)
}

func TestUsageBillGroupsEventsByQuestionTurn(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, usageLocation)
	svc, db := newUsageTestService(t, now)
	seedBillTables(t, db)
	principal := "api_external_user:10000:openid-1"

	require.NoError(t, db.Exec(
		`INSERT INTO sessions (id, tenant_id, user_id) VALUES ('s1', 10000, ?)`, principal,
	).Error)
	// q1 at 09:35:24 CST, q2 at 09:40:00 CST (both on Dec 25).
	q1 := time.Date(2026, 12, 25, 9, 35, 24, 0, usageLocation)
	q2 := time.Date(2026, 12, 25, 9, 40, 0, 0, usageLocation)
	seedBillQuestion(t, db, "m1", "s1", "user", q1)
	seedBillQuestion(t, db, "m2", "s1", "user", q2)
	seedBillQuestion(t, db, "m3", "s1", "assistant", q1.Add(time.Second*10))

	seed := func(id string, at time.Time, status, quality, reason string, total, reserved int64, session string) {
		seedUsageEvent(t, db, id, usageTestTenant, principal, at, status, quality, reason, total, reserved)
		require.NoError(t, db.Exec(
			`UPDATE model_usage_events SET session_id = ? WHERE id = ?`, session, id,
		).Error)
	}
	// Before the first question: cannot belong to any turn.
	seed("before-first", q1.Add(-time.Minute), "success", "reported", "", 50, 0, "s1")
	// Round 1: main answer + auxiliary calls + failed hold counted at reserved.
	seed("r1-entity", q1.Add(100*time.Millisecond), "success", "reported", "", 249, 0, "s1")
	seed("r1-main", q1.Add(2*time.Second), "success", "reported", "", 19583, 0, "s1")
	seed("r1-failed", q1.Add(3*time.Second), "failed", "unknown", "transport", 0, 40, "s1")
	// Round 2.
	seed("r2-main", q2.Add(time.Second), "success", "reported", "", 100, 0, "s1")
	// No session.
	seed("no-session", q2.Add(2*time.Second), "success", "reported", "", 7, 0, "")

	view, err := svc.UsageBill(context.Background(), usageCaller(), "2026-12-25")
	require.NoError(t, err)
	require.NotNil(t, view)
	assert.Equal(t, "2026-12-25", view.Date)
	assert.Equal(t, int64(20029), view.TotalTokens)
	assert.Equal(t, int64(57), view.OtherTokens)
	require.Len(t, view.Rounds, 2)
	assert.Equal(t, UsageRoundView{Time: "09:40", Tokens: 100}, view.Rounds[0])
	assert.Equal(t, UsageRoundView{Time: "09:35", Tokens: 19872}, view.Rounds[1])
	var roundSum int64
	for _, r := range view.Rounds {
		roundSum += r.Tokens
	}
	assert.Equal(t, view.TotalTokens, roundSum+view.OtherTokens)

	// Same date defaulted to today and matches the usage card / range API.
	today, err := svc.UsageBill(context.Background(), usageCaller(), "")
	require.NoError(t, err)
	assert.Equal(t, view.TotalTokens, today.TotalTokens)
	usage, err := svc.Usage(context.Background(), usageCaller(), "2026-12-25", "2026-12-25")
	require.NoError(t, err)
	assert.Equal(t, usage.TodayTokens, today.TotalTokens)
}

func TestUsageBillRejectsInvalidDate(t *testing.T) {
	svc, db := newUsageTestService(t, time.Date(2026, 12, 25, 10, 0, 0, 0, usageLocation))
	seedBillTables(t, db)

	view, err := svc.UsageBill(context.Background(), usageCaller(), "2026/12/25")
	require.Error(t, err)
	assert.Nil(t, view)
	assert.Equal(t, 400, errStatusCode(t, err))
}

func TestUsageBillEmptyDay(t *testing.T) {
	svc, db := newUsageTestService(t, time.Date(2026, 12, 25, 10, 0, 0, 0, usageLocation))
	seedBillTables(t, db)

	view, err := svc.UsageBill(context.Background(), usageCaller(), "2026-12-25")
	require.NoError(t, err)
	require.NotNil(t, view)
	assert.Zero(t, view.TotalTokens)
	assert.Zero(t, view.OtherTokens)
	assert.Empty(t, view.Rounds)
}

func TestUsageBillDaysGroupsByBeijingDayNewestFirst(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, usageLocation)
	svc, db := newUsageTestService(t, now)
	principal := "api_external_user:10000:openid-1"

	// Dec 25 Beijing 00:05 lives on UTC Dec 24 but belongs to Beijing Dec 25.
	seedUsageEvent(t, db, "d25-early", usageTestTenant, principal,
		time.Date(2026, 12, 24, 16, 5, 0, 0, time.UTC), "success", "reported", "", 10, 0)
	seedUsageEvent(t, db, "d25-pending", usageTestTenant, principal,
		time.Date(2026, 12, 25, 3, 0, 0, 0, time.UTC), "pending", "unknown", "", 0, 5)
	// Dec 23 Beijing 23:55 is UTC Dec 23, reported under Beijing Dec 23.
	seedUsageEvent(t, db, "d23-late", usageTestTenant, principal,
		time.Date(2026, 12, 23, 15, 55, 0, 0, time.UTC), "success", "reported", "", 7, 0)
	// A blocked-only day has a zero total and must not appear in the bill list.
	seedUsageEvent(t, db, "d24-blocked", usageTestTenant, principal,
		time.Date(2026, 12, 24, 2, 0, 0, 0, time.UTC), "blocked", "unknown", "budget", 0, 0)
	// Dec 26 Beijing 09:00.
	seedUsageEvent(t, db, "d26", usageTestTenant, principal,
		time.Date(2026, 12, 26, 1, 0, 0, 0, time.UTC), "success", "reported", "", 100, 0)
	// Other principals and tenants must be excluded.
	seedUsageEvent(t, db, "other-principal", usageTestTenant, "api_external_user:10000:other",
		time.Date(2026, 12, 25, 2, 0, 0, 0, time.UTC), "success", "reported", "", 999, 0)
	seedUsageEvent(t, db, "other-tenant", 20000, principal,
		time.Date(2026, 12, 25, 2, 0, 0, 0, time.UTC), "success", "reported", "", 999, 0)

	view, err := svc.UsageBillDays(context.Background(), usageCaller())
	require.NoError(t, err)
	require.NotNil(t, view)
	assert.Equal(t, "2026-12-25", view.Today)
	assert.Equal(t, []UsageBillDayView{
		{Date: "2026-12-26", TotalTokens: 100},
		{Date: "2026-12-25", TotalTokens: 15},
		{Date: "2026-12-23", TotalTokens: 7},
	}, view.Days)

	bill, err := svc.UsageBill(context.Background(), usageCaller(), "2026-12-25")
	require.NoError(t, err)
	assert.Equal(t, bill.TotalTokens, view.Days[1].TotalTokens)
}

func TestUsageBillDaysEmpty(t *testing.T) {
	svc, _ := newUsageTestService(t, time.Date(2026, 12, 25, 10, 0, 0, 0, usageLocation))
	view, err := svc.UsageBillDays(context.Background(), usageCaller())
	require.NoError(t, err)
	require.NotNil(t, view)
	assert.Equal(t, "2026-12-25", view.Today)
	assert.NotNil(t, view.Days)
	assert.Empty(t, view.Days)
}
