package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/stretchr/testify/require"
)

func TestShouldUseFastUsageLogTotal(t *testing.T) {
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	later := now.Add(24 * time.Hour)

	require.True(t, shouldUseFastUsageLogTotal(usagestats.UsageLogFilters{}))
	require.True(t, shouldUseFastUsageLogTotal(usagestats.UsageLogFilters{UserID: 31}))
	require.True(t, shouldUseFastUsageLogTotal(usagestats.UsageLogFilters{APIKeyID: 110}))
	require.True(t, shouldUseFastUsageLogTotal(usagestats.UsageLogFilters{AccountID: 139}))
	require.True(t, shouldUseFastUsageLogTotal(usagestats.UsageLogFilters{
		UserID:    31,
		StartTime: &now,
		EndTime:   &later,
	}))

	require.False(t, shouldUseFastUsageLogTotal(usagestats.UsageLogFilters{ExactTotal: true}))
	require.False(t, shouldUseFastUsageLogTotal(usagestats.UsageLogFilters{
		UserID:     31,
		ExactTotal: true,
	}))
}

func TestUsageLogRepositoryListWithFilters_FastPaginationByDefaultForEntityFilters(t *testing.T) {
	tests := []struct {
		name    string
		filters usagestats.UsageLogFilters
		clause  string
		arg     int64
	}{
		{
			name:    "user_id uses LIMIT+1 fast pagination",
			filters: usagestats.UsageLogFilters{UserID: 31},
			clause:  "WHERE user_id = \\$1",
			arg:     31,
		},
		{
			name:    "api_key_id uses LIMIT+1 fast pagination",
			filters: usagestats.UsageLogFilters{APIKeyID: 806},
			clause:  "WHERE api_key_id = \\$1",
			arg:     806,
		},
		{
			name:    "account_id uses LIMIT+1 fast pagination",
			filters: usagestats.UsageLogFilters{AccountID: 139},
			clause:  "WHERE account_id = \\$1",
			arg:     139,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newSQLMock(t)
			repo := &usageLogRepository{sql: db}

			mock.ExpectQuery("SELECT .* FROM usage_logs "+tc.clause+" ORDER BY id DESC LIMIT \\$2 OFFSET \\$3").
				WithArgs(tc.arg, 21, 0).
				WillReturnRows(sqlmock.NewRows([]string{"id"}))

			logs, page, err := repo.ListWithFilters(context.Background(), pagination.PaginationParams{Page: 1, PageSize: 20}, tc.filters)
			require.NoError(t, err)
			require.Empty(t, logs)
			require.NotNil(t, page)
			require.Equal(t, int64(0), page.Total)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestUsageLogRepositoryListWithFilters_ExactTotalTrueRunsCountWithUserID(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := &usageLogRepository{sql: db}

	filters := usagestats.UsageLogFilters{
		UserID:     31,
		ExactTotal: true,
	}

	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM usage_logs WHERE user_id = \\$1").
		WithArgs(int64(31)).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(int64(1852469)))
	mock.ExpectQuery("SELECT .* FROM usage_logs WHERE user_id = \\$1 ORDER BY id DESC LIMIT \\$2 OFFSET \\$3").
		WithArgs(int64(31), 20, 0).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	logs, page, err := repo.ListWithFilters(context.Background(), pagination.PaginationParams{Page: 1, PageSize: 20}, filters)
	require.NoError(t, err)
	require.Empty(t, logs)
	require.NotNil(t, page)
	require.Equal(t, int64(1852469), page.Total)
	require.NoError(t, mock.ExpectationsWereMet())
}
