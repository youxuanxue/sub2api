//go:build unit

package service

import (
	"context"
	"fmt"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestBuildOpenAISelectionOrder_PriorityTierIsolatesLowerPriorityPaidFallbackFromTopK(t *testing.T) {
	resetOpenAIAdvancedSchedulerSettingCacheForTest()
	defer resetOpenAIAdvancedSchedulerSettingCacheForTest()

	cfg := &config.Config{}
	cfg.Gateway.OpenAIWS.LBTopK = 7
	cfg.Gateway.OpenAIWS.SchedulerScoreWeights.Priority = 0.4
	cfg.Gateway.OpenAIWS.SchedulerScoreWeights.Load = 1.0
	cfg.Gateway.OpenAIWS.SchedulerScoreWeights.Queue = 0.7
	cfg.Gateway.OpenAIWS.SchedulerScoreWeights.ErrorRate = 0.8
	cfg.Gateway.OpenAIWS.SchedulerScoreWeights.TTFT = 0.5

	svc := &OpenAIGatewayService{cfg: cfg}
	scheduler := &defaultOpenAIAccountScheduler{service: svc}

	// Three healthy priority=1 free OAuth accounts at 65% load + one idle
	// priority=50 paid fallback (#139) at 0% load. Without priority-tier
	// isolation, #139 not only enters LBTopK=7 weighted random selection, its raw
	// load score (1.0) actually exceeds the 65%-loaded OAuth accounts (0.4 + 0.35 = 0.75).
	accounts := []*Account{
		{ID: 282, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Concurrency: 30, Priority: 1},
		{ID: 652, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Concurrency: 30, Priority: 1},
		{ID: 678, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Concurrency: 30, Priority: 1},
		{ID: 139, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 300, Priority: 50},
	}
	loadMap := map[int64]*AccountLoadInfo{
		282: {AccountID: 282, LoadRate: 65},
		652: {AccountID: 652, LoadRate: 65},
		678: {AccountID: 678, LoadRate: 65},
		139: {AccountID: 139, LoadRate: 0},
	}

	for i := 0; i < 100; i++ {
		req := OpenAIAccountScheduleRequest{
			SessionHash:    fmt.Sprintf("session-tier-seed-%d", i),
			RequestedModel: "gpt-6.3-astra",
		}
		plan := scheduler.buildOpenAIAccountLoadPlan(context.Background(), req, accounts, loadMap)
		require.Len(t, plan.selectionOrder, 4)
		for pos := 0; pos < 3; pos++ {
			require.NotEqual(t, int64(139), plan.selectionOrder[pos].account.ID,
				"paid fallback #139 (priority=50) must never enter top-tier weighted selection at position %d", pos)
			require.Equal(t, 1, plan.selectionOrder[pos].account.Priority)
		}
		require.Equal(t, int64(139), plan.selectionOrder[3].account.ID,
			"paid fallback #139 must remain at tail position as deterministic slot-exhaustion fallback")
	}
}

func TestSelectAccountWithScheduler_PriorityTierFallsBackToPaidTierOnlyWhenTopTierFull(t *testing.T) {
	resetOpenAIAdvancedSchedulerSettingCacheForTest()
	defer resetOpenAIAdvancedSchedulerSettingCacheForTest()

	ctx := context.Background()
	groupID := int64(10202)

	baseAccounts := []Account{
		{ID: 301, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Concurrency: 30, Priority: 1, GroupIDs: []int64{groupID}, Credentials: map[string]any{"plan_type": "pro"}},
		{ID: 302, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Concurrency: 30, Priority: 1, GroupIDs: []int64{groupID}, Credentials: map[string]any{"plan_type": "pro"}},
		{ID: 303, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Concurrency: 30, Priority: 1, GroupIDs: []int64{groupID}, Credentials: map[string]any{"plan_type": "pro"}},
		{ID: 139, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 300, Priority: 50, GroupIDs: []int64{groupID}},
	}

	newSvc := func(topK int, loadMap map[int64]*AccountLoadInfo, acquireMap map[int64]bool) *OpenAIGatewayService {
		cfg := &config.Config{}
		cfg.Gateway.OpenAIWS.LBTopK = topK
		cfg.Gateway.OpenAIWS.SchedulerScoreWeights.Priority = 0.4
		cfg.Gateway.OpenAIWS.SchedulerScoreWeights.Load = 1.0
		cfg.Gateway.OpenAIWS.SchedulerScoreWeights.Queue = 0.7
		cfg.Gateway.OpenAIWS.SchedulerScoreWeights.ErrorRate = 0.8
		cfg.Gateway.OpenAIWS.SchedulerScoreWeights.TTFT = 0.5
		return &OpenAIGatewayService{
			accountRepo:      schedulerTestOpenAIAccountRepo{accounts: baseAccounts},
			cache:            &schedulerTestGatewayCache{},
			cfg:              cfg,
			rateLimitService: newOpenAIAdvancedSchedulerRateLimitService("true"),
			concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{
				loadMap:        loadMap,
				acquireResults: acquireMap,
			}),
		}
	}

	t.Run("high-load free tier still beats idle lower-priority paid tier when slots available", func(t *testing.T) {
		svc := newSvc(7, map[int64]*AccountLoadInfo{
			301: {AccountID: 301, LoadRate: 80},
			302: {AccountID: 302, LoadRate: 80},
			303: {AccountID: 303, LoadRate: 80},
			139: {AccountID: 139, LoadRate: 0},
		}, map[int64]bool{301: true, 302: true, 303: true, 139: true})

		sel, _, err := svc.SelectAccountWithScheduler(ctx, &groupID, "", "sess-free-available", "gpt-6-sol", nil, OpenAIUpstreamTransportAny, false)
		require.NoError(t, err)
		require.NotNil(t, sel)
		require.NotEqual(t, int64(139), sel.Account.ID)
		if sel.ReleaseFunc != nil {
			sel.ReleaseFunc()
		}
	})

	t.Run("overflows within remaining top-tier accounts beyond topK before paid tier", func(t *testing.T) {
		svc := newSvc(2, map[int64]*AccountLoadInfo{
			301: {AccountID: 301, LoadRate: 10},
			302: {AccountID: 302, LoadRate: 20},
			303: {AccountID: 303, LoadRate: 60},
			139: {AccountID: 139, LoadRate: 0},
		}, map[int64]bool{
			301: false,
			302: false,
			303: true,
			139: true,
		})

		sel, _, err := svc.SelectAccountWithScheduler(ctx, &groupID, "", "sess-top-overflow", "gpt-6-sol", nil, OpenAIUpstreamTransportAny, false)
		require.NoError(t, err)
		require.NotNil(t, sel)
		require.Equal(t, int64(303), sel.Account.ID, "must acquire remaining priority=1 account #303 before stepping down to priority=50 #139")
		if sel.ReleaseFunc != nil {
			sel.ReleaseFunc()
		}
	})

	t.Run("falls back to paid tier when all top-tier accounts are slot-full", func(t *testing.T) {
		svc := newSvc(7, map[int64]*AccountLoadInfo{
			301: {AccountID: 301, LoadRate: 95},
			302: {AccountID: 302, LoadRate: 95},
			303: {AccountID: 303, LoadRate: 95},
			139: {AccountID: 139, LoadRate: 0},
		}, map[int64]bool{
			301: false,
			302: false,
			303: false,
			139: true,
		})

		sel, _, err := svc.SelectAccountWithScheduler(ctx, &groupID, "", "sess-all-top-full", "gpt-6-sol", nil, OpenAIUpstreamTransportAny, false)
		require.NoError(t, err)
		require.NotNil(t, sel)
		require.Equal(t, int64(139), sel.Account.ID, "must seamlessly fail over to priority=50 #139 when all priority=1 slots are full")
		if sel.ReleaseFunc != nil {
			sel.ReleaseFunc()
		}
	})
}

