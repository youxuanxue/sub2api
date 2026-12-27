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
			"count", "actual_cost", "baseline_cost", "saved_cost", "health_avoided", "sticky_hit", "escalated", "auto_rescue_count", "est_loop_stop_loss_usd",
		}).AddRow(int64(10), 0.40, 1.00, 0.60, int64(2), int64(4), int64(1), int64(1), 0.45))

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
	require.Equal(t, int64(1), summary.AutoRescueCount)
	require.InDelta(t, 0.45, summary.EstLoopStopLossUSD, 1e-9)
	require.Len(t, summary.ByMode, 2)
	require.InDelta(t, 70.0, summary.ByMode[0].SavingsPct, 1e-6)

	mock.ExpectQuery("SELECT[\\s\\S]+FROM tk_auto_routing_ledger\\s+WHERE user_id = \\$1 AND request_id IN \\(\\$2, \\$3\\)").
		WithArgs(int64(7), "req-autopilot-001", "req-autopilot-002").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "request_id", "user_id", "api_key_id", "group_id", "session_key",
			"requested_model", "actual_routed_model", "baseline_model", "route_mode", "route_tier", "route_reason",
			"classifier_source", "complexity_score", "sticky_hit", "escalated", "health_avoided",
			"input_tokens", "output_tokens", "cache_creation_tokens", "cache_read_tokens",
			"rate_multiplier", "actual_cost", "baseline_cost", "saved_cost", "routing_fee_mode", "routing_fee_cost", "created_at",
		}).AddRow(
			int64(1), "req-autopilot-001", int64(7), int64(5), int64(42), "sess-abc",
			"tokenkey/auto", "deepseek-v4.1-flash", "claude-opus-5-5", "auto", "simple", "complexity_simple",
			"layer1_rules", -1, false, false, true,
			1000, 500, 0, 200,
			0.3, 0.00018, 0.01584, 0.01566, "zero_markup", 0.0, now,
		))

	byID, err := repo.GetUserDecisionsByRequestIDs(context.Background(), 7, []string{"req-autopilot-001", "req-autopilot-001", "req-autopilot-002", ""})
	require.NoError(t, err)
	require.Len(t, byID, 1)
	require.Equal(t, "deepseek-v4.1-flash", byID["req-autopilot-001"].ActualRoutedModel)

	require.NoError(t, mock.ExpectationsWereMet())
}
