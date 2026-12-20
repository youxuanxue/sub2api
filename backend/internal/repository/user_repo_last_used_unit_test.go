package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestGetLatestUsedAtByUserIDs_AllResolvedByAPIKeysFastPath(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	t1 := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 20, 8, 30, 0, 0, time.UTC)
	mock.ExpectQuery(`(?s)SELECT user_id, MAX\(last_used_at\) AS last_used_at\s+FROM api_keys\s+WHERE user_id = ANY\(\$1\)\s+AND last_used_at IS NOT NULL\s+GROUP BY user_id`).
		WithArgs(pq.Array([]int64{11, 22})).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "last_used_at"}).
			AddRow(int64(11), t1).
			AddRow(int64(22), t2))
	// No second query on usage_logs should be executed when all IDs hit Stage 1.

	repo := &userRepository{sql: db}
	got, err := repo.GetLatestUsedAtByUserIDs(context.Background(), []int64{11, 22})
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.True(t, got[11].Equal(t1))
	require.True(t, got[22].Equal(t2))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGetLatestUsedAtByUserIDs_PartialHitFallsBackOnlyForMissing(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	fromAPIKey := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	fromUsageLog := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)

	mock.ExpectQuery(`(?s)SELECT user_id, MAX\(last_used_at\) AS last_used_at\s+FROM api_keys.*GROUP BY user_id`).
		WithArgs(pq.Array([]int64{11, 22, 33, 22})).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "last_used_at"}).
			AddRow(int64(11), fromAPIKey))

	// Stage 2 must query usage_logs ONLY for deduplicated missing IDs [22, 33].
	mock.ExpectQuery(`(?s)SELECT user_id, MAX\(created_at\) AS last_used_at\s+FROM usage_logs.*GROUP BY user_id`).
		WithArgs(pq.Array([]int64{22, 33})).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "last_used_at"}).
			AddRow(int64(22), fromUsageLog))

	repo := &userRepository{sql: db}
	got, err := repo.GetLatestUsedAtByUserIDs(context.Background(), []int64{11, 22, 33, 22})
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.True(t, got[11].Equal(fromAPIKey))
	require.True(t, got[22].Equal(fromUsageLog))
	require.NotContains(t, got, int64(33))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGetLatestUsedAtByUserIDs_EmptyAPIKeysFallsBackToUsageLogs(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	newer := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?s)SELECT user_id, MAX\(last_used_at\) AS last_used_at\s+FROM api_keys.*GROUP BY user_id`).
		WithArgs(pq.Array([]int64{11, 22})).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "last_used_at"}))

	mock.ExpectQuery(`(?s)SELECT user_id, MAX\(created_at\) AS last_used_at\s+FROM usage_logs.*GROUP BY user_id`).
		WithArgs(pq.Array([]int64{11, 22})).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "last_used_at"}).AddRow(int64(11), newer))

	repo := &userRepository{sql: db}
	got, err := repo.GetLatestUsedAtByUserIDs(context.Background(), []int64{11, 22})
	require.NoError(t, err)
	require.Contains(t, got, int64(11))
	require.NotContains(t, got, int64(22))
	require.True(t, got[11].Equal(newer))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGetLatestUsedAtByUserIDs_EmptyInputDoesNotQueryDB(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	repo := &userRepository{sql: db}
	got, err := repo.GetLatestUsedAtByUserIDs(context.Background(), nil)
	require.NoError(t, err)
	require.Empty(t, got)

	got, err = repo.GetLatestUsedAtByUserIDs(context.Background(), []int64{})
	require.NoError(t, err)
	require.Empty(t, got)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestUserLastUsedAtOrderSubquery_UsesOrderByLimitNotMax(t *testing.T) {
	got := userLastUsedAtOrderSubquery("users.id")
	require.Contains(t, got, "WHERE user_id = users.id")
	require.Contains(t, got, "ORDER BY created_at DESC LIMIT 1")
	require.NotContains(t, got, "MAX(created_at)")
}
