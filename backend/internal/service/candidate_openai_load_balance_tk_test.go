//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	"github.com/stretchr/testify/require"
)

func resetCandidateOpenAIOAuthIdleLRUCacheForTest() {
	tkCandidateOpenAIOAuthIdleLRUCache.Store((*tkOptOutFlagCacheEntry)(nil))
	tkCandidateOpenAIOAuthKeyHomeAffinityCache.Store((*tkOptOutFlagCacheEntry)(nil))
}

func candidateOpenAIOAuthTestAccount(id int64, priority, concurrency int, lastUsed *time.Time, used7d float64, now time.Time) Account {
	a := *officialOpenAIOAuthAccount(id)
	a.Priority = priority
	a.Concurrency = concurrency
	a.GroupIDs = []int64{202}
	a.LastUsedAt = lastUsed
	a.Credentials["plan_type"] = "pro"
	a.Extra["privacy_mode"] = PrivacyModeTrainingOff
	if used7d >= 0 {
		a.Extra["codex_7d_used_percent"] = used7d
		a.Extra["codex_usage_updated_at"] = now.Format(time.RFC3339)
	}
	attachTestProtocolCapability(&a, protocolrouter.ProtocolResponses, protocolrouter.ProtocolChatCompletions)
	return a
}

func TestCandidateOpenAIOAuth_StatelessAndPost503PrefersIdleAndLeastRecentlyUsed(t *testing.T) {
	resetCandidateOpenAIOAuthIdleLRUCacheForTest()
	defer resetCandidateOpenAIOAuthIdleLRUCacheForTest()

	now := time.Now()
	tRecent := now.Add(-3 * time.Second)
	tOld := now.Add(-10 * time.Minute)

	// Four priority=1 free OAuth accounts + one priority=50 paid fallback (#139):
	// - #101: busy (8/20 concurrency), used 10m ago
	// - #102: idle (0/20 concurrency), used 3s ago
	// - #103: idle (0/20 concurrency), used 10m ago (LRU among used)
	// - #104: idle (0/20 concurrency), never used (LastUsedAt == nil -> highest LRU priority)
	// - #139: idle (0/300 concurrency), priority=50 paid fallback
	acc101 := candidateOpenAIOAuthTestAccount(101, 1, 20, &tOld, 10, now)
	acc102 := candidateOpenAIOAuthTestAccount(102, 1, 20, &tRecent, 5, now)
	acc103 := candidateOpenAIOAuthTestAccount(103, 1, 20, &tOld, 12, now)
	acc104 := candidateOpenAIOAuthTestAccount(104, 1, 20, nil, 15, now)
	paid139 := globalCandidateAccount(139, 50, 202)
	paid139.Platform = PlatformNewAPI
	paid139.Concurrency = 300
	paid139.Credentials["model_mapping"] = map[string]any{"gpt-6-sol": "gpt-6-sol"}
	attachTestProtocolCapability(&paid139, protocolrouter.ProtocolChatCompletions)

	group := grp(202, PlatformOpenAI, 1, false)
	r, _, key := globalCandidateFixture([]Group{group}, []Account{acc101, acc102, acc103, acc104, paid139})
	// Disable home-seat affinity so this test isolates pure idle/LRU ordering.
	r.candidateGateway.settingService = NewSettingService(
		&satSettingRepoStub{values: map[string]string{
			SettingKeyCandidateOpenAIOAuthKeyHomeAffinityEnabled: "false",
		}},
		&config.Config{},
	)
	loads := map[int64]*AccountLoadInfo{
		101: {AccountID: 101, CurrentConcurrency: 8},
		102: {AccountID: 102, CurrentConcurrency: 0},
		103: {AccountID: 103, CurrentConcurrency: 0},
		104: {AccountID: 104, CurrentConcurrency: 0},
		139: {AccountID: 139, CurrentConcurrency: 0},
	}
	r.candidateGateway.concurrencyService = NewConcurrencyService(schedulerTestConcurrencyCache{loadMap: loads})

	body := []byte(`{"model":"gpt-6-sol","messages":[{"role":"user","content":"stateless turn"}]}`)
	ctx, state, err := r.PrepareCandidateRequest(context.Background(), key, ShapeOpenAIChat, "/v1/chat/completions", "gpt-6-sol", body, "", "")
	require.NoError(t, err)
	require.False(t, state.hasSoftAffinity)

	// 1. Stateless request picks never-scheduled idle OAuth #104 deterministically across 16 shuffles.
	for range 16 {
		sel, selErr := state.selectAccount(ctx, candidateSelectOptions{acquire: true})
		require.NoError(t, selErr)
		require.Equal(t, int64(104), sel.Account.ID)
		sel.ReleaseFunc()
	}

	// 2. Post-503 failover excluding #104 picks least-recently-used idle OAuth #103 (10m ago) over #102 (3s ago) and busy #101.
	for range 16 {
		sel, selErr := state.selectAccount(ctx, candidateSelectOptions{
			acquire:  true,
			excluded: map[int64]struct{}{104: {}},
		})
		require.NoError(t, selErr)
		require.Equal(t, int64(103), sel.Account.ID)
		sel.ReleaseFunc()
	}

	// 3. Cool 7d quota (<70%) beats near-cap 7d quota (>=70%) when concurrency is equal.
	warm103 := acc103
	warm103.Extra = map[string]any{
		"privacy_mode":           PrivacyModeTrainingOff,
		"codex_7d_used_percent":  82.0,
		"codex_usage_updated_at": now.Format(time.RFC3339),
	}
	rWarm, _, keyWarm := globalCandidateFixture([]Group{group}, []Account{acc102, warm103})
	rWarm.candidateGateway.settingService = NewSettingService(
		&satSettingRepoStub{values: map[string]string{
			SettingKeyCandidateOpenAIOAuthKeyHomeAffinityEnabled: "false",
		}},
		&config.Config{},
	)
	rWarm.candidateGateway.concurrencyService = NewConcurrencyService(schedulerTestConcurrencyCache{
		loadMap: map[int64]*AccountLoadInfo{
			102: {AccountID: 102, CurrentConcurrency: 0},
			103: {AccountID: 103, CurrentConcurrency: 0},
		},
	})
	ctxWarm, stateWarm, err := rWarm.PrepareCandidateRequest(context.Background(), keyWarm, ShapeOpenAIChat, "/v1/chat/completions", "gpt-6-sol", body, "", "")
	require.NoError(t, err)
	selWarm, err := stateWarm.selectAccount(ctxWarm, candidateSelectOptions{acquire: true})
	require.NoError(t, err)
	require.Equal(t, int64(102), selWarm.Account.ID, "cool 5% 7d quota account must win over 82% warm account")
	selWarm.ReleaseFunc()
}

