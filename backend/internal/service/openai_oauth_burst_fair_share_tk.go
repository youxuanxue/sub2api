package service

import (
	"context"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"golang.org/x/sync/singleflight"
)

const (
	// SettingKeyCandidateOpenAIOAuthBurstFairShareEnabled is an opt-out runtime
	// kill-switch (default true; set to literal "false" in settings to disable
	// without restart).
	SettingKeyCandidateOpenAIOAuthBurstFairShareEnabled = "candidate_openai_oauth_burst_fair_share_enabled"

	// SettingKeyCandidateOpenAIOAuthKeyHomeAffinityEnabled is an opt-out runtime
	// kill-switch (default true; set to literal "false" in settings to disable
	// without restart).
	SettingKeyCandidateOpenAIOAuthKeyHomeAffinityEnabled = "candidate_openai_oauth_key_home_affinity_enabled"

	tkOpenAIBurstFairShareSettingCacheTTL  = 60 * time.Second
	tkOpenAIBurstFairShareSettingErrorTTL  = 5 * time.Second
	tkOpenAIBurstFairShareSettingDBTimeout = 5 * time.Second

	// Burst-lane fair-share parameters for large OpenAI OAuth pools (>=8 peers):
	// once a single user crosses >=45 OpenAI scheduling calls in ~30-60s, it is
	// fenced to a ~75% burst subset (ordered primary user shard -> secondary burst)
	// while ~25% (at least 2 accounts) stay clean for interactive low-RPM callers.
	// If all burst-subset accounts are full/cooling, burst callers Fail-Open onto
	// the reserve band strictly ahead of priority=50 paid fallback (#139).
	tkOpenAIBurstFairShareWindowBucketSec = int64(30)
	tkOpenAIBurstFairShareMinReqPer60s    = 45
	tkOpenAIBurstFairShareMaxTrackedUsers = 4096
	tkOpenAIBurstFairShareMinPoolSize     = 8
	tkOpenAIBurstFairShareReserveDivisor  = 4
	tkOpenAIBurstFairShareMinReserveCount = 2
	tkOpenAIBurstFairShareMinShardSize    = 4
)

const (
	tkOpenAIBurstTierPrimaryShard = 0
	tkOpenAIBurstTierSecondary    = 1
	tkOpenAIBurstTierReserve      = 2
)

var (
	tkCandidateOpenAIOAuthBurstFairShareCache  atomic.Value // *tkOptOutFlagCacheEntry
	tkCandidateOpenAIOAuthBurstFairShareSF     singleflight.Group
	tkCandidateOpenAIOAuthKeyHomeAffinityCache atomic.Value // *tkOptOutFlagCacheEntry
	tkCandidateOpenAIOAuthKeyHomeAffinitySF    singleflight.Group
)

// tkOpenAIBurstScope separates api_key_id and user_id fallback namespaces so
// numeric collisions (e.g. api_key_id=16 vs user_id=16) never share counters.
type tkOpenAIBurstScope struct {
	isAPIKey bool
	id       int64
}

func tkResolveOpenAIBurstScope(apiKeyID, userID int64) (tkOpenAIBurstScope, bool) {
	if apiKeyID > 0 {
		return tkOpenAIBurstScope{isAPIKey: true, id: apiKeyID}, true
	}
	if userID > 0 {
		return tkOpenAIBurstScope{isAPIKey: false, id: userID}, true
	}
	return tkOpenAIBurstScope{}, false
}

type tkOpenAIUserBurstWindow struct {
	curBucket int64
	curCount  int64
	prevCount int64
}

type tkOpenAIBurstRateTracker struct {
	mu    sync.Mutex
	users map[tkOpenAIBurstScope]*tkOpenAIUserBurstWindow
}

var tkGlobalOpenAIBurstRateTracker = tkOpenAIBurstRateTracker{
	users: make(map[tkOpenAIBurstScope]*tkOpenAIUserBurstWindow),
}

