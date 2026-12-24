package service

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestBuildCockpitPoolWatermarks_EvaluatesSelfHealingRestockAndSorting(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	soon := now.Add(25 * time.Minute)
	later := now.Add(5 * time.Hour)

	gptGroup := &Group{ID: 2, Name: "GPT", Platform: "openai"}
	claudeGroup := &Group{ID: 1, Name: "claude", Platform: "anthropic"}

	accounts := []Account{
		// GPT pool (10 active accounts): 7 healthy, 3 recovering within 60m -> self_healing_watch under calm load.
		{ID: 1, Platform: "openai", Status: StatusActive, Schedulable: true, Groups: []*Group{gptGroup}},
		{ID: 2, Platform: "openai", Status: StatusActive, Schedulable: true, Groups: []*Group{gptGroup}},
		{ID: 3, Platform: "openai", Status: StatusActive, Schedulable: true, Groups: []*Group{gptGroup}},
		{ID: 4, Platform: "openai", Status: StatusActive, Schedulable: true, Groups: []*Group{gptGroup}},
		{ID: 5, Platform: "openai", Status: StatusActive, Schedulable: true, Groups: []*Group{gptGroup}},
		{ID: 6, Platform: "openai", Status: StatusActive, Schedulable: true, Groups: []*Group{gptGroup}},
		{ID: 7, Platform: "openai", Status: StatusActive, Schedulable: true, Groups: []*Group{gptGroup}},
		{ID: 8, Platform: "openai", Status: StatusActive, Schedulable: true, RateLimitResetAt: &soon, Groups: []*Group{gptGroup}},
		{ID: 9, Platform: "openai", Status: StatusActive, Schedulable: true, RateLimitResetAt: &soon, Groups: []*Group{gptGroup}},
		{ID: 10, Platform: "openai", Status: StatusActive, Schedulable: true, OverloadUntil: &soon, Groups: []*Group{gptGroup}},
		// Disabled account must be ignored from watermark target.
		{ID: 11, Platform: "openai", Status: StatusDisabled, Schedulable: false, Groups: []*Group{gptGroup}},

		// Claude pool (6 active accounts): only 2 healthy, 3 error, 1 long rate-limit -> critical_restock.
		{ID: 21, Platform: "anthropic", Status: StatusActive, Schedulable: true, Groups: []*Group{claudeGroup}},
		{ID: 22, Platform: "anthropic", Status: StatusActive, Schedulable: true, Groups: []*Group{claudeGroup}},
		{ID: 23, Platform: "anthropic", Status: StatusError, Schedulable: true, Groups: []*Group{claudeGroup}},
		{ID: 24, Platform: "anthropic", Status: StatusError, Schedulable: true, Groups: []*Group{claudeGroup}},
		{ID: 25, Platform: "anthropic", Status: StatusError, Schedulable: true, Groups: []*Group{claudeGroup}},
		{ID: 26, Platform: "anthropic", Status: StatusActive, Schedulable: true, RateLimitResetAt: &later, Groups: []*Group{claudeGroup}},
	}

	loads := []PoolLoad{
		{Platform: "openai", GroupID: 2, ChannelType: 0, Accounts: 7, Seats: 100, InFlight: 30, Waiting: 0, LoadRatePct: 30},
		{Platform: "anthropic", GroupID: 1, ChannelType: 0, Accounts: 2, Seats: 40, InFlight: 38, Waiting: 4, LoadRatePct: 105},
	}

	items := BuildCockpitPoolWatermarks(accounts, loads, "", nil, now)
	if len(items) != 2 {
		t.Fatalf("expected 2 pools, got %d", len(items))
	}

	// Most severe pool (critical_restock) must sort first.
	if items[0].Platform != "anthropic" || items[0].GroupID != 1 {
		t.Fatalf("expected anthropic/claude first, got %s/%d", items[0].Platform, items[0].GroupID)
	}
	if items[0].Verdict != PoolWatermarkVerdictCriticalRestock {
		t.Fatalf("expected critical_restock for claude pool, got %s", items[0].Verdict)
	}
	if items[0].TotalAccounts != 6 || items[0].HealthySchedulable != 2 || items[0].HardUnavailable != 4 {
		t.Fatalf("unexpected claude counts: %+v", items[0])
	}
	if items[0].SuggestedAddAccounts <= 0 {
		t.Fatalf("expected suggested_add_accounts > 0, got %d", items[0].SuggestedAddAccounts)
	}

	// Second pool: GPT with 3 recovering within 60m -> self_healing_watch.
	if items[1].Platform != "openai" || items[1].GroupID != 2 {
		t.Fatalf("expected openai/GPT second, got %s/%d", items[1].Platform, items[1].GroupID)
	}
	if items[1].TotalAccounts != 10 || items[1].HealthySchedulable != 7 || items[1].RecoveringWithin60m != 3 {
		t.Fatalf("unexpected gpt counts: %+v", items[1])
	}
	if items[1].Verdict != PoolWatermarkVerdictSelfHealingWatch {
		t.Fatalf("expected self_healing_watch for gpt pool, got %s", items[1].Verdict)
	}

	// Platform filter narrows to openai only.
	filtered := BuildCockpitPoolWatermarks(accounts, loads, "openai", nil, now)
	if len(filtered) != 1 || filtered[0].Platform != "openai" {
		t.Fatalf("expected only openai pool after filter, got %+v", filtered)
	}

	// Group filter narrows to group 1 only.
	gid := int64(1)
	byGroup := BuildCockpitPoolWatermarks(accounts, loads, "", &gid, now)
	if len(byGroup) != 1 || byGroup[0].GroupID != 1 {
		t.Fatalf("expected only group 1 after filter, got %+v", byGroup)
	}
}