func TestCandidateOpenAIOAuth_StickyPreservedUnderNormalLoadAndSpillsOnBurst(t *testing.T) {
	resetCandidateOpenAIOAuthIdleLRUCacheForTest()
	defer resetCandidateOpenAIOAuthIdleLRUCacheForTest()

	now := time.Now()
	tRecent := now.Add(-2 * time.Second)
	tOld := now.Add(-15 * time.Minute)

	acc1 := candidateOpenAIOAuthTestAccount(201, 1, 20, &tRecent, 20, now)
	acc2 := candidateOpenAIOAuthTestAccount(202, 1, 20, &tRecent, 15, now)
	acc3 := candidateOpenAIOAuthTestAccount(203, 1, 20, &tOld, 5, now)
	paid139 := globalCandidateAccount(139, 50, 202)
	paid139.Platform = PlatformNewAPI
	paid139.Concurrency = 300
	paid139.Credentials["model_mapping"] = map[string]any{"gpt-6-sol": "gpt-6-sol"}
	attachTestProtocolCapability(&paid139, protocolrouter.ProtocolChatCompletions)

	group := grp(202, PlatformOpenAI, 1, false)
	r, _, key := globalCandidateFixture([]Group{group}, []Account{acc1, acc2, acc3, paid139})
	// Disable home-seat affinity so this test isolates pure sticky spill LRU ordering.
	r.candidateGateway.settingService = NewSettingService(
		&satSettingRepoStub{values: map[string]string{
			SettingKeyCandidateOpenAIOAuthKeyHomeAffinityEnabled: "false",
		}},
		&config.Config{},
	)
	cache := &candidateIdentityTestCache{}
	r.candidateGateway.cache = cache

	loads := map[int64]*AccountLoadInfo{
		201: {AccountID: 201, CurrentConcurrency: 2}, // Light load (2/20 = 10%, <4 streams) -> keep sticky!
		202: {AccountID: 202, CurrentConcurrency: 0},
		203: {AccountID: 203, CurrentConcurrency: 0},
		139: {AccountID: 139, CurrentConcurrency: 0},
	}
	r.candidateGateway.concurrencyService = NewConcurrencyService(schedulerTestConcurrencyCache{loadMap: loads})

	ctx, state := preparePromptCacheCandidate(t, r, key, "gpt-6-sol", "long shared prompt prefix", "turn 1", "burst-client-session")

	// 1. Normal sequential/light concurrency (2 in-flight on sticky #201): preserves Prompt Cache sticky affinity!
	for range 8 {
		require.NoError(t, cache.SetSessionAccountID(ctx, 0, state.session, 201, 0))
		if state.promptCacheSession != "" {
			require.NoError(t, cache.SetSessionAccountID(ctx, 0, state.promptCacheSession, 201, 0))
		}
		sel, err := state.selectAccount(ctx, candidateSelectOptions{acquire: true})
		require.NoError(t, err)
		require.Equal(t, int64(201), sel.Account.ID, "light load (<4 streams) must preserve sticky Prompt Cache affinity")
		sel.ReleaseFunc()
	}

	// 2. Bursty concurrency (5 in-flight on sticky #201 while #202 and #203 are idle at 0):
	// silently spills over to idle + LRU peer #203 (used 15m ago) before hammering #201 into 503,
	// and never touches paid fallback #139!
	loads[201].CurrentConcurrency = 5
	for range 8 {
		require.NoError(t, cache.SetSessionAccountID(ctx, 0, state.session, 201, 0))
		if state.promptCacheSession != "" {
			require.NoError(t, cache.SetSessionAccountID(ctx, 0, state.promptCacheSession, 201, 0))
		}
		sel, err := state.selectAccount(ctx, candidateSelectOptions{acquire: true})
		require.NoError(t, err)
		require.Equal(t, int64(203), sel.Account.ID, "bursty load (>=4 streams) must silently spill to idle LRU OAuth peer #203")
		sel.ReleaseFunc()
	}

	// 3. Hard continuation pin (previous_response_id) must NEVER spill away from owner #201.
	state.continuationAccountID = 201
	require.NoError(t, cache.SetSessionAccountID(ctx, 0, state.session, 201, 0))
	if state.promptCacheSession != "" {
		require.NoError(t, cache.SetSessionAccountID(ctx, 0, state.promptCacheSession, 201, 0))
	}
	selPin, err := state.selectAccount(ctx, candidateSelectOptions{acquire: true})
	require.NoError(t, err)
	require.Equal(t, int64(201), selPin.Account.ID, "hard continuation owner must never spill")
	selPin.ReleaseFunc()
	state.continuationAccountID = 0

	// 4. Runtime kill-switch (candidate_openai_oauth_idle_lru_enabled = "false") restores pure sticky behavior immediately.
	resetCandidateOpenAIOAuthIdleLRUCacheForTest()
	r.candidateGateway.settingService = NewSettingService(
		&satSettingRepoStub{values: map[string]string{
			SettingKeyCandidateOpenAIOAuthIdleLRUEnabled: "false",
		}},
		&config.Config{},
	)
	require.NoError(t, cache.SetSessionAccountID(ctx, 0, state.session, 201, 0))
	if state.promptCacheSession != "" {
		require.NoError(t, cache.SetSessionAccountID(ctx, 0, state.promptCacheSession, 201, 0))
	}
	selOff, err := state.selectAccount(ctx, candidateSelectOptions{acquire: true})
	require.NoError(t, err)
	require.Equal(t, int64(201), selOff.Account.ID, "opt-out setting must restore pure sticky behavior without restart")
	selOff.ReleaseFunc()
}

