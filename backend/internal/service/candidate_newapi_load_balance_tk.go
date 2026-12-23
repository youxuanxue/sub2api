package service

import (
	"context"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	// SettingKeyCandidateNewAPIIdleLRUEnabled is an opt-out runtime kill-switch
	// (default true; set to literal "false" in settings to disable without restart).
	SettingKeyCandidateNewAPIIdleLRUEnabled = "candidate_newapi_idle_lru_enabled"

	// SettingKeyCandidateNewAPIStickySpillRatio is an opt-in runtime threshold
	// in (0, 1) (default 0 = disabled, preserving existing sticky affinity up to
	// full concurrency). When set e.g. to "0.40", sticky PlatformNewAPI accounts
	// with >=2 in-flight streams and loadRatio >= 0.40 spill excess concurrent
	// bursts onto cooler same-band peers (e.g. 2/5 Volcengine, 4/10 Alibaba;
	// high-capacity concurrency=1000 relays stay untouched until 400 streams).
	SettingKeyCandidateNewAPIStickySpillRatio = "candidate_newapi_sticky_spill_ratio"

	tkCandidateNewAPIIdleLRUCacheTTL  = 60 * time.Second
	tkCandidateNewAPIIdleLRUErrorTTL  = 5 * time.Second
	tkCandidateNewAPIIdleLRUDBTimeout = 5 * time.Second

	tkNewAPIStickySpillMinConcurrency = 2
	tkNewAPIStickySpillMinSlotRelief  = 1
	tkNewAPILRUBucketSeconds          = int64(5)
)

type tkFloatCacheEntry struct {
	value     float64
	expiresAt int64
}