// IsCandidateOpenAIOAuthBurstFairShareEnabled returns whether per-key (or
// user_id fallback) high-RPM burst fencing and interactive reserve protection
// are active for OpenAI OAuth pools. Defaults to true (fail-open opt-out).
func (s *SettingService) IsCandidateOpenAIOAuthBurstFairShareEnabled(ctx context.Context) bool {
	if s == nil || s.settingRepo == nil {
		return true
	}
	return tkReadOptOutFlag(ctx, s.settingRepo, tkOptOutFlagSpec{
		key:       SettingKeyCandidateOpenAIOAuthBurstFairShareEnabled,
		warnMsg:   "failed to get candidate openai oauth burst fair-share setting",
		cache:     &tkCandidateOpenAIOAuthBurstFairShareCache,
		sf:        &tkCandidateOpenAIOAuthBurstFairShareSF,
		okTTL:     tkOpenAIBurstFairShareSettingCacheTTL,
		errorTTL:  tkOpenAIBurstFairShareSettingErrorTTL,
		dbTimeout: tkOpenAIBurstFairShareSettingDBTimeout,
	})
}

func (r *CandidateRequest) tkIsOpenAIOAuthBurstFairShareEnabled(ctx context.Context) bool {
	if r == nil || r.resolver == nil || r.resolver.candidateGateway == nil {
		return true
	}
	return r.resolver.candidateGateway.settingService.IsCandidateOpenAIOAuthBurstFairShareEnabled(ctx)
}

// IsCandidateOpenAIOAuthKeyHomeAffinityEnabled returns whether non-burst,
// non-sticky interactive OpenAI OAuth requests deterministically prefer cool
// low-load home-seat peers hashed by api_key_id. Defaults to true (opt-out).
func (s *SettingService) IsCandidateOpenAIOAuthKeyHomeAffinityEnabled(ctx context.Context) bool {
	if s == nil || s.settingRepo == nil {
		return true
	}
	return tkReadOptOutFlag(ctx, s.settingRepo, tkOptOutFlagSpec{
		key:       SettingKeyCandidateOpenAIOAuthKeyHomeAffinityEnabled,
		warnMsg:   "failed to get candidate openai oauth key home-affinity setting",
		cache:     &tkCandidateOpenAIOAuthKeyHomeAffinityCache,
		sf:        &tkCandidateOpenAIOAuthKeyHomeAffinitySF,
		okTTL:     tkOpenAIBurstFairShareSettingCacheTTL,
		errorTTL:  tkOpenAIBurstFairShareSettingErrorTTL,
		dbTimeout: tkOpenAIBurstFairShareSettingDBTimeout,
	})
}

func (r *CandidateRequest) tkIsOpenAIOAuthKeyHomeAffinityEnabled(ctx context.Context) bool {
	if r == nil || r.resolver == nil || r.resolver.candidateGateway == nil {
		return true
	}
	return r.resolver.candidateGateway.settingService.IsCandidateOpenAIOAuthKeyHomeAffinityEnabled(ctx)
}

func (s *defaultOpenAIAccountScheduler) tkIsOpenAIOAuthKeyHomeAffinityEnabled(ctx context.Context) bool {
	if s == nil || s.service == nil || s.service.settingService == nil {
		return true
	}
	return s.service.settingService.IsCandidateOpenAIOAuthKeyHomeAffinityEnabled(ctx)
}

func tkOpenAIRequestUserID(ctx context.Context) int64 {
	if ctx == nil {
		return 0
	}
	if userID, ok := ctx.Value(ctxkey.UserID).(int64); ok && userID > 0 {
		return userID
	}
	if scope := headerOverrideScopeFromContext(ctx); scope != nil && scope.userID > 0 {
		return scope.userID
	}
	return 0
}

func tkOpenAIRequestAPIKeyID(ctx context.Context) int64 {
	if ctx == nil {
		return 0
	}
	if scope := headerOverrideScopeFromContext(ctx); scope != nil && scope.apiKeyID > 0 {
		return scope.apiKeyID
	}
	return 0
}

func tkObserveAndIsOpenAIBurstCallerScope(scope tkOpenAIBurstScope, observe bool, now time.Time) bool {
	return tkGlobalOpenAIBurstRateTracker.observeAndCheckScope(scope, observe, now)
}