func TestCandidateOpenAIOAuth_BurstFenceProtectsReserveBandAndFailsOpen(t *testing.T) {
	resetCandidateOpenAIOAuthIdleLRUCacheForTest()
	resetOpenAIOAuthBurstFairShareStateForTest()
	defer resetCandidateOpenAIOAuthIdleLRUCacheForTest()
	defer resetOpenAIOAuthBurstFairShareStateForTest()

	now := time.Now()
	accounts := make([]Account, 0, 24)
	loads := make(map[int64]*AccountLoadInfo, 24)
	allOAuthIDs := make([]int64, 0, 23)
	for i := int64(1); i <= 23; i++ {
		last := now.Add(-time.Duration(i) * time.Minute)
		acc := candidateOpenAIOAuthTestAccount(1000+i, 1, 12, &last, float64(i%20), now)
		accounts = append(accounts, acc)
		loads[acc.ID] = &AccountLoadInfo{AccountID: acc.ID, CurrentConcurrency: 0}
		allOAuthIDs = append(allOAuthIDs, acc.ID)
	}
	paid139 := globalCandidateAccount(139, 50, 202)
	paid139.Platform = PlatformNewAPI
	paid139.Concurrency = 300
	paid139.Credentials["model_mapping"] = map[string]any{"gpt-6-luna": "gpt-6-luna"}
	attachTestProtocolCapability(&paid139, protocolrouter.ProtocolChatCompletions)
	accounts = append(accounts, paid139)
	loads[139] = &AccountLoadInfo{AccountID: 139, CurrentConcurrency: 0}

	group := grp(202, PlatformOpenAI, 1, false)
	r, _, burstKey := globalCandidateFixture([]Group{group}, accounts)
	burstKey.UserID = 31
	burstKey.ID = 3101
	interactiveKey := *burstKey
	interactiveKey.ID = 1601
	interactiveKey.UserID = 16
	r.candidateGateway.concurrencyService = NewConcurrencyService(schedulerTestConcurrencyCache{loadMap: loads})

	partition := tkComputeOpenAIOAuthBurstPartition(allOAuthIDs, burstKey.ID)
	require.NotNil(t, partition)

	body := []byte(`{"model":"gpt-6-luna","messages":[{"role":"user","content":"burst isolation test"}]}`)

	// 1. High-RPM burst caller (user_id=31) reaches >=45 requests in 60s and is strictly fenced
	// inside the 17-account Burst Subset; interactive Reserve Band (6 accounts) stays untouched.
	var lastReserveTouched int
	for i := 0; i < tkOpenAIBurstFairShareMinReqPer60s+15; i++ {
		ctx, state, err := r.PrepareCandidateRequest(context.Background(), burstKey, ShapeOpenAIChat, "/v1/chat/completions", "gpt-6-luna", body, "", "")
		require.NoError(t, err)
		sel, selErr := state.selectAccount(ctx, candidateSelectOptions{acquire: true})
		require.NoError(t, selErr)
		require.NotEqual(t, int64(139), sel.Account.ID, "burst caller must never spill onto paid #139 while OAuth slots exist")
		if i >= tkOpenAIBurstFairShareMinReqPer60s {
			tier := partition.tier(sel.Account.ID)
			if tier == tkOpenAIBurstTierReserve {
				lastReserveTouched++
			}
			require.Equal(t, tkOpenAIBurstTierPrimaryShard, tier, "fenced burst request must pack within user's primary burst shard while shard has free slots")
		}
		sel.ReleaseFunc()
	}
	require.Zero(t, lastReserveTouched, "reserve band must receive zero traffic after burst threshold activates")

	// 2. Interactive caller (user_id=16) gets clean priority=1 OAuth without touching #139,
	// even if Burst Subset accounts are busy with burst traffic.
	for _, id := range allOAuthIDs {
		if partition.tier(id) != tkOpenAIBurstTierReserve {
			loads[id].CurrentConcurrency = 8
		}
	}
	ctxInt, stateInt, err := r.PrepareCandidateRequest(context.Background(), &interactiveKey, ShapeOpenAIChat, "/v1/chat/completions", "gpt-6-luna", body, "", "")
	require.NoError(t, err)
	selInt, err := stateInt.selectAccount(ctxInt, candidateSelectOptions{acquire: true})
	require.NoError(t, err)
	require.Equal(t, tkOpenAIBurstTierReserve, partition.tier(selInt.Account.ID), "interactive caller must land on zero-load Reserve Band rather than busy Burst accounts or paid #139")
	selInt.ReleaseFunc()

	// 3. Fail-Open: if all 17 Burst Subset accounts are full (12/12), burst caller falls back
	// onto the Reserve Band OAuth accounts cleanly BEFORE paid fallback #139!
	for _, id := range allOAuthIDs {
		if partition.tier(id) != tkOpenAIBurstTierReserve {
			loads[id].CurrentConcurrency = 12
		}
	}
	ctxFailOpen, stateFailOpen, err := r.PrepareCandidateRequest(context.Background(), burstKey, ShapeOpenAIChat, "/v1/chat/completions", "gpt-6-luna", body, "", "")
	require.NoError(t, err)
	selFailOpen, err := stateFailOpen.selectAccount(ctxFailOpen, candidateSelectOptions{acquire: true})
	require.NoError(t, err)
	require.Equal(t, tkOpenAIBurstTierReserve, partition.tier(selFailOpen.Account.ID), "burst caller must Fail-Open to Reserve OAuth before paid #139")
	selFailOpen.ReleaseFunc()

	// 4. Reset burst subset concurrency: sticky session pointing at a Reserve account must still
	// move behind Burst Subset for a burst caller, unless hard continuationAccountID is set.
	for _, id := range allOAuthIDs {
		loads[id].CurrentConcurrency = 0
	}
	var reserveAccountID int64
	for _, id := range allOAuthIDs {
		if partition.tier(id) == tkOpenAIBurstTierReserve {
			reserveAccountID = id
			break
		}
	}
	cache := &candidateIdentityTestCache{}
	r.candidateGateway.cache = cache
	ctxSticky, stateSticky := preparePromptCacheCandidate(t, r, burstKey, "gpt-6-luna", "long shared prompt prefix", "turn 1", "burst-reserve-sticky")
	require.NoError(t, cache.SetSessionAccountID(ctxSticky, 0, stateSticky.session, reserveAccountID, 0))
	if stateSticky.promptCacheSession != "" {
		require.NoError(t, cache.SetSessionAccountID(ctxSticky, 0, stateSticky.promptCacheSession, reserveAccountID, 0))
	}
	selDemoted, err := stateSticky.selectAccount(ctxSticky, candidateSelectOptions{acquire: true})
	require.NoError(t, err)
	require.NotEqual(t, tkOpenAIBurstTierReserve, partition.tier(selDemoted.Account.ID), "reserve-pinned sticky session for burst caller must step back into Burst Subset")
	selDemoted.ReleaseFunc()
}

