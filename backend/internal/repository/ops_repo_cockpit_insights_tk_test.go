//go:build unit

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestOpsRepositoryGetCockpitFallbackFunnel_PreAggregatesByAccountWhenUnfiltered(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := &opsRepository{db: db}

	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)

	mock.ExpectQuery(`(?s)WITH per_acc AS .*GROUP BY ul\.account_id.*LEFT JOIN accounts acc ON acc\.id = p\.account_id`).
		WithArgs(start, end).
		WillReturnRows(sqlmock.NewRows([]string{"tier", "req_count", "actual_cost", "total_cost"}).
			AddRow("tier1_free_oauth", int64(800), 10.5, 40.0).
			AddRow("tier3_paid_fallback", int64(200), 5.25, 15.0))

	funnel, err := repo.GetCockpitFallbackFunnel(context.Background(), &service.OpsDashboardFilter{
		StartTime: start,
		EndTime:   end,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1000), funnel.TotalRequests)
	require.InDelta(t, 20.0, funnel.PaidFallbackSharePct, 0.001)
	require.InDelta(t, 5.25, funnel.PaidFallbackCost, 0.001)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestOpsRepositoryGetCockpitFallbackFunnel_PlatformFilterReusesJoinedAccount(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := &opsRepository{db: db}

	start := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)

	mock.ExpectQuery(`(?s)WHEN COALESCE\(a\.priority, 50\) >= 50.*LEFT JOIN groups g ON g\.id = ul\.group_id LEFT JOIN accounts a ON a\.id = ul\.account_id`).
		WithArgs(start, end, "openai").
		WillReturnRows(sqlmock.NewRows([]string{"tier", "req_count", "actual_cost", "total_cost"}).
			AddRow("tier1_free_oauth", int64(50), 1.0, 2.0))

	funnel, err := repo.GetCockpitFallbackFunnel(context.Background(), &service.OpsDashboardFilter{
		StartTime: start,
		EndTime:   end,
		Platform:  "openai",
	})
	require.NoError(t, err)
	require.Equal(t, int64(50), funnel.TotalRequests)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestOpsRepositoryGetCockpitTopErrorUsers_UsesLateralInsteadOfArrayAgg(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := &opsRepository{db: db}

	start := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	lastErr := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

	mock.ExpectQuery(`(?s)WITH user_agg AS .*GROUP BY user_id.*LIMIT \$3.*LEFT JOIN LATERAL .*WHERE e\.user_id = ua\.user_id.*ORDER BY e\.created_at DESC\s+LIMIT 1`).
		WithArgs(start, end, 10).
		WillReturnRows(sqlmock.NewRows([]string{
			"user_id", "user_email", "username",
			"platform_err_count", "client_err_count", "total_err_count",
			"top_model", "latest_status_code", "last_error_at",
		}).AddRow(int64(31), "c-yaodi@tk.com", "yaodi", int64(59490), int64(1108521), int64(1168011), "gpt-6-luna", 429, lastErr))

	items, err := repo.GetCockpitTopErrorUsers(context.Background(), &service.OpsDashboardFilter{
		StartTime: start,
		EndTime:   end,
	}, 10)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, int64(31), items[0].UserID)
	require.Equal(t, "gpt-6-luna", items[0].TopModel)
	require.Equal(t, 429, items[0].LatestStatusCode)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestOpsRepositoryGetCockpitModelHealth_LongWindowUsesHybridRollup(t *testing.T) {
	db, mock := newSQLMock(t)
	mock.MatchExpectationsInOrder(false)
	repo := &opsRepository{db: db}

	today := timezone.Today()
	start := today.AddDate(0, 0, -7).Add(6 * time.Hour)
	end := today.Add(6 * time.Hour)

	mock.ExpectQuery(`SELECT EXISTS\(SELECT 1 FROM usage_dashboard_model_daily`).
		WithArgs(modelDailyBackfillMarkerModel).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))

	mock.ExpectQuery(`SELECT to_char\(MIN\(bucket_date\), 'YYYY-MM-DD'\) FROM usage_dashboard_model_daily`).
		WillReturnRows(sqlmock.NewRows([]string{"min"}).AddRow(today.AddDate(0, 0, -30).Format("2006-01-02")))

	// 1. Daily rollup query for completed days.
	mock.ExpectQuery(`(?s)FROM usage_dashboard_model_daily.*GROUP BY model`).
		WillReturnRows(sqlmock.NewRows([]string{"model", "success_count", "total_tokens"}).
			AddRow("gpt-6.3-astra", int64(10000), int64(50000000)).
			AddRow("claude-opus-5-5", int64(5000), int64(25000000)))

	// 2. Raw spans (leading partial day + today) — two queries expected.
	rawCols := []string{
		"model", "platform", "success_count",
		"ttft_sum", "ttft_cnt", "dur_sum", "dur_cnt",
		"tps_out_sum", "tps_dur_sum", "total_tokens",
	}
	mock.ExpectQuery(`(?s)WITH per_model AS .*FROM usage_logs ul`).
		WillReturnRows(sqlmock.NewRows(rawCols).
			AddRow("gpt-6.3-astra", "openai", int64(200), 200000.0, int64(200), 600000.0, int64(200), 30000.0, 600000.0, int64(1000000)))
	mock.ExpectQuery(`(?s)WITH per_model AS .*FROM usage_logs ul`).
		WillReturnRows(sqlmock.NewRows(rawCols).
			AddRow("gpt-6.3-astra", "openai", int64(300), 300000.0, int64(300), 900000.0, int64(300), 45000.0, 900000.0, int64(1500000)))

	// 3. Slimmed ops_error_logs aggregation across full window.
	mock.ExpectQuery(`(?s)FROM ops_error_logs.*GROUP BY 1`).
		WithArgs(start.UTC(), end.UTC()).
		WillReturnRows(sqlmock.NewRows([]string{"model", "platform", "platform_err_count", "client_err_count", "rate_limit_429_count"}).
			AddRow("gpt-6.3-astra", "openai", int64(50), int64(10), int64(40)).
			AddRow("claude-opus-5-5", "anthropic", int64(100), int64(5), int64(80)))

	items, err := repo.GetCockpitModelHealth(context.Background(), &service.OpsDashboardFilter{
		StartTime: start,
		EndTime:   end,
	}, 12)
	require.NoError(t, err)
	require.Len(t, items, 2)

	// gpt-6.3-astra has higher total requests: 10000 + 200 + 300 + 50 + 10 = 10560
	require.Equal(t, "gpt-6.3-astra", items[0].Model)
	require.Equal(t, "openai", items[0].Platform)
	require.Equal(t, int64(10500), items[0].SuccessCount)
	require.Equal(t, int64(50), items[0].PlatformErrorCount)
	require.Equal(t, int64(10560), items[0].TotalRequests)
	require.NotNil(t, items[0].AvgTTFTMs)
	require.InDelta(t, 1000.0, *items[0].AvgTTFTMs, 0.1)
	require.NotNil(t, items[0].AvgTokensPerSec)
	require.InDelta(t, 50.0, *items[0].AvgTokensPerSec, 0.1)

	// claude-opus-5-5 inherits platform from err_agg even with no raw-span rows
	require.Equal(t, "claude-opus-5-5", items[1].Model)
	require.Equal(t, "anthropic", items[1].Platform)
	require.Equal(t, int64(5000), items[1].SuccessCount)
	require.NoError(t, mock.ExpectationsWereMet())
}