func (t *tkOpenAIBurstRateTracker) observeAndCheck(userID int64, observe bool, now time.Time) bool {
	if userID <= 0 {
		return false
	}
	return t.observeAndCheckScope(tkOpenAIBurstScope{isAPIKey: false, id: userID}, observe, now)
}

func (t *tkOpenAIBurstRateTracker) observeAndCheckScope(scope tkOpenAIBurstScope, observe bool, now time.Time) bool {
	if t == nil || scope.id <= 0 {
		return false
	}
	bucket := now.Unix() / tkOpenAIBurstFairShareWindowBucketSec

	t.mu.Lock()
	defer t.mu.Unlock()

	if len(t.users) >= tkOpenAIBurstFairShareMaxTrackedUsers {
		for k, entry := range t.users {
			if bucket-entry.curBucket > 2 {
				delete(t.users, k)
			}
		}
		if len(t.users) >= tkOpenAIBurstFairShareMaxTrackedUsers {
			clear(t.users)
		}
	}

	entry := t.users[scope]
	if entry == nil {
		if !observe {
			return false
		}
		entry = &tkOpenAIUserBurstWindow{curBucket: bucket}
		t.users[scope] = entry
	} else if bucket != entry.curBucket {
		if bucket == entry.curBucket+1 {
			entry.prevCount = entry.curCount
		} else {
			entry.prevCount = 0
		}
		entry.curCount = 0
		entry.curBucket = bucket
	}

	if observe {
		entry.curCount++
	}
	return entry.curCount+entry.prevCount >= tkOpenAIBurstFairShareMinReqPer60s
}

func resetOpenAIOAuthBurstFairShareStateForTest() {
	tkCandidateOpenAIOAuthBurstFairShareCache.Store((*tkOptOutFlagCacheEntry)(nil))
	tkCandidateOpenAIOAuthKeyHomeAffinityCache.Store((*tkOptOutFlagCacheEntry)(nil))
	tkGlobalOpenAIBurstRateTracker.mu.Lock()
	clear(tkGlobalOpenAIBurstRateTracker.users)
	tkGlobalOpenAIBurstRateTracker.mu.Unlock()
}

// tkSplitMix64 mixes an integer deterministically so account hashing is uniform,
// stateless across processes, and avoids ordering bias from auto-increment IDs.
func tkSplitMix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

type tkOpenAIOAuthBurstPartition struct {
	tiers map[int64]int
}

func (p *tkOpenAIOAuthBurstPartition) tier(accountID int64) int {
	if p == nil {
		return tkOpenAIBurstTierPrimaryShard
	}
	if tier, ok := p.tiers[accountID]; ok {
		return tier
	}
	return tkOpenAIBurstTierSecondary
}

// tkComputeOpenAIOAuthBurstPartition splits a >=8 OpenAI OAuth peer set into:
//   - Tier 0 (primary burst shard): ~half of burst subset rotated per userID
//   - Tier 1 (secondary burst subset): remaining ~75% burst accounts
//   - Tier 2 (interactive reserve band): ~25% (>=2) accounts kept free of burst
//     noise unless all burst accounts are full/cooling/excluded (Fail-Open).
func tkComputeOpenAIOAuthBurstPartition(accountIDs []int64, userID int64) *tkOpenAIOAuthBurstPartition {
	if len(accountIDs) < tkOpenAIBurstFairShareMinPoolSize || userID <= 0 {
		return nil
	}
	seen := make(map[int64]struct{}, len(accountIDs))
	unique := make([]int64, 0, len(accountIDs))
	for _, id := range accountIDs {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) < tkOpenAIBurstFairShareMinPoolSize {
		return nil
	}

	sort.Slice(unique, func(i, j int) bool {
		hi, hj := tkSplitMix64(uint64(unique[i])), tkSplitMix64(uint64(unique[j]))
		if hi != hj {
			return hi < hj
		}
		return unique[i] < unique[j]
	})

	reserveCount := (len(unique) + tkOpenAIBurstFairShareReserveDivisor - 1) / tkOpenAIBurstFairShareReserveDivisor
	if reserveCount < tkOpenAIBurstFairShareMinReserveCount {
		reserveCount = tkOpenAIBurstFairShareMinReserveCount
	}
	if reserveCount >= len(unique) {
		return nil
	}

	burstIDs := unique[:len(unique)-reserveCount]
	reserveIDs := unique[len(unique)-reserveCount:]

	shardSize := (len(burstIDs) + 1) / 2
	if shardSize < tkOpenAIBurstFairShareMinShardSize {
		shardSize = tkOpenAIBurstFairShareMinShardSize
	}
	if shardSize > len(burstIDs) {
		shardSize = len(burstIDs)
	}
	startIdx := int(tkSplitMix64(uint64(userID)) % uint64(len(burstIDs)))

	tiers := make(map[int64]int, len(unique))
	for _, id := range reserveIDs {
		tiers[id] = tkOpenAIBurstTierReserve
	}
	for _, id := range burstIDs {
		tiers[id] = tkOpenAIBurstTierSecondary
	}
	for offset := range shardSize {
		id := burstIDs[(startIdx+offset)%len(burstIDs)]
		tiers[id] = tkOpenAIBurstTierPrimaryShard
	}
	return &tkOpenAIOAuthBurstPartition{tiers: tiers}
}

