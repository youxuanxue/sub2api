package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

type burstFenceSettingRepoStub struct {
	SettingRepository
	values map[string]string
}

func (s *burstFenceSettingRepoStub) GetValue(_ context.Context, key string) (string, error) {
	if s == nil || s.values == nil {
		return "", ErrSettingNotFound
	}
	v, ok := s.values[key]
	if !ok {
		return "", ErrSettingNotFound
	}
	return v, nil
}

func buildSchedulerOpenAIOAuthPool23(now time.Time) ([]*Account, map[int64]*AccountLoadInfo) {
	accounts := make([]*Account, 0, 24)
	loads := make(map[int64]*AccountLoadInfo, 24)
	for i := int64(1); i <= 23; i++ {
		last := now.Add(-time.Duration(i) * time.Minute)
		acc := &Account{
			ID:          1000 + i,
			Name:        "oauth",
			Platform:    PlatformOpenAI,
			Type:        AccountTypeOAuth,
			Status:      StatusActive,
			Schedulable: true,
			Concurrency: 12,
			Priority:    1,
			LastUsedAt:  &last,
		}
		accounts = append(accounts, acc)
		loads[acc.ID] = &AccountLoadInfo{AccountID: acc.ID, CurrentConcurrency: 0}
	}
	fallback139 := &Account{
		ID:          139,
		Name:        "tokensea-fallback",
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		Concurrency: 300,
		Priority:    50,
	}
	accounts = append(accounts, fallback139)
	loads[139] = &AccountLoadInfo{AccountID: 139, CurrentConcurrency: 0}
	return accounts, loads
}

func TestOpenAIOAuthBurstPartition_SplitsLargePoolsAndSkipsSmallPools(t *testing.T) {
	small := []int64{1, 2, 3, 4, 5, 6, 7}
	require.Nil(t, tkComputeOpenAIOAuthBurstPartition(small, 31))

	ids := make([]int64, 0, 23)
	for i := int64(1001); i <= 1023; i++ {
		ids = append(ids, i)
	}
	p := tkComputeOpenAIOAuthBurstPartition(ids, 31)
	require.NotNil(t, p)

	var shardCount, secondaryCount, reserveCount int
	for _, id := range ids {
		switch p.tier(id) {
		case tkOpenAIBurstTierPrimaryShard:
			shardCount++
		case tkOpenAIBurstTierSecondary:
			secondaryCount++
		case tkOpenAIBurstTierReserve:
			reserveCount++
		}
	}
	require.Equal(t, 6, reserveCount, "23-account pool must reserve 25%% (6 accounts) for interactive callers")
	require.Equal(t, 17, shardCount+secondaryCount)
	require.GreaterOrEqual(t, shardCount, 8)
}

func TestOpenAIBurstRateTracker_SlidingWindowAndBoundedRetries(t *testing.T) {
	tracker := &tkOpenAIBurstRateTracker{users: make(map[int64]*tkOpenAIUserBurstWindow)}
	base := time.Unix(1700000010, 0)

	for i := 1; i < tkOpenAIBurstFairShareMinReqPer60s; i++ {
		require.False(t, tracker.observeAndCheck(31, true, base))
	}
	// Retry (observe=false) must not increment past threshold.
	require.False(t, tracker.observeAndCheck(31, false, base))
	// 45th request triggers burst fence across 30s bucket boundary.
	require.True(t, tracker.observeAndCheck(31, true, base.Add(30*time.Second)))
	// Other interactive user remains completely unfenced.
	require.False(t, tracker.observeAndCheck(16, true, base.Add(31*time.Second)))
	// Window decays cleanly after >60s idle.
	require.False(t, tracker.observeAndCheck(31, true, base.Add(120*time.Second)))
}