func TestBuildOpenAISelectionOrder_AllTopTierSaturatedPromotesHealthyFallbackTier(t *testing.T) {
	resetOpenAISatCache()
	defer resetOpenAISatCache()

	cfg := &config.Config{}
	cfg.Gateway.OpenAIWS.LBTopK = 7
	cfg.Gateway.OpenAIWS.SchedulerScoreWeights.Priority = 1
	cfg.Gateway.OpenAIWS.SchedulerScoreWeights.Load = 1
	svc := &OpenAIGatewayService{cfg: cfg}
	svc.SetOpenAISaturationCounter(&fakeSaturationCache{counts: map[int64]int64{
		282: saturationThreshold,
		652: saturationThreshold,
	}})
	scheduler := &defaultOpenAIAccountScheduler{service: svc}

	oauthA := officialOpenAIOAuthAccount(282)
	oauthA.Priority = 1
	oauthB := officialOpenAIOAuthAccount(652)
	oauthB.Priority = 1
	fallback139 := &Account{
		ID: 139, Platform: PlatformNewAPI, Type: AccountTypeAPIKey,
		Status: StatusActive, Schedulable: true, Concurrency: 300, Priority: 50,
	}

	plan := scheduler.buildOpenAIAccountLoadPlan(context.Background(), OpenAIAccountScheduleRequest{
		RequestedModel: "gpt-6.3-astra",
	}, []*Account{oauthA, oauthB, fallback139}, map[int64]*AccountLoadInfo{
		282: {AccountID: 282, LoadRate: 0},
		652: {AccountID: 652, LoadRate: 0},
		139: {AccountID: 139, LoadRate: 0},
	})
	require.Len(t, plan.selectionOrder, 3,
		"saturated OAuth candidates must remain behind healthy fallback as soft tail fallbacks rather than being dropped")
	require.Equal(t, int64(139), plan.selectionOrder[0].account.ID,
		"when all priority=1 accounts are saturated, healthy priority=50 fallback must promote immediately")
}

