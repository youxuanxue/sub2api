//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCandidateNewAPIIdleLRUAndSpillover(t *testing.T) {
	t0 := time.Unix(1800000000, 0)
	tOld := t0.Add(-60 * time.Second)
	tNew := t0.Add(-5 * time.Second)

	accSticky := &Account{ID: 1, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 1, Concurrency: 5, LastUsedAt: &tNew}
	accIdleOld := &Account{ID: 2, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 1, Concurrency: 5, LastUsedAt: &tOld}
	accIdleNil := &Account{ID: 3, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 1, Concurrency: 5, LastUsedAt: nil}

	// Single-stream coding (inFlight=1 on sticky, 20% < 40%) keeps sticky affinity for Prompt Cache.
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
	r := &CandidateRequest{key: &APIKey{ID: 10}}
	r.tkOrderNewAPIPoolByIdleAndLRU(context.Background(), pool, loads, nil, nil)
	require.Equal(t, int64(1), pool[0].account.ID, "single-stream NewAPI session must stay sticky")
	require.Equal(t, int64(3), pool[1].account.ID, "never-used peer precedes older peer")
	require.Equal(t, int64(2), pool[2].account.ID)

	// Burst on Volcengine concurrency=5 (inFlight=2 -> 40% >= 40%) spills onto idle/LRU peers.
	loads[1].CurrentConcurrency = 2
	r.tkOrderNewAPIPoolByIdleAndLRU(context.Background(), pool, loads, nil, nil)
	require.Equal(t, int64(3), pool[0].account.ID, "burst must spill to idle never-used peer first")
	require.Equal(t, int64(2), pool[1].account.ID)
	require.Equal(t, int64(1), pool[2].account.ID)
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
	require.Equal(t, int64(12), pool[0].account.ID, "lower ratio + older LRU must go first")
	require.Equal(t, int64(11), pool[1].account.ID)
	require.Equal(t, int64(10), pool[2].account.ID)
}

func TestCandidateNewAPIHighCapacityRelayDoesNotSpillStickyEarly(t *testing.T) {
	accRelay := &Account{ID: 20, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 1, Concurrency: 1000}
	accPeer := &Account{ID: 21, Platform: PlatformNewAPI, Type: AccountTypeAPIKey, Priority: 1, Concurrency: 1000}

	pool := []*candidateExecutionPath{
		{account: accRelay, sticky: true, model: "deepseek-v4.1-flash"},
		{account: accPeer, model: "deepseek-v4.1-flash"},
	}
	loads := map[int64]*AccountLoadInfo{
		20: {CurrentConcurrency: 5},
		21: {CurrentConcurrency: 0},
	}
	r := &CandidateRequest{key: &APIKey{ID: 10}}
	r.tkOrderNewAPIPoolByIdleAndLRU(context.Background(), pool, loads, nil, nil)
	require.Equal(t, int64(20), pool[0].account.ID, "high-capacity relay at 0.5% load must remain sticky")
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
	require.Equal(t, int64(30), pool[0].account.ID, "priority=1 primary pool must stay ahead of priority=5 backup pool")
	require.Equal(t, int64(31), pool[1].account.ID)
}

func TestCandidateNewAPIKillSwitchDisablesReordering(t *testing.T) {
	orig := tkCandidateNewAPIIdleLRUCache.Load()
	t.Cleanup(func() {
		if orig == nil {
			tkCandidateNewAPIIdleLRUCache.Store(&tkOptOutFlagCacheEntry{})
			return
		}
		tkCandidateNewAPIIdleLRUCache.Store(orig)
	})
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
	r := &CandidateRequest{
		key: &APIKey{ID: 10},
		resolver: &UniversalRoutingResolver{
			candidateGateway: &GatewayService{
				settingService: &SettingService{},
			},
		},
	}
	// Verify cached kill-switch directly via tkReadOptOutFlag cache entry.
	require.False(t, tkCandidateNewAPIIdleLRUCache.Load().(*tkOptOutFlagCacheEntry).enabled)
	// Also test with nil settingRepo fallback vs explicit disabled cache using SettingService helper.
	sWithRepo := &SettingService{settingRepo: &settingRepoStubForLBTest{}}
	r.resolver.candidateGateway.settingService = sWithRepo
	r.tkOrderNewAPIPoolByIdleAndLRU(context.Background(), pool, loads, nil, nil)
	require.Equal(t, int64(40), pool[0].account.ID, "kill-switch must preserve input order")
}

type settingRepoStubForLBTest struct {
	SettingRepository
}

func (settingRepoStubForLBTest) GetValue(context.Context, string) (string, error) {
	return "false", nil
}