// tkOpenAIOAuthKeyHomeAffinityHash computes a deterministic per-(api_key_id, account_id)
// affinity rank for non-burst, non-sticky interactive requests.
func tkOpenAIOAuthKeyHomeAffinityHash(apiKeyID, accountID int64) uint64 {
	return tkSplitMix64(uint64(apiKeyID) ^ tkSplitMix64(uint64(accountID)))
}

// tkIsCoolOpenAIOAuthPeer reports whether an OpenAI OAuth account is cool and
// eligible for deterministic home-seat affinity (inFlight < 4, load ratio < 0.40,
// and fresh 7d quota utilization < 70%).
func tkIsCoolOpenAIOAuthPeer(now time.Time, account *Account, load *AccountLoadInfo) bool {
	if account == nil || !tkIsOpenAIOAuthCandidateAccount(account) || load == nil || load.CurrentConcurrency < 0 || account.Concurrency <= 0 {
		return false
	}
	inFlight := load.CurrentConcurrency
	if inFlight >= tkOpenAIOAuthStickySpillMinConcurrency {
		return false
	}
	ratio := float64(inFlight) / float64(account.Concurrency)
	if ratio >= tkOpenAIOAuthStickySpillLoadRatio {
		return false
	}
	if used7d, ok := tkFreshOpenAIOAuth7dUsedPercent(account, now); ok && used7d >= tkOpenAIOAuthWarm7dPercentThreshold {
		return false
	}
	return true
}

func (s *defaultOpenAIAccountScheduler) tkResolveOpenAIBurstFence(ctx context.Context, req OpenAIAccountScheduleRequest) bool {
	if s == nil || req.RequirePreviousResponseAccount {
		return false
	}
	scope, ok := tkResolveOpenAIBurstScope(req.APIKeyID, req.UserID)
	if !ok {
		return false
	}
	if strings.TrimSpace(req.PreviousResponseID) != "" && !req.PreviousResponseCanMove {
		return false
	}
	if s.service != nil && s.service.settingService != nil &&
		!s.service.settingService.IsCandidateOpenAIOAuthBurstFairShareEnabled(ctx) {
		return false
	}
	observe := len(req.ExcludedIDs) == 0
	return tkObserveAndIsOpenAIBurstCallerScope(scope, observe, time.Now())
}

func tkIsNonFullOpenAIOAuthCandidateScore(c openAIAccountCandidateScore) bool {
	if c.account == nil || !tkIsOpenAIOAuthCandidateAccount(c.account) {
		return false
	}
	if c.saturationScorePenalty > 0 {
		return false
	}
	if c.loadInfo != nil && c.account.Concurrency > 0 && c.loadInfo.CurrentConcurrency >= c.account.Concurrency {
		return false
	}
	return true
}

