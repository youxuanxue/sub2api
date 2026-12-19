//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type settingRepoStubForLBTest struct {
	SettingRepository
	values map[string]string
}

func (s *settingRepoStubForLBTest) GetValue(_ context.Context, key string) (string, error) {
	return s.values[key], nil
}

func resetNewAPILBCaches(t *testing.T) {
	t.Helper()
	origEnabled := tkCandidateNewAPIIdleLRUCache.Load()
	origRatio := tkCandidateNewAPISpillRatioCache.Load()
	t.Cleanup(func() {
		if origEnabled == nil {
			tkCandidateNewAPIIdleLRUCache.Store(&tkOptOutFlagCacheEntry{})
		} else {
			tkCandidateNewAPIIdleLRUCache.Store(origEnabled)
		}
		if origRatio == nil {
			tkCandidateNewAPISpillRatioCache.Store(&tkFloatCacheEntry{})
		} else {
			tkCandidateNewAPISpillRatioCache.Store(origRatio)
		}
	})
}

func TestCandidateNewAPIDefaultKeepsStickyAndBalancesPeers(t *testing.T) {
	t0 := time.Unix(1800000000, 0)
	tOld := t0.Add(-60 * time.Second)
	tNew := t0.Add(-5 * time.Second)

	accSticky := &Account{ID: 1, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 1, Concurrency: 5, LastUsedAt: &tNew}
	accIdleOld := &Account{ID: 2, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 1, Concurrency: 5, LastUsedAt: &tOld}
	accIdleNil := &Account{ID: 3, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 1, Concurrency: 5, LastUsedAt: nil}

	// Default spillRatio=0 preserves sticky even at 2/5, while ordering non-sticky peers by load ratio then LRU.
	pool := []*candidateExecutionPath{
		{account: accSticky, sticky: true, model: "deepseek-v4.1-flash"},
		{account: accIdleOld, model: "deepseek-v4.1-flash"},
		{account: accIdleNil, model: "deepseek-v4.1-flash"},
	}
	loads := map[int64]*AccountLoadInfo{
		1: {CurrentConcurrency: 2},
		2: {CurrentConcurrency: 0},
		3: {CurrentConcurrency: 0},
	}
	r := &CandidateRequest{key: &APIKey{ID: 10}}
	r.tkOrderNewAPIPoolByIdleAndLRU(context.Background(), pool, loads, nil, nil)
	require.Equal(t, int64(1), pool[0].account.ID, "default spillRatio=0 must keep sticky pinned")
	require.Equal(t, int64(3), pool[1].account.ID, "never-used peer precedes older peer")
	require.Equal(t, int64(2), pool[2].account.ID)
}

func TestCandidateNewAPIOptInStickySpillover(t *testing.T) {
	resetNewAPILBCaches(t)
	tkCandidateNewAPISpillRatioCache.Store(&tkFloatCacheEntry{})

	t0 := time.Unix(1800000000, 0)
	tOld := t0.Add(-60 * time.Second)
	tNew := t0.Add(-5 * time.Second)

	accSticky := &Account{ID: 1, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 1, Concurrency: 5, LastUsedAt: &tNew}
	accIdleOld := &Account{ID: 2, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 1, Concurrency: 5, LastUsedAt: &tOld}
	accIdleNil := &Account{ID: 3, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 1, Concurrency: 5, LastUsedAt: nil}

	repo := &settingRepoStubForLBTest{values: map[string]string{
		SettingKeyCandidateNewAPIStickySpillRatio: "0.40",
	}}
	r := &CandidateRequest{
		key: &APIKey{ID: 10},
		resolver: &UniversalRoutingResolver{
			candidateGateway: &GatewayService{
				settingService: &SettingService{settingRepo: repo},
			},
		},
	}

	// Single-stream (1/5 = 20% < 40%) stays sticky.
	pool := []*candidateExecutionPath{
		{account: accSticky, sticky: true, model: "deepseek-v4.1-flash"},
		{account: accIdleOld, model: "deepseek-v4.1-flash"},
		{account: accIdleNil, model: "deepseek-v4.1-flash"},
	}
	loads := map[int64]*AccountLoadInfo{
		1: {CurrentConcurrency: 1},
		2: {CurrentConcurrency: 0},
		3: {CurrentConcurrency: 0},
	}
	r.tkOrderNewAPIPoolByIdleAndLRU(context.Background(), pool, loads, nil, nil)
	require.Equal(t, int64(1), pool[0].account.ID)

	// Burst (2/5 = 40% >= 40%) spills onto idle never-used peer.
	loads[1].CurrentConcurrency = 2
	r.tkOrderNewAPIPoolByIdleAndLRU(context.Background(), pool, loads, nil, nil)
	require.Equal(t, int64(3), pool[0].account.ID)
	require.Equal(t, int64(2), pool[1].account.ID)
	require.Equal(t, int64(1), pool[2].account.ID)

	// High-capacity relay (5/1000 = 0.5% < 40%) stays sticky even with opt-in spillover enabled.
	relayPool := []*candidateExecutionPath{
		{account: &Account{ID: 20, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 1, Concurrency: 1000}, sticky: true, model: "deepseek-v4.1-flash"},
		{account: &Account{ID: 21, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 1, Concurrency: 1000}, model: "deepseek-v4.1-flash"},
	}
	relayLoads := map[int64]*AccountLoadInfo{
		20: {CurrentConcurrency: 5},
		21: {CurrentConcurrency: 0},
	}
	r.tkOrderNewAPIPoolByIdleAndLRU(context.Background(), relayPool, relayLoads, nil, nil)
	require.Equal(t, int64(20), relayPool[0].account.ID)
}