type cockpitInsightsRepoStub struct {
	OpsRepository
	activeAlerts int64
	funnel       *OpsCockpitFallbackFunnel
	models       []*OpsCockpitModelHealthItem
	errorUsers   []*OpsCockpitErrorUserItem

	alertsCalls atomic.Int64
	funnelCalls atomic.Int64
	modelCalls  atomic.Int64
	userCalls   atomic.Int64

	userErr error
}

func (s *cockpitInsightsRepoStub) GetCockpitActiveAlertsCount(_ context.Context) (int64, error) {
	s.alertsCalls.Add(1)
	return s.activeAlerts, nil
}

func (s *cockpitInsightsRepoStub) GetCockpitFallbackFunnel(_ context.Context, _ *OpsDashboardFilter) (*OpsCockpitFallbackFunnel, error) {
	s.funnelCalls.Add(1)
	return s.funnel, nil
}

func (s *cockpitInsightsRepoStub) GetCockpitModelHealth(_ context.Context, _ *OpsDashboardFilter, _ int) ([]*OpsCockpitModelHealthItem, error) {
	s.modelCalls.Add(1)
	return s.models, nil
}

func (s *cockpitInsightsRepoStub) GetCockpitTopErrorUsers(_ context.Context, _ *OpsDashboardFilter, _ int) ([]*OpsCockpitErrorUserItem, error) {
	s.userCalls.Add(1)
	if s.userErr != nil {
		return nil, s.userErr
	}
	return s.errorUsers, nil
}