func TestOpenAIAccountScheduler_BurstFenceProtectsReserveAndFailsOpenBeforePaid139(t *testing.T) {
	resetOpenAIOAuthBurstFairShareStateForTest()
	defer resetOpenAIOAuthBurstFairShareStateForTest()

	now := time.Now()
	accounts, loads := buildSchedulerOpenAIOAuthPool23(now)
	cfg := &config.Config{}
	cfg.Gateway.OpenAIWS.LBTopK = 7
	cfg.Gateway.OpenAIWS.SchedulerScoreWeights.Priority = 0.4
	cfg.Gateway.OpenAIWS.SchedulerScoreWeights.Load = 1.0
	cfg.Gateway.OpenAIWS.SchedulerScoreWeights.Queue = 0.7
	cfg.Gateway.OpenAIWS.SchedulerScoreWeights.ErrorRate = 0.8
	cfg.Gateway.OpenAIWS.SchedulerScoreWeights.TTFT = 0.5

	svc := &OpenAIGatewayService{
		cfg:            cfg,
		settingService: NewSettingService(&burstFenceSettingRepoStub{}, cfg),
	}
	scheduler := &defaultOpenAIAccountScheduler{service: svc}

	allOAuthIDs := make([]int64, 0, 23)
	for _, acc := range accounts[:23] {
		allOAuthIDs = append(allOAuthIDs, acc.ID)
	}
	partition := tkComputeOpenAIOAuthBurstPartition(allOAuthIDs, 31)
	require.NotNil(t, partition)

	// Drive user_id=31 across burst threshold via context identity fallback.
	burstCtx := context.WithValue(context.Background(), ctxkey.UserID, int64(31))
	for i := 0; i < tkOpenAIBurstFairShareMinReqPer60s; i++ {
		_ = scheduler.tkResolveOpenAIBurstFence(burstCtx, OpenAIAccountScheduleRequest{
			UserID: tkOpenAIRequestUserID(burstCtx),
		})
	}

	plan := scheduler.buildOpenAIAccountLoadPlan(burstCtx, OpenAIAccountScheduleRequest{
		UserID:         31,
		RequestedModel: "gpt-6-luna",
	}, accounts, loads)
	require.Len(t, plan.selectionOrder, 24)

	// First 17 candidates must be Burst Subset (tiers 0..1), followed by 6 Reserve (tier 2), then #139 (priority=50).
	for i := 0; i < 17; i++ {
		tier := partition.tier(plan.selectionOrder[i].account.ID)
		require.NotEqual(t, tkOpenAIBurstTierReserve, tier, "position %d (%d) leaked into interactive Reserve Band", i, plan.selectionOrder[i].account.ID)
	}
	for i := 17; i < 23; i++ {
		tier := partition.tier(plan.selectionOrder[i].account.ID)
		require.Equal(t, tkOpenAIBurstTierReserve, tier, "position %d (%d) must be Fail-Open Reserve Band ahead of paid #139", i, plan.selectionOrder[i].account.ID)
	}
	require.Equal(t, int64(139), plan.selectionOrder[23].account.ID, "paid fallback #139 must stay strictly last")

	// Soft sticky pointing at a Reserve account must still move behind Burst Subset once bursting,
	// whereas soft sticky inside Burst Subset keeps slot 0.
	var reserveID, secondaryID int64
	for _, id := range allOAuthIDs {
		if partition.tier(id) == tkOpenAIBurstTierReserve && reserveID == 0 {
			reserveID = id
		}
		if partition.tier(id) == tkOpenAIBurstTierSecondary && secondaryID == 0 {
			secondaryID = id
		}
	}
	planStickyReserve := scheduler.buildOpenAIAccountLoadPlan(burstCtx, OpenAIAccountScheduleRequest{
		UserID:          31,
		RequestedModel:  "gpt-6-luna",
		StickyWeighted:  true,
		StickyAccountID: reserveID,
	}, accounts, loads)
	require.NotEqual(t, tkOpenAIBurstTierReserve, partition.tier(planStickyReserve.selectionOrder[0].account.ID))

	planStickyBurst := scheduler.buildOpenAIAccountLoadPlan(burstCtx, OpenAIAccountScheduleRequest{
		UserID:          31,
		RequestedModel:  "gpt-6-luna",
		StickyWeighted:  true,
		StickyAccountID: secondaryID,
	}, accounts, loads)
	require.Equal(t, secondaryID, planStickyBurst.selectionOrder[0].account.ID)

	// Runtime kill-switch disables burst fencing without restart.
	resetOpenAIOAuthBurstFairShareStateForTest()
	svc.settingService = NewSettingService(&burstFenceSettingRepoStub{
		values: map[string]string{
			SettingKeyCandidateOpenAIOAuthBurstFairShareEnabled: "false",
		},
	}, cfg)
	for i := 0; i < tkOpenAIBurstFairShareMinReqPer60s+5; i++ {
		require.False(t, scheduler.tkResolveOpenAIBurstFence(burstCtx, OpenAIAccountScheduleRequest{UserID: 31}))
	}
}
