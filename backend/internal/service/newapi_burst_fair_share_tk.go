package service

import (
	"context"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	// SettingKeyCandidateNewAPIBurstFairShareEnabled is an opt-out runtime
	// kill-switch (default true; set to literal "false" to disable without restart).
	SettingKeyCandidateNewAPIBurstFairShareEnabled = "candidate_newapi_burst_fair_share_enabled"

	tkNewAPIBurstFairShareCacheTTL        = 60 * time.Second
	tkNewAPIBurstFairShareErrorTTL        = 5 * time.Second
	tkNewAPIBurstFairShareDBTimeout       = 5 * time.Second
	tkNewAPIBurstFairShareWindowBucketSec = int64(30)
	tkNewAPIBurstFairShareMinReqPer60s    = 45
	tkNewAPIBurstFairShareMaxTrackedUsers = 4096
	tkNewAPIBurstFairShareMinPoolSize     = 8
	tkNewAPIBurstFairShareReserveDivisor  = 5 // 20% interactive buffer reserve
	tkNewAPIBurstFairShareMinReserveCount = 2
	tkNewAPIBurstFairShareMinShardSize    = 4
)

const (
	tkNewAPIBurstTierPrimaryShard = 0
	tkNewAPIBurstTierSecondary    = 1
	tkNewAPIBurstTierReserve      = 2
)

var (
	tkCandidateNewAPIBurstFairShareCache atomic.Value // *tkOptOutFlagCacheEntry
	tkCandidateNewAPIBurstFairShareSF    singleflight.Group
)

type tkNewAPIUserBurstWindow struct {
	curBucket int64
	curCount  int64
	prevCount int64
}

type tkNewAPIBurstRateTracker struct {
	mu    sync.Mutex
	users map[int64]*tkNewAPIUserBurstWindow
}

var tkGlobalNewAPIBurstRateTracker = tkNewAPIBurstRateTracker{
	users: make(map[int64]*tkNewAPIUserBurstWindow),
}

// IsCandidateNewAPIBurstFairShareEnabled reports whether burst-lane fencing and
// the 20% interactive reserve buffer are enabled for large PlatformNewAPI pools.
func (s *SettingService) IsCandidateNewAPIBurstFairShareEnabled(ctx context.Context) bool {
	if s == nil || s.settingRepo == nil {
		return true
	}
	return tkReadOptOutFlag(ctx, s.settingRepo, tkOptOutFlagSpec{
		key:       SettingKeyCandidateNewAPIBurstFairShareEnabled,
		warnMsg:   "failed to get candidate newapi burst fair-share setting",
		cache:     &tkCandidateNewAPIBurstFairShareCache,
		sf:        &tkCandidateNewAPIBurstFairShareSF,
		okTTL:     tkNewAPIBurstFairShareCacheTTL,
		errorTTL:  tkNewAPIBurstFairShareErrorTTL,
		dbTimeout: tkNewAPIBurstFairShareDBTimeout,
	})
}

func (r *CandidateRequest) tkIsNewAPIBurstFairShareEnabled(ctx context.Context) bool {
	if r == nil || r.resolver == nil || r.resolver.candidateGateway == nil {
		return true
	}
	return r.resolver.candidateGateway.settingService.IsCandidateNewAPIBurstFairShareEnabled(ctx)
}

func tkObserveAndIsNewAPIBurstCaller(userID int64, observe bool, now time.Time) bool {
	return tkGlobalNewAPIBurstRateTracker.observeAndCheck(userID, observe, now)
}

func (t *tkNewAPIBurstRateTracker) observeAndCheck(userID int64, observe bool, now time.Time) bool {
	if t == nil || userID <= 0 {
		return false
	}
	bucket := now.Unix() / tkNewAPIBurstFairShareWindowBucketSec

	t.mu.Lock()
	defer t.mu.Unlock()

	if len(t.users) >= tkNewAPIBurstFairShareMaxTrackedUsers {
		for uid, entry := range t.users {
			if bucket-entry.curBucket > 2 {
				delete(t.users, uid)
			}
		}
		if len(t.users) >= tkNewAPIBurstFairShareMaxTrackedUsers {
			clear(t.users)
		}
	}

	entry := t.users[userID]
	if entry == nil {
		if !observe {
			return false
		}
		entry = &tkNewAPIUserBurstWindow{curBucket: bucket}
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
	return entry.curCount+entry.prevCount >= tkNewAPIBurstFairShareMinReqPer60s
}

type tkNewAPIBurstPartition struct {
	tiers map[int64]int
}

func (p *tkNewAPIBurstPartition) tier(accountID int64) int {
	if p == nil {
		return tkNewAPIBurstTierPrimaryShard
	}
	if tier, ok := p.tiers[accountID]; ok {
		return tier
	}
	return tkNewAPIBurstTierSecondary
}

// tkComputeNewAPIBurstPartition splits a >=8 PlatformNewAPI peer set into:
//   - Tier 0 (primary burst shard): ~half of burst subset rotated per userID
//   - Tier 1 (secondary burst subset): remaining ~80% burst accounts
//   - Tier 2 (interactive reserve band): ~20% (>=2) accounts kept free of burst
//     noise unless all burst accounts are full/cooling/excluded (Fail-Open).
func tkComputeNewAPIBurstPartition(accountIDs []int64, userID int64) *tkNewAPIBurstPartition {
	if len(accountIDs) < tkNewAPIBurstFairShareMinPoolSize || userID <= 0 {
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
	if len(unique) < tkNewAPIBurstFairShareMinPoolSize {
		return nil
	}

	sort.Slice(unique, func(i, j int) bool {
		hi, hj := tkSplitMix64(uint64(unique[i])), tkSplitMix64(uint64(unique[j]))
		if hi != hj {
			return hi < hj
		}
		return unique[i] < unique[j]
	})

	reserveCount := (len(unique) + tkNewAPIBurstFairShareReserveDivisor - 1) / tkNewAPIBurstFairShareReserveDivisor
	if reserveCount < tkNewAPIBurstFairShareMinReserveCount {
		reserveCount = tkNewAPIBurstFairShareMinReserveCount
	}
	if reserveCount >= len(unique) {
		return nil
	}

	burstIDs := unique[:len(unique)-reserveCount]
	reserveIDs := unique[len(unique)-reserveCount:]

	shardSize := (len(burstIDs) + 1) / 2
	if shardSize < tkNewAPIBurstFairShareMinShardSize {
		shardSize = tkNewAPIBurstFairShareMinShardSize
	}
	if shardSize > len(burstIDs) {
		shardSize = len(burstIDs)
	}
	startIdx := int(tkSplitMix64(uint64(userID)) % uint64(len(burstIDs)))

	tiers := make(map[int64]int, len(unique))
	for _, id := range reserveIDs {
		tiers[id] = tkNewAPIBurstTierReserve
	}
	for _, id := range burstIDs {
		tiers[id] = tkNewAPIBurstTierSecondary
	}
	for offset := range shardSize {
		id := burstIDs[(startIdx+offset)%len(burstIDs)]
		tiers[id] = tkNewAPIBurstTierPrimaryShard
	}
	return &tkNewAPIBurstPartition{tiers: tiers}
}
