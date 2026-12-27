package wemini

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

const usageDayLayout = "2006-01-02"

// usageLocation fixes the mini-program usage day boundary to Beijing time
// regardless of the process TZ setting.
var usageLocation = time.FixedZone("UTC+8", 8*60*60)

// usageEventTokensCase is the per-row settled token amount of one event. It
// matches the model governance ledger: pending calls hold their reservation,
// unknown failed calls keep the hold, and everything else uses total_tokens.
const usageEventTokensCase = `(CASE
	WHEN status = 'blocked' THEN 0
	WHEN status = 'pending' THEN reserved_tokens
	WHEN status IN ('failed', 'cancelled') THEN
		CASE WHEN quality = 'unknown' AND reason NOT IN ('rate_limit', 'http', 'server')
			THEN reserved_tokens ELSE total_tokens END
	ELSE total_tokens
END)`

// usageEventTokensExpr sums the settled tokens of a set of events.
const usageEventTokensExpr = `COALESCE(SUM(` + usageEventTokensCase + `), 0)`

// Usage returns the caller's token usage summary. start and end are optional
// inclusive Beijing calendar dates (YYYY-MM-DD); both empty means all-time
// cumulative usage. today_tokens always covers the current Beijing day from
// 00:00:00 to 23:59:59, independent of the requested range.
func (s *ProfileService) Usage(
	ctx context.Context, caller Caller, startRaw, endRaw string,
) (*UsageView, error) {
	if s.db == nil {
		return nil, apperrors.NewInternalServerError("usage storage is not configured")
	}

	now := s.now().In(usageLocation)
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, usageLocation)
	todayEnd := todayStart.AddDate(0, 0, 1)
	today, err := s.eventsTokens(ctx, caller, todayStart.UnixMilli(), todayEnd.UnixMilli())
	if err != nil {
		return nil, err
	}

	startRaw = strings.TrimSpace(startRaw)
	endRaw = strings.TrimSpace(endRaw)
	var total int64
	switch {
	case startRaw == "" && endRaw == "":
		total, err = s.ledgerTokens(ctx, caller, "", "")
	case startRaw == "" || endRaw == "":
		return nil, apperrors.NewBadRequestError("start and end must be provided together")
	default:
		start, parseErr := parseUsageDate(startRaw)
		if parseErr != nil {
			return nil, apperrors.NewBadRequestError("invalid start date, expected YYYY-MM-DD")
		}
		end, parseErr := parseUsageDate(endRaw)
		if parseErr != nil {
			return nil, apperrors.NewBadRequestError("invalid end date, expected YYYY-MM-DD")
		}
		if start.After(end) {
			return nil, apperrors.NewBadRequestError("start date must not be after end date")
		}
		total, err = s.rangeTokens(ctx, caller, start, end)
	}
	if err != nil {
		return nil, apperrors.NewInternalServerError("failed to load token usage")
	}
	return &UsageView{TodayTokens: today, TotalTokens: total}, nil
}

func parseUsageDate(raw string) (time.Time, error) {
	d, err := time.ParseInLocation(usageDayLayout, raw, usageLocation)
	if err != nil || d.Format(usageDayLayout) != raw {
		return time.Time{}, errInvalidUsageDate
	}
	return d, nil
}

var errInvalidUsageDate = apperrors.NewBadRequestError("invalid usage date")

// rangeTokens sums one inclusive Beijing date range. Ledger rows are grouped
// by UTC day, so a Beijing range is assembled from three parts: the head
// 00:00-08:00 window on the first UTC day, full UTC days covered by the ledger,
// and the tail 08:00-24:00 window on the last UTC day.
func (s *ProfileService) rangeTokens(
	ctx context.Context, caller Caller, start, end time.Time,
) (int64, error) {
	if start.Equal(end) {
		return s.eventsTokens(ctx, caller, start.UnixMilli(), start.AddDate(0, 0, 1).UnixMilli())
	}

	fullStart := start.Format(usageDayLayout)
	fullEnd := end.AddDate(0, 0, -1).Format(usageDayLayout)
	total, err := s.ledgerTokens(ctx, caller, fullStart, fullEnd)
	if err != nil {
		return 0, err
	}

	// Head: the first Beijing day's 00:00-08:00 lives in the previous UTC day.
	headEnd := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
	head, err := s.eventsTokens(ctx, caller, start.UnixMilli(), headEnd.UnixMilli())
	if err != nil {
		return 0, err
	}

	// Tail: the last Beijing day's 08:00-24:00 shares its UTC date with the
	// following Beijing midnight.
	tailStart := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.UTC)
	tail, err := s.eventsTokens(ctx, caller, tailStart.UnixMilli(), end.AddDate(0, 0, 1).UnixMilli())
	if err != nil {
		return 0, err
	}
	return total + head + tail, nil
}

