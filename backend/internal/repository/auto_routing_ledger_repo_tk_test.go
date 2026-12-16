//go:build unit

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAutoRoutingLedgerRepository_NilSafe(t *testing.T) {
	require.Nil(t, NewAutoRoutingLedgerRepository(nil))
	var nilRepo *autoRoutingLedgerRepository
	require.NoError(t, nilRepo.RecordDecisionSettlement(context.Background(), &service.TKAutoRoutingLedgerEntry{RequestID: "r1"}))
	sum, err := nilRepo.GetUserSavingsSummary(context.Background(), 1, nil, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.NotNil(t, sum)
	require.Equal(t, int64(0), sum.TotalRequests)
}

func TestAutoRoutingLedgerRepository_RecordAndQuerySummary(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	repo := NewAutoRoutingLedgerRepository(db)
	require.NotNil(t, repo)

	gid := int64(42)
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	entry := &service.TKAutoRoutingLedgerEntry{
		RequestID:           "req-autopilot-001",
		UserID:              7,
		APIKeyID:            5,
		GroupID:             &gid,
		SessionKey:          "sess-abc",
		RequestedModel:      service.TKAutoRouteModelGeneral,
		ActualRoutedModel:   "deepseek-v4.1-flash",
		BaselineModel:       "claude-opus-5-5",
		RouteMode:           service.TKAutoRouteModeAuto,
		RouteTier:           service.TKAutoRouteTierSimple,
		RouteReason:         "complexity_simple",
		ClassifierSource:    service.TKAutoClassifierLayer1Rules,
		ComplexityScore:     -1,
		StickyHit:           false,
		Escalated:           false,
		HealthAvoided:       true,
		InputTokens:         1000,
		OutputTokens:        500,
		CacheCreationTokens: 0,
		CacheReadTokens:     200,
		RateMultiplier:      0.3,
		ActualCost:          0.00018,
		BaselineCost:        0.01584,
		SavedCost:           0.01566,
		RoutingFeeMode:      service.TKAutoRoutingFeeModeZeroMarkup,
		RoutingFeeCost:      0,
		CreatedAt:           now,
	}

	mock.ExpectExec("INSERT INTO tk_auto_routing_ledger").
		WillReturnResult(sqlmock.NewResult(1, 1))

	require.NoError(t, repo.RecordDecisionSettlement(context.Background(), entry))

	mock.ExpectQuery("SELECT\\s+COUNT\\(\\*\\)").
		WithArgs(int64(7), int64(5)).
		WillReturnRows(sqlmock.NewRows([]string{
			"count", "actual_cost", "baseline_cost", "saved_cost", "health_avoided", "sticky_hit", "escalated",
		}).AddRow(int64(10), 0.40, 1.00, 0.60, int64(2), int64(4), int64(1)))

	mock.ExpectQuery("SELECT\\s+route_mode").
		WithArgs(int64(7), int64(5)).
		WillReturnRows(sqlmock.NewRows([]string{
			"route_mode", "count", "actual_cost", "baseline_cost", "saved_cost",
		}).AddRow("auto", int64(6), 0.15, 0.50, 0.35).
			AddRow("auto-code", int64(4), 0.25, 0.50, 0.25))

	apiKeyFilter := int64(5)
	summary, err := repo.GetUserSavingsSummary(context.Background(), 7, &apiKeyFilter, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.Equal(t, int64(10), summary.TotalRequests)
	require.InDelta(t, 0.40, summary.TotalActualCost, 1e-9)
	require.InDelta(t, 1.00, summary.TotalBaselineCost, 1e-9)
	require.InDelta(t, 0.60, summary.TotalSavedCost, 1e-9)
	require.InDelta(t, 60.0, summary.SavingsPct, 1e-6)
	require.Equal(t, int64(2), summary.HealthAvoidedCount)
	require.Equal(t, int64(4), summary.StickyProtectedCount)
	require.Equal(t, int64(1), summary.EscalatedCount)
	require.Len(t, summary.ByMode, 2)
	require.InDelta(t, 70.0, summary.ByMode[0].SavingsPct, 1e-6)

	require.NoError(t, mock.ExpectationsWereMet())
}