func TestCandidateNewAPIStatelessOrdersByLoadRatioThenLRU(t *testing.T) {
	t0 := time.Unix(1800000000, 0)
	tOld := t0.Add(-60 * time.Second)
	tNew := t0.Add(-5 * time.Second)

	accBusy := &Account{ID: 10, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 1, Concurrency: 5, LastUsedAt: &tOld}
	accWarmNew := &Account{ID: 11, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 1, Concurrency: 5, LastUsedAt: &tNew}
	accWarmOld := &Account{ID: 12, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 1, Concurrency: 5, LastUsedAt: &tOld}

	pool := []*candidateExecutionPath{
		{account: accBusy, model: "deepseek-v4.1-flash"},
		{account: accWarmNew, model: "deepseek-v4.1-flash"},
		{account: accWarmOld, model: "deepseek-v4.1-flash"},
	}
	loads := map[int64]*AccountLoadInfo{
		10: {CurrentConcurrency: 3},
		11: {CurrentConcurrency: 1},
		12: {CurrentConcurrency: 1},
	}
	r := &CandidateRequest{key: &APIKey{ID: 10}}
	r.tkOrderNewAPIPoolByIdleAndLRU(context.Background(), pool, loads, nil, nil)
	require.Equal(t, int64(12), pool[0].account.ID)
	require.Equal(t, int64(11), pool[1].account.ID)
	require.Equal(t, int64(10), pool[2].account.ID)
}

func TestCandidateNewAPIPreservesPriorityBands(t *testing.T) {
	accPrio1Busy := &Account{ID: 30, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 1, Concurrency: 5}
	accPrio5Idle := &Account{ID: 31, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 5, Concurrency: 5}

	pool := []*candidateExecutionPath{
		{account: accPrio1Busy, model: "deepseek-v4.1-flash"},
		{account: accPrio5Idle, model: "deepseek-v4.1-flash"},
	}
	loads := map[int64]*AccountLoadInfo{
		30: {CurrentConcurrency: 4},
		31: {CurrentConcurrency: 0},
	}
	r := &CandidateRequest{key: &APIKey{ID: 10}}
	r.tkOrderNewAPIPoolByIdleAndLRU(context.Background(), pool, loads, nil, nil)
	require.Equal(t, int64(30), pool[0].account.ID)
	require.Equal(t, int64(31), pool[1].account.ID)
}

func TestCandidateNewAPIKillSwitchDisablesReordering(t *testing.T) {
	resetNewAPILBCaches(t)
	tkCandidateNewAPIIdleLRUCache.Store(&tkOptOutFlagCacheEntry{
		enabled:   false,
		expiresAt: time.Now().Add(time.Minute).UnixNano(),
	})

	accBusy := &Account{ID: 40, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 1, Concurrency: 5}
	accIdle := &Account{ID: 41, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 1, Concurrency: 5}
	pool := []*candidateExecutionPath{
		{account: accBusy, model: "deepseek-v4.1-flash"},
		{account: accIdle, model: "deepseek-v4.1-flash"},
	}
	loads := map[int64]*AccountLoadInfo{
		40: {CurrentConcurrency: 4},
		41: {CurrentConcurrency: 0},
	}
	repo := &settingRepoStubForLBTest{values: map[string]string{
		SettingKeyCandidateNewAPIIdleLRUEnabled: "false",
	}}
	r := &CandidateRequest{
		key: &APIKey{ID: 10},
		resolver: &UniversalRoutingResolver{
			candidateGateway: &GatewayService{
				settingService: &SettingService{settingRepo: repo},
			},
		},
	}
	r.tkOrderNewAPIPoolByIdleAndLRU(context.Background(), pool, loads, nil, nil)
	require.Equal(t, int64(40), pool[0].account.ID)
}
