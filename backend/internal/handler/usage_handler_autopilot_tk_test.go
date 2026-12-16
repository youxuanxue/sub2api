//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type fakeAutopilotLedgerRepo struct {
	summary   *service.TKAutoRoutingSavingsSummary
	recent    []service.TKAutoRoutingLedgerEntry
	byReqID   map[string]service.TKAutoRoutingLedgerEntry
	queryHits int
}

func (f *fakeAutopilotLedgerRepo) RecordDecisionSettlement(_ context.Context, _ *service.TKAutoRoutingLedgerEntry) error {
	return nil
}

func (f *fakeAutopilotLedgerRepo) GetUserSavingsSummary(_ context.Context, _ int64, _ *int64, _, _ time.Time) (*service.TKAutoRoutingSavingsSummary, error) {
	f.queryHits++
	if f.summary != nil {
		return f.summary, nil
	}
	return &service.TKAutoRoutingSavingsSummary{}, nil
}

func (f *fakeAutopilotLedgerRepo) ListRecentUserDecisions(_ context.Context, _ int64, _ *int64, _, _ time.Time, _ int) ([]service.TKAutoRoutingLedgerEntry, error) {
	return f.recent, nil
}

func (f *fakeAutopilotLedgerRepo) GetUserDecisionsByRequestIDs(_ context.Context, _ int64, _ []string) (map[string]service.TKAutoRoutingLedgerEntry, error) {
	f.queryHits++
	return f.byReqID, nil
}

func TestUsageHandler_GetAutopilotSavings_AuthAndPayload(t *testing.T) {
	gin.SetMode(gin.TestMode)

	ledger := &fakeAutopilotLedgerRepo{
		summary: &service.TKAutoRoutingSavingsSummary{
			TotalRequests:        12,
			TotalActualCost:      0.42,
			TotalBaselineCost:    1.68,
			TotalSavedCost:       1.26,
			SavingsPct:           75.0,
			StickyProtectedCount: 7,
			HealthAvoidedCount:   2,
			EscalatedCount:       1,
			ByMode: []service.TKAutoRoutingModeSavings{
				{RouteMode: "auto-code", RequestCount: 12, ActualCost: 0.42, BaselineCost: 1.68, SavedCost: 1.26, SavingsPct: 75.0},
			},
		},
		recent: []service.TKAutoRoutingLedgerEntry{
			{
				RequestID:         "req-auto-1",
				UserID:            10,
				APIKeyID:          5,
				RequestedModel:    "tokenkey/auto-code",
				ActualRoutedModel: "claude-sonnet-5-5",
				BaselineModel:     "claude-opus-5-5",
				RouteMode:         "auto-code",
				RouteTier:         "medium",
				RouteReason:       "coding_medium",
				ActualCost:        0.012,
				BaselineCost:      0.048,
				SavedCost:         0.036,
			},
		},
	}

	h := NewUsageHandler(nil, nil, nil, nil, nil)
	ProvideTKUsageHandlerAutopilot(h, ledger)
	require.True(t, h.HasAutoRoutingLedgerRepo())

	// 1. Unauthenticated -> 401.
	w1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(w1)
	c1.Request = httptest.NewRequest(http.MethodGet, "/api/v1/usage/autopilot-savings", nil)
	h.GetAutopilotSavings(c1)
	require.Equal(t, http.StatusUnauthorized, w1.Code)

	// 2. Authenticated with date range + include_recent=1 -> 200 with summary & recent_decisions.
	r := gin.New()
	r.GET("/api/v1/usage/autopilot-savings", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 10})
		h.GetAutopilotSavings(c)
	})
	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/usage/autopilot-savings?start_date=2026-12-01&end_date=2026-12-16&include_recent=1", nil)
	r.ServeHTTP(w2, req2)
	require.Equal(t, http.StatusOK, w2.Code)

	var envelope struct {
		Code int                      `json:"code"`
		Data AutopilotSavingsResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w2.Body.Bytes(), &envelope))
	require.Equal(t, 0, envelope.Code)
	require.Equal(t, int64(12), envelope.Data.Summary.TotalRequests)
	require.InDelta(t, 1.26, envelope.Data.Summary.TotalSavedCost, 1e-6)
	require.InDelta(t, 75.0, envelope.Data.Summary.SavingsPct, 1e-6)
	require.Len(t, envelope.Data.RecentDecisions, 1)
	require.Equal(t, "claude-sonnet-5-5", envelope.Data.RecentDecisions[0].ActualRoutedModel)
}

