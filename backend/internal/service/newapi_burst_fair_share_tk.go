package service

import (
	"context"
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
	tkNewAPIBurstTierPrimaryShard = tkBurstTierPrimaryShard
	tkNewAPIBurstTierSecondary    = tkBurstTierSecondary
	tkNewAPIBurstTierReserve      = tkBurstTierReserve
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

type tkNewAPIBurstPartition = tkBurstPartition

// tkComputeNewAPIBurstPartition splits a >=8 PlatformNewAPI peer set into:
//   - Tier 0 (primary burst shard): ~half of burst subset rotated per userID
//   - Tier 1 (secondary burst subset): remaining ~80% burst accounts
//   - Tier 2 (interactive reserve band): ~20% (>=2) accounts kept free of burst
//     noise unless all burst accounts are full/cooling/excluded (Fail-Open).
func tkComputeNewAPIBurstPartition(accountIDs []int64, userID int64) *tkNewAPIBurstPartition {
	return tkComputeBurstPartition(accountIDs, userID, tkBurstPartitionParams{
		minPoolSize:     tkNewAPIBurstFairShareMinPoolSize,
		reserveDivisor:  tkNewAPIBurstFairShareReserveDivisor,
		minReserveCount: tkNewAPIBurstFairShareMinReserveCount,
		minShardSize:    tkNewAPIBurstFairShareMinShardSize,
	})
}
