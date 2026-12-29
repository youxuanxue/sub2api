package repository

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestGetDashboardModelFamilyStats_NotBackfilledReturnsNil(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	repo := &usageLogRepository{sql: db}
	mock.ExpectQuery("SELECT EXISTS\\(SELECT 1 FROM usage_dashboard_model_daily").
		WithArgs(modelDailyBackfillMarkerModel).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))

	got, err := repo.GetDashboardModelFamilyStats(context.Background())
	require.NoError(t, err)
	require.Nil(t, got)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGetDashboardModelFamilyStats_CombinesHistoryAndToday(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	repo := &usageLogRepository{sql: db}
	mock.ExpectQuery("SELECT EXISTS\\(SELECT 1 FROM usage_dashboard_model_daily").
		WithArgs(modelDailyBackfillMarkerModel).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))

	mock.ExpectQuery("FROM usage_dashboard_model_daily").
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"model", "reqs", "toks", "cost"}).
			AddRow("deepseek-v4.1-flash", 100, 10000, 12.5).
			AddRow("deepseek/deepseek-r1", 20, 2000, 2.5).
			AddRow("kimi-k3.1-pro", 30, 5000, 20.0).
			AddRow("qwen3.8-flash", 50, 8000, 4.0))

	mock.ExpectQuery("FROM usage_logs").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"model", "reqs", "toks", "cost"}).
			AddRow("deepseek-chat", 10, 1000, 1.0).
			AddRow("glm-5.4", 5, 500, 3.0))

	got, err := repo.GetDashboardModelFamilyStats(context.Background())
	require.NoError(t, err)
	require.Len(t, got, 4)

	// Sorted descending by TotalActualCost: kimi (20), deepseek (16), qwen (4), glm (3)
	require.Equal(t, "kimi", got[0].Platform)
	require.InDelta(t, 20.0, got[0].TotalActualCost, 1e-9)
	require.InDelta(t, 0.0, got[0].TodayActualCost, 1e-9)

	require.Equal(t, "deepseek", got[1].Platform)
	require.Equal(t, int64(130), got[1].TotalRequests)
	require.Equal(t, int64(13000), got[1].TotalTokens)
	require.InDelta(t, 16.0, got[1].TotalActualCost, 1e-9)
	require.Equal(t, int64(10), got[1].TodayRequests)
	require.InDelta(t, 1.0, got[1].TodayActualCost, 1e-9)

	require.Equal(t, "qwen", got[2].Platform)
	require.Equal(t, "glm", got[3].Platform)
	require.Equal(t, int64(5), got[3].TodayRequests)
	require.NoError(t, mock.ExpectationsWereMet())
}
