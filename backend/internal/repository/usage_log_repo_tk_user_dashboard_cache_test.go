package repository

import (
	"context"
	"database/sql"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGetUserDashboardStats_CachesHistoricalPrefixAndMergesLiveTodayDelta(t *testing.T) {
	require.NoError(t, timezone.Init("UTC"))

	db, mock := newSQLMock(t)
	repo := &usageLogRepository{sql: db}
	userID := int64(16)
	today := timezone.Today()

	// Call 1: cold cache -> queries api_keys (2), historical prefix (2), today delta (3).
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM api_keys WHERE user_id = \\$1 AND deleted_at IS NULL").
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(int64(4)))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM api_keys WHERE user_id = \\$1 AND status = \\$2 AND deleted_at IS NULL").
		WithArgs(userID, service.StatusActive).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(int64(3)))

	mock.ExpectQuery("hist_requests").
		WithArgs(userID, today).
		WillReturnRows(sqlmock.NewRows([]string{
			"hist_requests", "hist_input_tokens", "hist_output_tokens",
			"hist_cache_creation_tokens", "hist_cache_read_tokens", "hist_cost",
			"hist_actual_cost", "hist_duration_sum_ms", "hist_duration_count",
		}).AddRow(int64(5_000_000), int64(100_000), int64(200_000), int64(10_000), int64(40_000), 1200.0, 960.0, int64(500_000_000), int64(5_000_000)))

	mock.ExpectQuery("FROM usage_logs ul LEFT JOIN groups g ON g.id = ul.group_id").
		WithArgs(userID, today).
		WillReturnRows(sqlmock.NewRows([]string{"platform", "requests", "tokens", "actual_cost"}).
			AddRow("openai", int64(3_000_000), int64(200_000), 600.0).
			AddRow("gemini", int64(2_000_000), int64(150_000), 360.0))

	mock.ExpectQuery("today_requests").
		WithArgs(userID, today).
		WillReturnRows(sqlmock.NewRows([]string{
			"today_requests", "today_input_tokens", "today_output_tokens",
			"today_cache_creation_tokens", "today_cache_read_tokens", "today_cost",
			"today_actual_cost", "today_duration_sum_ms", "today_duration_count", "avg_gateway_latency_ms",
		}).AddRow(int64(100), int64(1000), int64(2000), int64(100), int64(400), 12.0, 9.5, int64(20_000), int64(100), 18.5))

	mock.ExpectQuery("request_count").
		WithArgs(sqlmock.AnyArg(), userID).
		WillReturnRows(sqlmock.NewRows([]string{"request_count", "token_count"}).AddRow(int64(60), int64(12_000)))

	mock.ExpectQuery("FROM usage_logs ul LEFT JOIN groups g ON g.id = ul.group_id").
		WithArgs(userID, today).
		WillReturnRows(sqlmock.NewRows([]string{"platform", "requests", "tokens", "actual_cost"}).
			AddRow("antigravity", int64(80), int64(2800), 8.0).
			AddRow("openai", int64(20), int64(700), 1.5))

	first, err := repo.GetUserDashboardStats(context.Background(), userID)
	require.NoError(t, err)
	require.Equal(t, int64(4), first.TotalAPIKeys)
	require.Equal(t, int64(3), first.ActiveAPIKeys)
	require.Equal(t, int64(5_000_100), first.TotalRequests)
	require.Equal(t, int64(100), first.TodayRequests)
	require.Equal(t, int64(353_500), first.TotalTokens)
	require.Equal(t, int64(3_500), first.TodayTokens)
	require.InDelta(t, 1212.0, first.TotalCost, 1e-9)
	require.InDelta(t, 969.5, first.TotalActualCost, 1e-9)
	require.InDelta(t, 9.5, first.TodayActualCost, 1e-9)
	require.InDelta(t, float64(500_020_000)/float64(5_000_100), first.AverageDurationMs, 1e-9)
	require.InDelta(t, 18.5, first.AverageGatewayLatencyMs, 1e-9)
	require.Len(t, first.ByPlatform, 2)
	require.Equal(t, "openai", first.ByPlatform[0].Platform)
	require.InDelta(t, 601.5, first.ByPlatform[0].TotalActualCost, 1e-9)
	require.InDelta(t, 1.5, first.ByPlatform[0].TodayActualCost, 1e-9)
	require.Equal(t, "google", first.ByPlatform[1].Platform) // gemini + antigravity normalized to google
	require.InDelta(t, 368.0, first.ByPlatform[1].TotalActualCost, 1e-9)
	require.InDelta(t, 8.0, first.ByPlatform[1].TodayActualCost, 1e-9)

	// Call 2: warm cache -> MUST NOT issue hist_requests or historical platform queries;
	// only api_keys (2) + live today delta (3) run.
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM api_keys WHERE user_id = \\$1 AND deleted_at IS NULL").
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(int64(4)))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM api_keys WHERE user_id = \\$1 AND status = \\$2 AND deleted_at IS NULL").
		WithArgs(userID, service.StatusActive).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(int64(3)))

	mock.ExpectQuery("today_requests").
		WithArgs(userID, today).
		WillReturnRows(sqlmock.NewRows([]string{
			"today_requests", "today_input_tokens", "today_output_tokens",
			"today_cache_creation_tokens", "today_cache_read_tokens", "today_cost",
			"today_actual_cost", "today_duration_sum_ms", "today_duration_count", "avg_gateway_latency_ms",
		}).AddRow(int64(150), int64(1500), int64(3000), int64(100), int64(400), 18.0, 14.5, int64(30_000), int64(150), 16.0))

	mock.ExpectQuery("request_count").
		WithArgs(sqlmock.AnyArg(), userID).
		WillReturnRows(sqlmock.NewRows([]string{"request_count", "token_count"}).AddRow(int64(90), int64(18_000)))

	mock.ExpectQuery("FROM usage_logs ul LEFT JOIN groups g ON g.id = ul.group_id").
		WithArgs(userID, today).
		WillReturnRows(sqlmock.NewRows([]string{"platform", "requests", "tokens", "actual_cost"}).
			AddRow("openai", int64(70), int64(2200), 6.5).
			AddRow("antigravity", int64(80), int64(2800), 8.0))

	second, err := repo.GetUserDashboardStats(context.Background(), userID)
	require.NoError(t, err)
	require.Equal(t, int64(5_000_150), second.TotalRequests)
	require.Equal(t, int64(150), second.TodayRequests)
	require.InDelta(t, 974.5, second.TotalActualCost, 1e-9)
	require.InDelta(t, 14.5, second.TodayActualCost, 1e-9)
	require.NoError(t, mock.ExpectationsWereMet())
}