func TestBuildOpenAISelectionOrder_PriorityTierNilSafety(t *testing.T) {
	// Direct unit construction without loadInfo must not panic on tie-break, and
	// nil account pointers must safely decline tiered handling.
	ordered, handled := tkBuildOpenAIPriorityTieredSelectionOrder([]openAIAccountCandidateScore{
		{account: &Account{ID: 1, Priority: 1}, score: 2.0},
		{account: &Account{ID: 2, Priority: 1}, score: 2.0},
		{account: &Account{ID: 139, Priority: 50}, score: 3.0},
	}, OpenAIAccountScheduleRequest{SessionHash: "nil-loadinfo"}, openAIAccountLoadPlan{topK: 7})
	require.True(t, handled)
	require.Len(t, ordered, 3)
	require.Equal(t, int64(139), ordered[2].account.ID)

	_, nilAccountHandled := tkBuildOpenAIPriorityTieredSelectionOrder([]openAIAccountCandidateScore{
		{account: nil, priority: 1},
		{account: &Account{ID: 139, Priority: 50}, priority: 50},
	}, OpenAIAccountScheduleRequest{}, openAIAccountLoadPlan{topK: 7})
	require.False(t, nilAccountHandled)
}

func TestIsTokenseaRelayBaseURL_CoversRegionalSubdomainsAndRejectsLookalikes(t *testing.T) {
	trueURLs := []string{
		"https://agent.tokensea.ai",
		"https://agent.tokensea.ai/",
		"https://agent.tokensea.ai/v1",
		"https://agent.tokensea.ai/v1/",
		"https://us-east.tokensea.ai",
		"https://us-east.tokensea.ai/v1",
		"https://tokensea.ai",
	}
	for _, raw := range trueURLs {
		require.True(t, isTokenseaRelayBaseURL(raw), "expected %q to match tokensea relay", raw)
	}

	falseURLs := []string{
		"",
		"http://agent.tokensea.ai",
		"https://.tokensea.ai",
		"https://evil-tokensea.ai",
		"https://tokensea.ai.evil.example",
		"https://agent.tokensea.ai/v2",
		"https://agent.tokensea.ai?foo=bar",
		"https://api.cloudwise.ai/api",
	}
	for _, raw := range falseURLs {
		require.False(t, isTokenseaRelayBaseURL(raw), "expected %q NOT to match tokensea relay", raw)
	}

	regional := &Account{
		ID:          657,
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"base_url": "https://us-east.tokensea.ai"},
	}
	body := []byte(`{"model":"claude-fable-5","context_management":{"edits":[{"type":"clear_thinking_20251015"}]},"system":[{"type":"text","text":"sys","cache_control":{"type":"ephemeral","scope":"org"}}],"messages":[{"role":"user","content":"hi"}],"max_tokens":32}`)
	stripped := tkStripTokenseaCacheControlScope(regional, tkStripTokenseaContextManagement(regional, body))
	require.False(t, gjson.GetBytes(stripped, "context_management").Exists())
	require.False(t, gjson.GetBytes(stripped, "system.0.cache_control.scope").Exists())
	require.Equal(t, "ephemeral", gjson.GetBytes(stripped, "system.0.cache_control.type").String())
}

func TestCandidatePreferenceRank_MatchesRegionalAndNonHardcodedTokenseaAccounts(t *testing.T) {
	key := &APIKey{RoutingPreference: RoutingPreferenceTokenseaFirst}

	fable657 := &Account{
		ID:          657,
		Platform:    PlatformNewAPI,
		Credentials: map[string]any{"base_url": "https://agent.tokensea.ai"},
	}
	regional259 := &Account{
		ID:          259,
		Platform:    PlatformNewAPI,
		Credentials: map[string]any{"base_url": "https://us-east.tokensea.ai"},
	}
	otherNewAPI := &Account{
		ID:          219,
		Platform:    PlatformNewAPI,
		Credentials: map[string]any{"base_url": "https://api.cloudwise.ai/api"},
	}

	require.Equal(t, 0, candidatePreferenceRank(key, fable657, "claude-fable-5"))
	require.Equal(t, 0, candidatePreferenceRank(key, regional259, "claude-opus-5"))
	require.Equal(t, 0, candidatePreferenceRank(key, &Account{ID: 136, Platform: PlatformNewAPI}, "claude-sonnet-4-6"))
	require.Equal(t, 0, candidatePreferenceRank(key, &Account{ID: 218, Platform: PlatformNewAPI}, "claude-fable-5"))
	require.Equal(t, 1, candidatePreferenceRank(key, otherNewAPI, "claude-opus-5"))
}