// tkOrderOpenAISchedulerBandByBurstFence enforces burst-lane tiering (when
// bursting) or deterministic home-seat affinity (for non-burst, non-sticky
// interactive keys) on the top equal-priority non-full OpenAI OAuth band
// produced by OpenAIAccountScheduler, keeping parity with CandidateRequest while
// strictly preserving priority tiers and Fail-Open fallback behind the burst subset.
func tkOrderOpenAISchedulerBandByBurstFence(
	ordered []openAIAccountCandidateScore,
	req OpenAIAccountScheduleRequest,
) []openAIAccountCandidateScore {
	if len(ordered) == 0 {
		return ordered
	}
	scope, hasScope := tkResolveOpenAIBurstScope(req.APIKeyID, req.UserID)
	burstActive := req.openAIBurstFenceActive && hasScope && len(ordered) >= tkOpenAIBurstFairShareMinPoolSize
	hasSticky := req.StickyWeighted && (req.StickyAccountID > 0 || req.StickyPreviousAccountID > 0)
	isHardPin := req.RequirePreviousResponseAccount ||
		(strings.TrimSpace(req.PreviousResponseID) != "" && !req.PreviousResponseCanMove)
	homeAffinityActive := !burstActive &&
		!req.openAIBurstFenceActive &&
		req.openAIKeyHomeAffinityEnabled &&
		req.APIKeyID > 0 &&
		!hasSticky &&
		!isHardPin &&
		len(ordered) > 1
	if !burstActive && !homeAffinityActive {
		return ordered
	}

	first := ordered[0]
	if !tkIsNonFullOpenAIOAuthCandidateScore(first) {
		return ordered
	}
	baseTierKey := tkOpenAICandidatePriorityTierKey(first)

	positions := make([]int, 0, len(ordered))
	peers := make([]openAIAccountCandidateScore, 0, len(ordered))
	peerIDs := make([]int64, 0, len(ordered))
	for i, c := range ordered {
		if tkOpenAICandidatePriorityTierKey(c) != baseTierKey {
			break
		}
		if !tkIsNonFullOpenAIOAuthCandidateScore(c) {
			continue
		}
		positions = append(positions, i)
		peers = append(peers, c)
		peerIDs = append(peerIDs, c.account.ID)
	}
	if len(peers) <= 1 {
		return ordered
	}

	if burstActive {
		partition := tkComputeOpenAIOAuthBurstPartition(peerIDs, scope.id)
		if partition == nil || len(peers) < tkOpenAIBurstFairShareMinPoolSize {
			return ordered
		}

		effectiveTier := func(c openAIAccountCandidateScore) int {
			t := partition.tier(c.account.ID)
			// Keep soft sticky Prompt Cache affinity if the pinned account already
			// sits inside the Burst Subset; only demote sticky hits that landed on
			// the Interactive Reserve Band before the caller crossed burst rate.
			if req.StickyWeighted && c.account.ID == req.StickyAccountID && t < tkOpenAIBurstTierReserve {
				return tkOpenAIBurstTierPrimaryShard
			}
			return t
		}

		out := append([]openAIAccountCandidateScore(nil), ordered...)
		sort.SliceStable(peers, func(i, j int) bool {
			return effectiveTier(peers[i]) < effectiveTier(peers[j])
		})
		for i, pos := range positions {
			out[pos] = peers[i]
		}
		return out
	}

	now := time.Now()
	out := append([]openAIAccountCandidateScore(nil), ordered...)
	sort.SliceStable(peers, func(i, j int) bool {
		ci := tkIsCoolOpenAIOAuthPeer(now, peers[i].account, peers[i].loadInfo)
		cj := tkIsCoolOpenAIOAuthPeer(now, peers[j].account, peers[j].loadInfo)
		if ci != cj {
			return ci
		}
		if !ci {
			return false
		}
		hi := tkOpenAIOAuthKeyHomeAffinityHash(req.APIKeyID, peers[i].account.ID)
		hj := tkOpenAIOAuthKeyHomeAffinityHash(req.APIKeyID, peers[j].account.ID)
		if hi != hj {
			return hi < hj
		}
		return peers[i].account.ID < peers[j].account.ID
	})
	for i, pos := range positions {
		out[pos] = peers[i]
	}
	return out
}