func TestCandidateOpenAIOAuth_KeyScopedBurstIsolationAndHomeSeatAffinity(t *testing.T) {
	resetCandidateOpenAIOAuthIdleLRUCacheForTest()
	resetOpenAIOAuthBurstFairShareStateForTest()
	defer resetCandidateOpenAIOAuthIdleLRUCacheForTest()
	defer resetOpenAIOAuthBurstFairShareStateForTest()

	now := time.Now()
	accounts := make([]Account, 0, 12)
	loads := make(map[int64]*AccountLoadInfo, 12)
	allOAuthIDs := make([]int64, 0, 12)
	for i := int64(1); i <= 12; i++ {
		last := now.Add(-time.Duration(i) * time.Minute)
		acc := candidateOpenAIOAuthTestAccount(2000+i, 1, 12, &last, 10, now)
		accounts = append(accounts, acc)
		loads[acc.ID] = &AccountLoadInfo{AccountID: acc.ID, CurrentConcurrency: 0}
		allOAuthIDs = append(allOAuthIDs, acc.ID)
	}

	group := grp(202, PlatformOpenAI, 1, false)
	r, _, baseKey := globalCandidateFixture([]Group{group}, accounts)
	r.candidateGateway.concurrencyService = NewConcurrencyService(schedulerTestConcurrencyCache{loadMap: loads})

	// Same user_id=16, two distinct API keys: 1601 bursts, 1602 stays interactive.
	burstKey := *baseKey
	burstKey.UserID = 16
	burstKey.ID = 1601
	siblingKey := *baseKey
	siblingKey.UserID = 16
	siblingKey.ID = 1602

	body := []byte(`{"model":"gpt-6-luna","messages":[{"role":"user","content":"tenant key isolation"}]}`)
	for i := 0; i < tkOpenAIBurstFairShareMinReqPer60s+5; i++ {
		ctx, state, err := r.PrepareCandidateRequest(context.Background(), &burstKey, ShapeOpenAIChat, "/v1/chat/completions", "gpt-6-luna", body, "", "")
		require.NoError(t, err)
		sel, selErr := state.selectAccount(ctx, candidateSelectOptions{acquire: true})
		require.NoError(t, selErr)
		sel.ReleaseFunc()
	}

	// Burst key 1601 is fenced; sibling key 1602 under the same user_id=16 is NOT.
	require.True(t, tkObserveAndIsOpenAIBurstCallerScope(tkOpenAIBurstScope{isAPIKey: true, id: 1601}, false, time.Now()))
	require.False(t, tkObserveAndIsOpenAIBurstCallerScope(tkOpenAIBurstScope{isAPIKey: true, id: 1602}, false, time.Now()))

	// Sibling key 1602 deterministically hits its home seat across repeated requests.
	expectedHome := allOAuthIDs[0]
	expectedSecond := allOAuthIDs[1]
	if tkOpenAIOAuthKeyHomeAffinityHash(1602, expectedSecond) < tkOpenAIOAuthKeyHomeAffinityHash(1602, expectedHome) {
		expectedHome, expectedSecond = expectedSecond, expectedHome
	}
	for _, id := range allOAuthIDs[2:] {
		h := tkOpenAIOAuthKeyHomeAffinityHash(1602, id)
		if h < tkOpenAIOAuthKeyHomeAffinityHash(1602, expectedHome) {
			expectedSecond = expectedHome
			expectedHome = id
		} else if h < tkOpenAIOAuthKeyHomeAffinityHash(1602, expectedSecond) {
			expectedSecond = id
		}
	}

	for range 8 {
		ctx, state, err := r.PrepareCandidateRequest(context.Background(), &siblingKey, ShapeOpenAIChat, "/v1/chat/completions", "gpt-6-luna", body, "", "")
		require.NoError(t, err)
		sel, selErr := state.selectAccount(ctx, candidateSelectOptions{acquire: true})
		require.NoError(t, selErr)
		require.Equal(t, expectedHome, sel.Account.ID)
		sel.ReleaseFunc()
	}

	// When home seat gets hot (inFlight >= 4), smoothly escape to next deterministic cool seat.
	loads[expectedHome].CurrentConcurrency = 4
	ctxHot, stateHot, err := r.PrepareCandidateRequest(context.Background(), &siblingKey, ShapeOpenAIChat, "/v1/chat/completions", "gpt-6-luna", body, "", "")
	require.NoError(t, err)
	selHot, err := stateHot.selectAccount(ctxHot, candidateSelectOptions{acquire: true})
	require.NoError(t, err)
	require.Equal(t, expectedSecond, selHot.Account.ID)
	selHot.ReleaseFunc()

	// Disable home-seat affinity flag -> reverts cleanly to idle/LRU order (oldest account 2012 wins).
	loads[expectedHome].CurrentConcurrency = 0
	resetCandidateOpenAIOAuthIdleLRUCacheForTest()
	r.candidateGateway.settingService = NewSettingService(
		&satSettingRepoStub{values: map[string]string{
			SettingKeyCandidateOpenAIOAuthKeyHomeAffinityEnabled: "false",
		}},
		&config.Config{},
	)
	ctxOff, stateOff, err := r.PrepareCandidateRequest(context.Background(), &siblingKey, ShapeOpenAIChat, "/v1/chat/completions", "gpt-6-luna", body, "", "")
	require.NoError(t, err)
	selOff, err := stateOff.selectAccount(ctxOff, candidateSelectOptions{acquire: true})
	require.NoError(t, err)
	require.Equal(t, int64(2012), selOff.Account.ID, "disabling home-seat affinity must revert to LRU ordering")
	selOff.ReleaseFunc()
}