var (
	tkCandidateNewAPIIdleLRUCache atomic.Value // *tkOptOutFlagCacheEntry
	tkCandidateNewAPIIdleLRUSF    singleflight.Group

	tkCandidateNewAPISpillRatioCache atomic.Value // *tkFloatCacheEntry
	tkCandidateNewAPISpillRatioSF    singleflight.Group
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

func (s *SettingService) GetCandidateNewAPIStickySpillRatio(ctx context.Context) float64 {
	if s == nil || s.settingRepo == nil {
		return 0
	}
	now := time.Now().UnixNano()
	if raw := tkCandidateNewAPISpillRatioCache.Load(); raw != nil {
		if entry, ok := raw.(*tkFloatCacheEntry); ok && entry.expiresAt > now {
			return entry.value
		}
	}
	v, _, _ := tkCandidateNewAPISpillRatioSF.Do(SettingKeyCandidateNewAPIStickySpillRatio, func() (any, error) {
		readCtx, cancel := context.WithTimeout(ctx, tkCandidateNewAPIIdleLRUDBTimeout)
		defer cancel()
		rawVal, err := s.settingRepo.GetValue(readCtx, SettingKeyCandidateNewAPIStickySpillRatio)
		if err != nil {
			tkCandidateNewAPISpillRatioCache.Store(&tkFloatCacheEntry{
				value:     0,
				expiresAt: time.Now().Add(tkCandidateNewAPIIdleLRUErrorTTL).UnixNano(),
			})
			return 0.0, nil
		}
		parsed := 0.0
		if trimmed := strings.TrimSpace(rawVal); trimmed != "" {
			if f, parseErr := strconv.ParseFloat(trimmed, 64); parseErr == nil && f > 0 && f < 1 && !math.IsNaN(f) && !math.IsInf(f, 0) {
				parsed = f
			}
		}
		tkCandidateNewAPISpillRatioCache.Store(&tkFloatCacheEntry{
			value:     parsed,
			expiresAt: time.Now().Add(tkCandidateNewAPIIdleLRUCacheTTL).UnixNano(),
		})
		return parsed, nil
	})
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}

func (r *CandidateRequest) tkIsNewAPIIdleLRUEnabled(ctx context.Context) bool {
	if r == nil || r.resolver == nil || r.resolver.candidateGateway == nil {
		return true
	}
	return r.resolver.candidateGateway.settingService.IsCandidateNewAPIIdleLRUEnabled(ctx)
}

func (r *CandidateRequest) tkNewAPIStickySpillRatio(ctx context.Context) float64 {
	if r == nil || r.resolver == nil || r.resolver.candidateGateway == nil {
		return 0
	}
	return r.resolver.candidateGateway.settingService.GetCandidateNewAPIStickySpillRatio(ctx)
}

func tkIsNewAPICandidateAccount(account *Account) bool {
	return account != nil && account.Platform == PlatformNewAPI
}

func tkShouldSpillStickyNewAPI(stickyAcc *Account, stickyLoad *AccountLoadInfo, minPeerInFlight int, hasPeer bool, spillRatio float64) bool {
	if spillRatio <= 0 || spillRatio >= 1 {
		return false
	}
	if !hasPeer || stickyAcc == nil || stickyLoad == nil || stickyAcc.Concurrency <= 0 {
		return false
	}
	inFlight := stickyLoad.CurrentConcurrency
	ratio := float64(inFlight) / float64(stickyAcc.Concurrency)
	if inFlight < tkNewAPIStickySpillMinConcurrency || ratio < spillRatio {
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

// tkOrderNewAPIPoolByIdleAndLRU spreads non-sticky requests across healthy
// same-band PlatformNewAPI accounts by lowest occupancy ratio and LRU, while
// keeping sticky sessions pinned by default (opt-in burst spillover via
// candidate_newapi_sticky_spill_ratio).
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
	spillRatio := r.tkNewAPIStickySpillRatio(ctx)
	var userID int64
	if r.key != nil {
		userID = r.key.UserID
	}
	observe := !r.newAPIBurstTracked
	r.newAPIBurstTracked = true
	burstCaller := r.tkIsNewAPIBurstFairShareEnabled(ctx) &&
		tkObserveAndIsNewAPIBurstCaller(userID, observe, time.Now())
	for start := 0; start < len(pool); {
		end := start + 1
		for end < len(pool) && tkCandidatePathSameBandIgnoringSticky(r.key, r.shape, counts, failureCounts, pool[start], pool[end]) {
			end++
		}
		tkOrderNewAPIBand(pool[start:end], loads, spillRatio, userID, burstCaller)
		start = end
	}
}

func tkOrderNewAPIBand(band []*candidateExecutionPath, loads map[int64]*AccountLoadInfo, spillRatio float64, userID int64, burstCaller bool) {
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
		spillSticky = tkShouldSpillStickyNewAPI(stickyPath.account, stickyLoad, minPeerInFlight, hasPeer, spillRatio)
	}

	var burstPartition *tkNewAPIBurstPartition
	if burstCaller && userID > 0 {
		allNewAPIIDs := make([]int64, 0, len(band))
		for _, path := range band {
			if path == nil || !tkIsNewAPICandidateAccount(path.account) || candidateFull(path.account, loads) {
				continue
			}
			allNewAPIIDs = append(allNewAPIIDs, path.account.ID)
		}
		burstPartition = tkComputeNewAPIBurstPartition(allNewAPIIDs, userID)
	}

	positions := make([]int, 0, len(band))
	peers := make([]*candidateExecutionPath, 0, len(band))
	for i, path := range band {
		if path == nil || !tkIsNewAPICandidateAccount(path.account) {
			continue
		}
		if path.sticky && !spillSticky {
			// A sticky session that landed on an interactive Reserve account
			// before crossing burst threshold steps behind the 80% burst subset.
			if burstPartition == nil || burstPartition.tier(path.account.ID) < tkNewAPIBurstTierReserve {
				continue
			}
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
	if burstPartition != nil {
		sort.SliceStable(peers, func(i, j int) bool {
			return burstPartition.tier(peers[i].account.ID) < burstPartition.tier(peers[j].account.ID)
		})
	}
	for i, pos := range positions {
		band[pos] = peers[i]
	}
}
