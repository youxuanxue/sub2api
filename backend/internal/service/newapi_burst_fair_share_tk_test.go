//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func resetNewAPIBurstFairShareStateForTest() {
	tkCandidateNewAPIBurstFairShareCache.Store((*tkOptOutFlagCacheEntry)(nil))
	tkGlobalNewAPIBurstRateTracker.mu.Lock()
	clear(tkGlobalNewAPIBurstRateTracker.users)
	tkGlobalNewAPIBurstRateTracker.mu.Unlock()
}

func TestNewAPIBurstPartition_Reserves20PercentInteractiveBuffer(t *testing.T) {
	ids := make([]int64, 0, 20)
	for i := int64(100); i < 120; i++ {
		ids = append(ids, i)
	}
	part := tkComputeNewAPIBurstPartition(ids, 42)
	require.NotNil(t, part)

	counts := map[int]int{}
	for _, id := range ids {
		counts[part.tier(id)]++
	}
	require.Equal(t, 4, counts[tkNewAPIBurstTierReserve], "20% of 20 accounts = 4 reserved")
	require.Equal(t, 16, counts[tkNewAPIBurstTierPrimaryShard]+counts[tkNewAPIBurstTierSecondary])
	require.GreaterOrEqual(t, counts[tkNewAPIBurstTierPrimaryShard], tkNewAPIBurstFairShareMinShardSize)

	// Small pools (<8) bypass fencing entirely.
	require.Nil(t, tkComputeNewAPIBurstPartition(ids[:7], 42))
}

func TestNewAPIBurstBand_BurstCallerAvoidsReserveBandWithFailOpen(t *testing.T) {
	resetNewAPIBurstFairShareStateForTest()
	t.Cleanup(resetNewAPIBurstFairShareStateForTest)

	now := time.Now()
	pool := make([]*candidateExecutionPath, 0, 10)
	loads := make(map[int64]*AccountLoadInfo, 10)
	ids := make([]int64, 0, 10)
	for i := int64(1); i <= 10; i++ {
		acc := &Account{ID: i, Platform: PlatformNewAPI, Status: StatusActive, Schedulable: true, Concurrency: 5, Priority: 1}
		pool = append(pool, &candidateExecutionPath{account: acc})
		loads[i] = &AccountLoadInfo{CurrentConcurrency: 0}
		ids = append(ids, i)
	}

	part := tkComputeNewAPIBurstPartition(ids, 77)
	require.NotNil(t, part)

	// Trigger burst threshold for user 77.
	isBurst := false
	for i := 0; i < tkNewAPIBurstFairShareMinReqPer60s; i++ {
		isBurst = tkObserveAndIsNewAPIBurstCaller(77, true, now)
	}
	require.True(t, isBurst)

	tkOrderNewAPIBand(pool, loads, 0, 77, true)

	// The last 2 entries (20% of 10 = 2) must be the reserved interactive buffer accounts.
	for i := 0; i < 8; i++ {
		require.Less(t, part.tier(pool[i].account.ID), tkNewAPIBurstTierReserve)
	}
	for i := 8; i < 10; i++ {
		require.Equal(t, tkNewAPIBurstTierReserve, part.tier(pool[i].account.ID))
	}

	// Kill-switch test.
	svc := &SettingService{settingRepo: &settingRepoStubForLBTest{values: map[string]string{
		SettingKeyCandidateNewAPIBurstFairShareEnabled: "false",
	}}}
	require.False(t, svc.IsCandidateNewAPIBurstFairShareEnabled(context.Background()))
}