// ledgerTokens sums the incrementally maintained per-principal day ledger.
// Empty day bounds select the caller's whole history.
func (s *ProfileService) ledgerTokens(
	ctx context.Context, caller Caller, dayFrom, dayTo string,
) (int64, error) {
	q := s.db.WithContext(ctx).Table("model_usage_days").
		Where("tenant_id = ? AND scope = ? AND target = ?",
			caller.TenantID, "principal", usagePrincipalTarget(caller))
	if dayFrom != "" {
		q = q.Where("day BETWEEN ? AND ?", dayFrom, dayTo)
	}
	var total int64
	if err := q.Select("COALESCE(SUM(tokens), 0)").Row().Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

// eventsTokens sums settled token usage for events whose start time falls in
// the half-open millisecond interval [fromMS, toMS).
func (s *ProfileService) eventsTokens(
	ctx context.Context, caller Caller, fromMS, toMS int64,
) (int64, error) {
	if fromMS >= toMS {
		return 0, nil
	}
	q := s.db.WithContext(ctx).Table("model_usage_events").
		Where("tenant_id = ? AND principal = ? AND started_ms >= ? AND started_ms < ?",
			caller.TenantID, usagePrincipalTarget(caller), fromMS, toMS)
	var total int64
	if err := q.Select(usageEventTokensExpr).Row().Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

func usagePrincipalTarget(c Caller) string {
	return types.PrincipalAPIExternalUser + ":" + strconv.FormatUint(c.TenantID, 10) + ":" + c.ExternalID
}

// UsageRoundView is one question-and-answer round on the daily bill: the
// Beijing wall time of the user's question and every token the round consumed
// (main answer plus rerank, embedding, entity extraction and failed holds).
type UsageRoundView struct {
	Time   string `json:"time"`
	Tokens int64  `json:"tokens"`
}

// UsageBillView is the caller's token bill for one Beijing calendar day. It
// always satisfies TotalTokens == OtherTokens + sum(Rounds[].Tokens).
// OtherTokens only covers events that cannot be attached to a user question
// (for example a call without a session); it is 0 for conversation-only users.
type UsageBillView struct {
	Date        string           `json:"date"`
	TotalTokens int64            `json:"total_tokens"`
	Rounds      []UsageRoundView `json:"rounds"`
	OtherTokens int64            `json:"other_tokens"`
}

// UsageBillDayView is one Beijing calendar day that has settled token usage.
type UsageBillDayView struct {
	Date        string `json:"date"`
	TotalTokens int64  `json:"total_tokens"`
}

// UsageBillDaysView lists every day with usage (newest first) and the caller's
// current Beijing day, so clients can label "today" without trusting device
// clocks.
type UsageBillDaysView struct {
	Today string             `json:"today"`
	Days  []UsageBillDayView `json:"days"`
}

const (
	usageDayMillis           = int64(24 * time.Hour / time.Millisecond)
	usageBeijingOffsetMillis = int64(8 * time.Hour / time.Millisecond)
)

// UsageBillDays returns every Beijing calendar day with settled usage for the
// caller, newest first. Day totals use the same settled-token expression as
// UsageBill, so a day's list total always equals the detail total, including
// events that cross the UTC day boundary. Zero-token days (for example blocked
// calls only) are omitted.
func (s *ProfileService) UsageBillDays(
	ctx context.Context, caller Caller,
) (*UsageBillDaysView, error) {
	if s.db == nil {
		return nil, apperrors.NewInternalServerError("usage storage is not configured")
	}
	// Shift UTC milliseconds into Beijing wall time before bucketing by day.
	bucket := "((started_ms + " + strconv.FormatInt(usageBeijingOffsetMillis, 10) + ") / " +
		strconv.FormatInt(usageDayMillis, 10) + ")"
	type dayRow struct {
		DayIndex int64 `gorm:"column:day_index"`
		Tokens   int64 `gorm:"column:tokens"`
	}
	var rows []dayRow
	err := s.db.WithContext(ctx).Table("model_usage_events").
		Select(bucket+" AS day_index, "+usageEventTokensExpr+" AS tokens").
		Where("tenant_id = ? AND principal = ?", caller.TenantID, usagePrincipalTarget(caller)).
		Group(bucket).
		Order("day_index DESC").
		Scan(&rows).Error
	if err != nil {
		return nil, apperrors.NewInternalServerError("failed to load token usage bill days")
	}
	days := make([]UsageBillDayView, 0, len(rows))
	for _, row := range rows {
		if row.Tokens <= 0 {
			continue
		}
		days = append(days, UsageBillDayView{
			Date:        time.Unix(row.DayIndex*86400, 0).UTC().Format(usageDayLayout),
			TotalTokens: row.Tokens,
		})
	}
	now := s.now().In(usageLocation)
	return &UsageBillDaysView{
		Today: now.Format(usageDayLayout),
		Days:  days,
	}, nil
}

type usageBillEvent struct {
	SessionID string `gorm:"column:session_id"`
	StartedMs int64  `gorm:"column:started_ms"`
	Tokens    int64  `gorm:"column:tokens"`
}

type usageBillMessage struct {
	ID        string    `gorm:"column:id"`
	SessionID string    `gorm:"column:session_id"`
	CreatedAt time.Time `gorm:"column:created_at"`
}

// UsageBill builds the daily bill for one Beijing calendar day (default today).
// Every settled usage event of the caller on that day is attached to the
// latest user question of the same session that was created at or before the
// event started; events with no such question go to OtherTokens. The total is
// the sum of the same event expression the usage card uses, so the bill footer
// always equals today_tokens.
func (s *ProfileService) UsageBill(
	ctx context.Context, caller Caller, dateRaw string,
) (*UsageBillView, error) {
	if s.db == nil {
		return nil, apperrors.NewInternalServerError("usage storage is not configured")
	}

	dateRaw = strings.TrimSpace(dateRaw)
	var dayStart time.Time
	if dateRaw == "" {
		now := s.now().In(usageLocation)
		dayStart = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, usageLocation)
	} else {
		parsed, err := parseUsageDate(dateRaw)
		if err != nil {
			return nil, apperrors.NewBadRequestError("invalid date, expected YYYY-MM-DD")
		}
		dayStart = parsed
	}
	dayEnd := dayStart.AddDate(0, 0, 1)
	fromMS, toMS := dayStart.UnixMilli(), dayEnd.UnixMilli()
	principal := usagePrincipalTarget(caller)

	var events []usageBillEvent
	if err := s.db.WithContext(ctx).Table("model_usage_events").
		Select("session_id, started_ms, ("+usageEventTokensCase+") AS tokens").
		Where("tenant_id = ? AND principal = ? AND started_ms >= ? AND started_ms < ?",
			caller.TenantID, principal, fromMS, toMS).
		Order("started_ms ASC").
		Scan(&events).Error; err != nil {
		return nil, apperrors.NewInternalServerError("failed to load token usage bill")
	}

	// Load the caller's user questions up to the end of the day so an event
	// shortly after midnight can still attach to the question before it.
	var questions []usageBillMessage
	if err := s.db.WithContext(ctx).
		Table("messages AS m").
		Select("m.id, m.session_id, m.created_at").
		Joins("JOIN sessions AS s ON s.id = m.session_id").
		Where("s.tenant_id = ? AND s.user_id = ? AND m.role = ? AND m.deleted_at IS NULL AND m.created_at < ?",
			caller.TenantID, principal, "user", dayEnd).
		Order("m.created_at ASC, m.id ASC").
		Scan(&questions).Error; err != nil {
		return nil, apperrors.NewInternalServerError("failed to load token usage bill")
	}
	bySession := make(map[string][]usageBillMessage)
	for _, q := range questions {
		bySession[q.SessionID] = append(bySession[q.SessionID], q)
	}

	type roundAcc struct {
		at     time.Time
		tokens int64
	}
	acc := make(map[string]*roundAcc)
	order := make([]string, 0)
	var total, other int64
	for _, ev := range events {
		total += ev.Tokens
		list := bySession[ev.SessionID]
		idx := sort.Search(len(list), func(i int) bool {
			return list[i].CreatedAt.UnixMilli() > ev.StartedMs
		}) - 1
		if ev.SessionID == "" || idx < 0 {
			other += ev.Tokens
			continue
		}
		q := list[idx]
		item, ok := acc[q.ID]
		if !ok {
			item = &roundAcc{at: q.CreatedAt}
			acc[q.ID] = item
			order = append(order, q.ID)
		}
		item.tokens += ev.Tokens
	}

	sort.SliceStable(order, func(i, j int) bool {
		ai, aj := acc[order[i]].at, acc[order[j]].at
		if ai.Equal(aj) {
			return order[i] > order[j]
		}
		return ai.After(aj)
	})
	rounds := make([]UsageRoundView, 0, len(order))
	for _, id := range order {
		item := acc[id]
		rounds = append(rounds, UsageRoundView{
			Time:   item.at.In(usageLocation).Format("15:04"),
			Tokens: item.tokens,
		})
	}
	return &UsageBillView{
		Date:        dayStart.Format(usageDayLayout),
		TotalTokens: total,
		Rounds:      rounds,
		OtherTokens: other,
	}, nil
}
