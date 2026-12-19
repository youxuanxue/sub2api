package service

import (
	"context"
	"math"
	"sort"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	// SettingKeyCandidateNewAPIIdleLRUEnabled is an opt-out runtime kill-switch
	// (default true; set to literal "false" in settings to disable without restart).
	SettingKeyCandidateNewAPIIdleLRUEnabled = "candidate_newapi_idle_lru_enabled"

	tkCandidateNewAPIIdleLRUCacheTTL  = 60 * time.Second
	tkCandidateNewAPIIdleLRUErrorTTL  = 5 * time.Second
	tkCandidateNewAPIIdleLRUDBTimeout = 5 * time.Second

	// Load-balancing and burst-spillover fence for NewAPI pools (e.g. Volcengine
	// concurrency=5, Alibaba concurrency=10): keep low-concurrency multi-turn
	// Prompt Cache affinity sticky, while fanning out bursts once a single
	// account reaches >=2 concurrent streams AND >=40% load (2/5 Volc, 4/10 Ali)
	// whenever a cooler same-band peer exists. High-capacity relays (e.g.
	// TokenSea concurrency=1000) stay untouched until 400 concurrent streams.
	tkNewAPIStickySpillMinConcurrency = 2
	tkNewAPIStickySpillLoadRatio      = 0.40
	tkNewAPIStickySpillMinSlotRelief  = 1
	tkNewAPILRUBucketSeconds          = int64(5)
)

var (
	tkCandidateNewAPIIdleLRUCache atomic.Value // *tkOptOutFlagCacheEntry
	tkCandidateNewAPIIdleLRUSF    singleflight.Group
)

func (s *SettingService) IsCandidateNewAPIIdleLRUEnabled(ctx context.Context) bool {
	if s == nil || s.settingRepo == nil {
		return true
	}
	return tkReadOptOutFlag(ctx, s.settingRepo, tkOptOutFlagSpec{
		key:       SettingKeyCandidateNewAPIIdleLRUEnabled,
		warnMsg:   "failed to get candidate newapi idle-lru setting",
		cache:     &tkCandidateNewAPIIdleLRUCache,
		sf:        &tkCandidateNewAPIIdleLRUSF,
		okTTL:     tkCandidateNewAPIIdleLRUCacheTTL,
		errorTTL:  tkCandidateNewAPIIdleLRUErrorTTL,
		dbTimeout: tkCandidateNewAPIIdleLRUDBTimeout,
	})
}

func (r *CandidateRequest) tkIsNewAPIIdleLRUEnabled(ctx context.Context) bool {
	if r == nil || r.resolver == nil || r.resolver.candidateGateway == nil {
		return true
	}
	return r.resolver.candidateGateway.settingService.IsCandidateNewAPIIdleLRUEnabled(ctx)
}

func tkIsNewAPICandidateAccount(account *Account) bool {
	return account != nil && account.Platform == PlatformNewAPI
}

func tkShouldSpillStickyNewAPI(stickyAcc *Account, stickyLoad *AccountLoadInfo, minPeerInFlight int, hasPeer bool) bool {
	if !hasPeer || stickyAcc == nil || stickyLoad == nil || stickyAcc.Concurrency <= 0 {
		return false
	}
	inFlight := stickyLoad.CurrentConcurrency
	ratio := float64(inFlight) / float64(stickyAcc.Concurrency)
	if inFlight < tkNewAPIStickySpillMinConcurrency || ratio < tkNewAPIStickySpillLoadRatio {
		return false
	}
	return (inFlight - minPeerInFlight) >= tkNewAPIStickySpillMinSlotRelief
}

func tkNewAPIPeerBetter(loads map[int64]*AccountLoadInfo, a, b *Account) bool {
	if a == nil || b == nil {
		return a != nil
	}
	ratioA := float64(loads[a.ID].CurrentConcurrency) / float64(a.Concurrency)
	ratioB := float64(loads[b.ID].CurrentConcurrency) / float64(b.Concurrency)
	if math.Abs(ratioA-ratioB) > 1e-9 {
		return ratioA < ratioB
	}
	switch {
	case a.LastUsedAt == nil && b.LastUsedAt != nil:
		return true
	case a.LastUsedAt != nil && b.LastUsedAt == nil:
		return false
	case a.LastUsedAt != nil && b.LastUsedAt != nil:
		aBucket := a.LastUsedAt.Unix() / tkNewAPILRUBucketSeconds
		bBucket := b.LastUsedAt.Unix() / tkNewAPILRUBucketSeconds
		if aBucket != bBucket {
			return aBucket < bBucket
		}
	}
	return false
}

// tkOrderNewAPIPoolByIdleAndLRU spreads stateless requests and concurrent bursts
// across healthy same-band PlatformNewAPI accounts by lowest occupancy ratio
// and LRU, while preserving single-stream Prompt Cache stickiness.
func (r *CandidateRequest) tkOrderNewAPIPoolByIdleAndLRU(
	ctx context.Context,
	pool []*candidateExecutionPath,
	loads map[int64]*AccountLoadInfo,
	counts, failureCounts map[int64]int64,
) {
	if r == nil || r.continuationAccountID > 0 || len(pool) <= 1 || len(loads) == 0 {
		return
	}
	if !r.tkIsNewAPIIdleLRUEnabled(ctx) {
		return
	}
	for start := 0; start < len(pool); {
		end := start + 1
		for end < len(pool) && tkCandidatePathSameBandIgnoringSticky(r.key, r.shape, counts, failureCounts, pool[start], pool[end]) {
			end++
		}
		tkOrderNewAPIBand(pool[start:end], loads)
		start = end
	}
}

func tkOrderNewAPIBand(band []*candidateExecutionPath, loads map[int64]*AccountLoadInfo) {
	if len(band) <= 1 {
		return
	}
	var stickyPath *candidateExecutionPath
	var stickyLoad *AccountLoadInfo
	hasPeer := false
	minPeerInFlight := 0

	for _, path := range band {
		if path == nil || !tkIsNewAPICandidateAccount(path.account) {
			continue
		}
		load := loads[path.account.ID]
		if load == nil || load.CurrentConcurrency < 0 || path.account.Concurrency <= 0 {
			return
		}
		if candidateFull(path.account, loads) {
			continue
		}
		if path.sticky {
			stickyPath = path
			stickyLoad = load
			continue
		}
		if !hasPeer || load.CurrentConcurrency < minPeerInFlight {
			hasPeer = true
			minPeerInFlight = load.CurrentConcurrency
		}
	}

	spillSticky := false
	if stickyPath != nil {
		spillSticky = tkShouldSpillStickyNewAPI(stickyPath.account, stickyLoad, minPeerInFlight, hasPeer)
	}

	positions := make([]int, 0, len(band))
	peers := make([]*candidateExecutionPath, 0, len(band))
	for i, path := range band {
		if path == nil || !tkIsNewAPICandidateAccount(path.account) {
			continue
		}
		if path.sticky && !spillSticky {
			continue
		}
		if candidateFull(path.account, loads) {
			continue
		}
		positions = append(positions, i)
		peers = append(peers, path)
	}
	if len(peers) <= 1 {
		return
	}
	sort.SliceStable(peers, func(i, j int) bool {
		return tkNewAPIPeerBetter(loads, peers[i].account, peers[j].account)
	})
	for i, pos := range positions {
		band[pos] = peers[i]
	}
}