type slowHistStubExecutor struct {
	base      sqlExecutor
	histCalls atomic.Int32
	unblock   chan struct{}
	started   chan struct{}
}

func (s *slowHistStubExecutor) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return s.base.ExecContext(ctx, query, args...)
}

func (s *slowHistStubExecutor) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if strings.Contains(query, "hist_requests") && strings.Contains(query, "FROM usage_logs\n") {
		if s.histCalls.Add(1) == 1 {
			close(s.started)
			select {
			case <-s.unblock:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
	}
	return s.base.QueryContext(ctx, query, args...)
}

func TestGetUserDashboardStats_DetachedSingleflightFinishesAfterFirstCallerDisconnects(t *testing.T) {
	require.NoError(t, timezone.Init("UTC"))

	db, mock := newSQLMock(t)
	stub := &slowHistStubExecutor{
		base:    db,
		unblock: make(chan struct{}),
		started: make(chan struct{}),
	}
	repo := &usageLogRepository{sql: stub}
	userID := int64(16)
	today := timezone.Today()

	// Caller 1 queries api_keys, then triggers the detached historical prefix query and disconnects.
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM api_keys WHERE user_id = \\$1 AND deleted_at IS NULL").
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(int64(1)))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM api_keys WHERE user_id = \\$1 AND status = \\$2 AND deleted_at IS NULL").
		WithArgs(userID, service.StatusActive).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(int64(1)))

	// Detached singleflight query executes ONCE even though Caller 1 cancels early.
	mock.ExpectQuery("hist_requests").
		WithArgs(userID, today).
		WillReturnRows(sqlmock.NewRows([]string{
			"hist_requests", "hist_input_tokens", "hist_output_tokens",
			"hist_cache_creation_tokens", "hist_cache_read_tokens", "hist_cost",
			"hist_actual_cost", "hist_duration_sum_ms", "hist_duration_count",
		}).AddRow(int64(2_000_000), int64(50_000), int64(80_000), int64(0), int64(0), 500.0, 400.0, int64(200_000_000), int64(2_000_000)))
	mock.ExpectQuery("FROM usage_logs ul LEFT JOIN groups g ON g.id = ul.group_id").
		WithArgs(userID, today).
		WillReturnRows(sqlmock.NewRows([]string{"platform", "requests", "tokens", "actual_cost"}))

	ctx1, cancel1 := context.WithCancel(context.Background())
	errCh1 := make(chan error, 1)
	go func() {
		_, err := repo.GetUserDashboardStats(ctx1, userID)
		errCh1 <- err
	}()

	<-stub.started
	// Simulate 30s browser/proxy timeout disconnecting Caller 1 while Postgres is scanning.
	cancel1()
	require.ErrorIs(t, <-errCh1, context.Canceled)

	// Allow detached background historical scan to complete and populate the cache.
	// Wait briefly after unblocking so no concurrent sqlmock expectations overlap.
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM api_keys WHERE user_id = \\$1 AND deleted_at IS NULL").
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(int64(1)))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM api_keys WHERE user_id = \\$1 AND status = \\$2 AND deleted_at IS NULL").
		WithArgs(userID, service.StatusActive).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(int64(1)))
	mock.ExpectQuery("today_requests").
		WithArgs(userID, today).
		WillReturnRows(sqlmock.NewRows([]string{
			"today_requests", "today_input_tokens", "today_output_tokens",
			"today_cache_creation_tokens", "today_cache_read_tokens", "today_cost",
			"today_actual_cost", "today_duration_sum_ms", "today_duration_count", "avg_gateway_latency_ms",
		}).AddRow(int64(5), int64(100), int64(200), int64(0), int64(0), 1.0, 0.8, int64(500), int64(5), 25.0))
	mock.ExpectQuery("request_count").
		WithArgs(sqlmock.AnyArg(), userID).
		WillReturnRows(sqlmock.NewRows([]string{"request_count", "token_count"}).AddRow(int64(5), int64(300)))
	mock.ExpectQuery("FROM usage_logs ul LEFT JOIN groups g ON g.id = ul.group_id").
		WithArgs(userID, today).
		WillReturnRows(sqlmock.NewRows([]string{"platform", "requests", "tokens", "actual_cost"}))

	close(stub.unblock)
	require.Eventually(t, func() bool {
		repo.userDashHistMu.Lock()
		defer repo.userDashHistMu.Unlock()
		return len(repo.userDashHistCache) == 1 && len(repo.userDashHistInflight) == 0
	}, 2*time.Second, 5*time.Millisecond)

	// Caller 2 hits the warm historical cache immediately without re-scanning < today!
	stats2, err := repo.GetUserDashboardStats(context.Background(), userID)
	require.NoError(t, err)
	require.Equal(t, int32(1), stub.histCalls.Load())
	require.Equal(t, int64(2_000_005), stats2.TotalRequests)
	require.InDelta(t, 400.8, stats2.TotalActualCost, 1e-9)
	require.NoError(t, mock.ExpectationsWereMet())
}
