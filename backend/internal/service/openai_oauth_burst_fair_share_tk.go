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
	tkCandidateOpenAIOAuthBurstFairShareCache atomic.Value // *tkOptOutFlagCacheEntry
	tkCandidateOpenAIOAuthBurstFairShareSF    singleflight.Group
)

type tkOpenAIUserBurstWindow struct {
	curBucket int64
	curCount  int64
	prevCount int64
}

type tkOpenAIBurstRateTracker struct {
	mu    sync.Mutex
	users map[int64]*tkOpenAIUserBurstWindow
}

var tkGlobalOpenAIBurstRateTracker = tkOpenAIBurstRateTracker{
	users: make(map[int64]*tkOpenAIUserBurstWindow),
}

// IsCandidateOpenAIOAuthBurstFairShareEnabled returns whether single-user
// high-RPM burst fencing and interactive reserve protection are active for
// OpenAI OAuth pools. Defaults to true (fail-open opt-out).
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

func tkObserveAndIsOpenAIBurstCaller(userID int64, observe bool, now time.Time) bool {
	return tkGlobalOpenAIBurstRateTracker.observeAndCheck(userID, observe, now)
}

func (t *tkOpenAIBurstRateTracker) observeAndCheck(userID int64, observe bool, now time.Time) bool {
	if t == nil || userID <= 0 {
		return false
	}
	bucket := now.Unix() / tkOpenAIBurstFairShareWindowBucketSec

	t.mu.Lock()
	defer t.mu.Unlock()

	if len(t.users) >= tkOpenAIBurstFairShareMaxTrackedUsers {
		for uid, entry := range t.users {
			if bucket-entry.curBucket > 2 {
				delete(t.users, uid)
			}
		}
		if len(t.users) >= tkOpenAIBurstFairShareMaxTrackedUsers {
			clear(t.users)
		}
	}

	entry := t.users[userID]
	if entry == nil {
		if !observe {
			return false
		}
		entry = &tkOpenAIUserBurstWindow{curBucket: bucket}
		t.users[userID] = entry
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

func (s *defaultOpenAIAccountScheduler) tkResolveOpenAIBurstFence(ctx context.Context, req OpenAIAccountScheduleRequest) bool {
	if s == nil || req.UserID <= 0 || req.RequirePreviousResponseAccount {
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
	return tkObserveAndIsOpenAIBurstCaller(req.UserID, observe, time.Now())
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

// tkOrderOpenAISchedulerBandByBurstFence enforces burst-lane tiering on the
// top equal-priority non-full OpenAI OAuth band produced by OpenAIAccountScheduler,
// keeping parity with CandidateRequest while strictly preserving priority tiers
// and Fail-Open fallback behind the burst subset.
func tkOrderOpenAISchedulerBandByBurstFence(
	ordered []openAIAccountCandidateScore,
	req OpenAIAccountScheduleRequest,
) []openAIAccountCandidateScore {
	if !req.openAIBurstFenceActive || req.UserID <= 0 || len(ordered) < tkOpenAIBurstFairShareMinPoolSize {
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
	partition := tkComputeOpenAIOAuthBurstPartition(peerIDs, req.UserID)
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
