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
	// SettingKeyCandidateKiroIdleLRUEnabled is an opt-out runtime kill-switch
	// (default true; set to literal "false" in settings to disable without restart).
	SettingKeyCandidateKiroIdleLRUEnabled = "candidate_kiro_idle_lru_enabled"

	tkCandidateKiroIdleLRUCacheTTL  = 60 * time.Second
	tkCandidateKiroIdleLRUErrorTTL  = 5 * time.Second
	tkCandidateKiroIdleLRUDBTimeout = 5 * time.Second

	// Human-like single-account concurrency fence for Kiro accounts:
	// normal single-stream IDE coding keeps sticky Prompt Cache affinity; once a
	// burst pushes >=2 concurrent in-flight streams (or >=60% load) onto one Kiro
	// account while a cooler same-band Kiro peer exists, excess requests fan out
	// across idle/LRU peers to stay close to natural human IDE pacing.
	tkKiroStickySpillMinConcurrency = 2
	tkKiroStickySpillLoadRatio      = 0.60
	tkKiroStickySpillMinSlotRelief  = 1
	tkKiroLRUBucketSeconds          = int64(5)
)

var (
	tkCandidateKiroIdleLRUCache atomic.Value // *tkOptOutFlagCacheEntry
	tkCandidateKiroIdleLRUSF    singleflight.Group
)

func (s *SettingService) IsCandidateKiroIdleLRUEnabled(ctx context.Context) bool {
	if s == nil || s.settingRepo == nil {
		return true
	}
	return tkReadOptOutFlag(ctx, s.settingRepo, tkOptOutFlagSpec{
		key:       SettingKeyCandidateKiroIdleLRUEnabled,
		warnMsg:   "failed to get candidate kiro idle-lru setting",
		cache:     &tkCandidateKiroIdleLRUCache,
		sf:        &tkCandidateKiroIdleLRUSF,
		okTTL:     tkCandidateKiroIdleLRUCacheTTL,
		errorTTL:  tkCandidateKiroIdleLRUErrorTTL,
		dbTimeout: tkCandidateKiroIdleLRUDBTimeout,
	})
}

func (r *CandidateRequest) tkIsKiroIdleLRUEnabled(ctx context.Context) bool {
	if r == nil || r.resolver == nil || r.resolver.candidateGateway == nil {
		return true
	}
	return r.resolver.candidateGateway.settingService.IsCandidateKiroIdleLRUEnabled(ctx)
}

func tkIsKiroCandidateAccount(account *Account) bool {
	return account != nil && account.IsKiro()
}

func tkShouldSpillStickyKiro(stickyAcc *Account, stickyLoad *AccountLoadInfo, minPeerInFlight int, hasPeer bool) bool {
	if !hasPeer || stickyAcc == nil || stickyLoad == nil || stickyAcc.Concurrency <= 0 {
		return false
	}
	inFlight := stickyLoad.CurrentConcurrency
	ratio := float64(inFlight) / float64(stickyAcc.Concurrency)
	if inFlight < tkKiroStickySpillMinConcurrency && ratio < tkKiroStickySpillLoadRatio {
		return false
	}
	return (inFlight - minPeerInFlight) >= tkKiroStickySpillMinSlotRelief
}

func tkKiroPeerBetter(loads map[int64]*AccountLoadInfo, a, b *Account) bool {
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
		aBucket := a.LastUsedAt.Unix() / tkKiroLRUBucketSeconds
		bBucket := b.LastUsedAt.Unix() / tkKiroLRUBucketSeconds
		if aBucket != bBucket {
			return aBucket < bBucket
		}
	}
	return false
}

// tkOrderKiroPoolByIdleAndLRU spreads concurrent bursts and stateless requests
// across healthy same-band Kiro accounts by lowest occupancy ratio and LRU,
// while keeping single-stream coding sessions sticky for Prompt Cache.
func (r *CandidateRequest) tkOrderKiroPoolByIdleAndLRU(
	ctx context.Context,
	pool []*candidateExecutionPath,
	loads map[int64]*AccountLoadInfo,
	counts, failureCounts map[int64]int64,
) {
	if r == nil || r.continuationAccountID > 0 || len(pool) <= 1 || len(loads) == 0 {
		return
	}
	if !r.tkIsKiroIdleLRUEnabled(ctx) {
		return
	}
	for start := 0; start < len(pool); {
		end := start + 1
		for end < len(pool) && tkCandidatePathSameBandIgnoringSticky(r.key, r.shape, counts, failureCounts, pool[start], pool[end]) {
			end++
		}
		tkOrderKiroBand(pool[start:end], loads)
		start = end
	}
}

func tkOrderKiroBand(band []*candidateExecutionPath, loads map[int64]*AccountLoadInfo) {
	if len(band) <= 1 {
		return
	}
	var stickyPath *candidateExecutionPath
	var stickyLoad *AccountLoadInfo
	hasPeer := false
	minPeerInFlight := 0

	for _, path := range band {
		if path == nil || !tkIsKiroCandidateAccount(path.account) {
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
		spillSticky = tkShouldSpillStickyKiro(stickyPath.account, stickyLoad, minPeerInFlight, hasPeer)
	}

	positions := make([]int, 0, len(band))
	peers := make([]*candidateExecutionPath, 0, len(band))
	for i, path := range band {
		if path == nil || !tkIsKiroCandidateAccount(path.account) {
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
		return tkKiroPeerBetter(loads, peers[i].account, peers[j].account)
	})
	for i, pos := range positions {
		band[pos] = peers[i]
	}
}