func TestOpsServiceGetCockpitInsights_AggregatesCompanionRepo(t *testing.T) {
	stub := &cockpitInsightsRepoStub{
		activeAlerts: 2,
		funnel: &OpsCockpitFallbackFunnel{
			TotalRequests:        100,
			TotalActualCost:      12.5,
			PaidFallbackSharePct: 15.0,
			PaidFallbackCost:     4.2,
			Tiers: []OpsCockpitFallbackTier{
				{Tier: "tier1_free_oauth", Requests: 80, SharePct: 80, ActualCost: 7.3},
				{Tier: "tier2_direct_grant", Requests: 5, SharePct: 5, ActualCost: 1.0},
				{Tier: "tier3_paid_fallback", Requests: 15, SharePct: 15, ActualCost: 4.2},
			},
		},
		models: []*OpsCockpitModelHealthItem{
			{Model: "gpt-5.4", Platform: "openai", SuccessCount: 99, PlatformErrorCount: 1, TotalRequests: 100, SLAPct: 99.0},
		},
		errorUsers: []*OpsCockpitErrorUserItem{
			{UserID: 16, UserEmail: "ict@example.com", PlatformErrorCount: 2, ClientErrorCount: 5, TotalErrorCount: 7, TopModel: "claude-opus-4-6", LatestStatusCode: 503},
		},
	}

	svc := &OpsService{opsRepo: stub}
	now := time.Now().UTC()
	resp, err := svc.GetCockpitInsights(context.Background(), &OpsDashboardFilter{
		StartTime: now.Add(-time.Hour),
		EndTime:   now,
		Platform:  "OpenAI",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Platform != "openai" {
		t.Fatalf("expected normalized platform openai, got %q", resp.Platform)
	}
	if resp.ActiveAlertCount != 2 {
		t.Fatalf("expected active_alert_count=2, got %d", resp.ActiveAlertCount)
	}
	if resp.FallbackFunnel == nil || resp.FallbackFunnel.PaidFallbackSharePct != 15.0 {
		t.Fatalf("unexpected fallback funnel: %+v", resp.FallbackFunnel)
	}
	if len(resp.ModelHealth) != 1 || resp.ModelHealth[0].Model != "gpt-5.4" {
		t.Fatalf("unexpected model health: %+v", resp.ModelHealth)
	}
	if len(resp.TopErrorUsers) != 1 || resp.TopErrorUsers[0].UserID != 16 {
		t.Fatalf("unexpected top error users: %+v", resp.TopErrorUsers)
	}
}

func TestOpsServiceGetCockpitInsights_LongWindowCachesHistoryButNotLiveAlerts(t *testing.T) {
	stub := &cockpitInsightsRepoStub{
		activeAlerts: 1,
		funnel: &OpsCockpitFallbackFunnel{
			TotalRequests: 500,
			Tiers:         defaultEmptyFallbackTiers(),
		},
		models: []*OpsCockpitModelHealthItem{
			{Model: "gpt-6.3-astra", Platform: "openai", SuccessCount: 495, PlatformErrorCount: 5, TotalRequests: 500, SLAPct: 99.0},
		},
		errorUsers: []*OpsCockpitErrorUserItem{
			{UserID: 31, UserEmail: "u@example.com", PlatformErrorCount: 5, TotalErrorCount: 5, LatestStatusCode: 429},
		},
	}

	svc := &OpsService{opsRepo: stub}
	now := time.Now().UTC().Truncate(time.Minute)
	filter := &OpsDashboardFilter{
		StartTime: now.Add(-7 * 24 * time.Hour),
		EndTime:   now,
	}

	resp1, err := svc.GetCockpitInsights(context.Background(), filter)
	if err != nil {
		t.Fatalf("call 1 error: %v", err)
	}
	if resp1.ActiveAlertCount != 1 || len(resp1.ModelHealth) != 1 {
		t.Fatalf("unexpected call 1 resp: %+v", resp1)
	}

	// Mutate live alerts and call again within cache TTL.
	stub.activeAlerts = 4
	resp2, err := svc.GetCockpitInsights(context.Background(), filter)
	if err != nil {
		t.Fatalf("call 2 error: %v", err)
	}
	if resp2.ActiveAlertCount != 4 {
		t.Fatalf("expected live active alerts=4, got %d", resp2.ActiveAlertCount)
	}
	if stub.alertsCalls.Load() != 2 {
		t.Fatalf("expected active alerts queried twice, got %d", stub.alertsCalls.Load())
	}
	if stub.funnelCalls.Load() != 1 || stub.modelCalls.Load() != 1 || stub.userCalls.Load() != 1 {
		t.Fatalf("expected long-window historical queries cached (1 each), got funnel=%d model=%d users=%d",
			stub.funnelCalls.Load(), stub.modelCalls.Load(), stub.userCalls.Load())
	}
}

func TestOpsServiceGetCockpitInsights_DoesNotCachePartialFailureOrShortWindow(t *testing.T) {
	stub := &cockpitInsightsRepoStub{
		activeAlerts: 0,
		funnel:       &OpsCockpitFallbackFunnel{TotalRequests: 10, Tiers: defaultEmptyFallbackTiers()},
		models:       []*OpsCockpitModelHealthItem{{Model: "claude-opus-5-5", SuccessCount: 10, TotalRequests: 10, SLAPct: 100}},
		userErr:      errors.New("timeout"),
	}

	svc := &OpsService{opsRepo: stub}
	now := time.Now().UTC().Truncate(time.Minute)
	longFilter := &OpsDashboardFilter{
		StartTime: now.Add(-30 * 24 * time.Hour),
		EndTime:   now,
	}

	if _, err := svc.GetCockpitInsights(context.Background(), longFilter); err != nil {
		t.Fatalf("call 1 error: %v", err)
	}
	// Clear error and retry: must NOT have cached the failed/partial response.
	stub.userErr = nil
	stub.errorUsers = []*OpsCockpitErrorUserItem{{UserID: 16, PlatformErrorCount: 3, TotalErrorCount: 3}}
	resp2, err := svc.GetCockpitInsights(context.Background(), longFilter)
	if err != nil {
		t.Fatalf("call 2 error: %v", err)
	}
	if len(resp2.TopErrorUsers) != 1 || stub.userCalls.Load() != 2 {
		t.Fatalf("expected retry after partial failure, users=%d calls=%d", len(resp2.TopErrorUsers), stub.userCalls.Load())
	}

	// Short window (<= 24h) should always hit DB without caching.
	shortFilter := &OpsDashboardFilter{
		StartTime: now.Add(-time.Hour),
		EndTime:   now,
	}
	_, _ = svc.GetCockpitInsights(context.Background(), shortFilter)
	_, _ = svc.GetCockpitInsights(context.Background(), shortFilter)
	if stub.funnelCalls.Load() != 4 {
		t.Fatalf("expected short window uncached (total 4 funnel calls), got %d", stub.funnelCalls.Load())
	}
}