func TestUsageHandler_UserUsageLogs_EnrichesAutopilotWithoutLeakingSupplierUpstream(t *testing.T) {
	gin.SetMode(gin.TestMode)

	internalSupplierAlias := "supplier-private-sonnet-v99"
	ledger := &fakeAutopilotLedgerRepo{
		byReqID: map[string]service.TKAutoRoutingLedgerEntry{
			"req-ap-100": {
				RequestID:         "req-ap-100",
				UserID:            10,
				APIKeyID:          5,
				RequestedModel:    "tokenkey/auto-code",
				ActualRoutedModel: "claude-sonnet-5-5",
				BaselineModel:     "claude-opus-5-5",
				RouteMode:         "auto-code",
				RouteTier:         "medium",
				RouteReason:       "coding_medium",
				ClassifierSource:  "layer2_gemini_decision_2",
				StickyHit:         true,
				ActualCost:        0.015,
				BaselineCost:      0.060,
				SavedCost:         0.045,
			},
		},
	}

	h := NewUsageHandler(nil, nil, nil, nil, nil)
	h.SetAutoRoutingLedgerRepo(ledger)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/usage", nil)

	// Case A: Page with NO Autopilot rows -> 0 ledger queries and nil Autopilot field.
	plainOut := h.userUsageLogs(c, []service.UsageLog{
		{
			ID:             1,
			UserID:         10,
			RequestID:      "req-plain-1",
			Model:          "claude-sonnet-5-5",
			RequestedModel: "claude-sonnet-5-5",
			UpstreamModel:  &internalSupplierAlias,
			ActualCost:     0.02,
		},
	})
	require.Equal(t, 0, ledger.queryHits)
	require.Len(t, plainOut, 1)
	require.Nil(t, plainOut[0].Autopilot)
	require.Nil(t, plainOut[0].ResponseModel, "internal supplier UpstreamModel must never leak on regular rows")

	// Case B: Page with Autopilot row -> 1 batch lookup, exposes customer-facing RoutedModel ("claude-sonnet-5-5")
	// and never leaks internalSupplierAlias.
	mixedOut := h.userUsageLogs(c, []service.UsageLog{
		{
			ID:             2,
			UserID:         10,
			RequestID:      "req-ap-100",
			Model:          "claude-sonnet-5-5",
			RequestedModel: "tokenkey/auto-code",
			UpstreamModel:  &internalSupplierAlias,
			ActualCost:     0.015,
		},
	})
	require.Equal(t, 1, ledger.queryHits)
	require.Len(t, mixedOut, 1)
	require.Equal(t, "tokenkey/auto-code", mixedOut[0].Model)
	require.NotNil(t, mixedOut[0].ResponseModel)
	require.Equal(t, "claude-sonnet-5-5", *mixedOut[0].ResponseModel)
	require.NotEqual(t, internalSupplierAlias, *mixedOut[0].ResponseModel)
	require.NotNil(t, mixedOut[0].Autopilot)
	require.Equal(t, "claude-sonnet-5-5", mixedOut[0].Autopilot.RoutedModel)
	require.Equal(t, "layer2_gemini_decision_2", mixedOut[0].Autopilot.ClassifierSource)
	require.InDelta(t, 0.045, mixedOut[0].Autopilot.SavedCost, 1e-6)
}
