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
	// SettingKeyCandidateOpenAIOAuthIdleLRUEnabled is an opt-out runtime kill-switch
	// (default true; set to literal "false" in settings to disable without restart).
	SettingKeyCandidateOpenAIOAuthIdleLRUEnabled = "candidate_openai_oauth_idle_lru_enabled"

	tkCandidateOpenAIOAuthIdleLRUCacheTTL  = 60 * time.Second
	tkCandidateOpenAIOAuthIdleLRUErrorTTL  = 5 * time.Second
	tkCandidateOpenAIOAuthIdleLRUDBTimeout = 5 * time.Second

	// Single-account burst spillover fence for OpenAI OAuth sticky sessions:
	// normal interactive/sequential sessions (1..3 concurrent streams and <40%
	// capacity) keep sticky Prompt Cache affinity; once a bursty Key pushes a
	// single OAuth account to >=4 in-flight streams or >=40% occupied capacity
	// while a much cooler same-priority OAuth peer is available, excess
	// concurrent streams silently fan out to idle/LRU peers before triggering
	// upstream 503 overload.
	tkOpenAIOAuthStickySpillMinConcurrency = 4
	tkOpenAIOAuthStickySpillLoadRatio      = 0.40
	tkOpenAIOAuthStickySpillMinSlotRelief  = 3
	tkOpenAIOAuthStickySpillMinRatioRelief = 0.15

	tkOpenAIOAuthWarm7dPercentThreshold = 70.0
	tkOpenAIOAuthHeadroomTieDelta       = 5.0
	tkOpenAIOAuthLRUBucketSeconds       = int64(2)
)

var (
	tkCandidateOpenAIOAuthIdleLRUCache atomic.Value // *tkOptOutFlagCacheEntry
	tkCandidateOpenAIOAuthIdleLRUSF    singleflight.Group
)

func (s *SettingService) IsCandidateOpenAIOAuthIdleLRUEnabled(ctx context.Context) bool {
	if s == nil || s.settingRepo == nil {
		return true
	}
	return tkReadOptOutFlag(ctx, s.settingRepo, tkOptOutFlagSpec{
		key:       SettingKeyCandidateOpenAIOAuthIdleLRUEnabled,
		warnMsg:   "failed to get candidate openai oauth idle-lru setting",
		cache:     &tkCandidateOpenAIOAuthIdleLRUCache,
		sf:        &tkCandidateOpenAIOAuthIdleLRUSF,
		okTTL:     tkCandidateOpenAIOAuthIdleLRUCacheTTL,
		errorTTL:  tkCandidateOpenAIOAuthIdleLRUErrorTTL,
		dbTimeout: tkCandidateOpenAIOAuthIdleLRUDBTimeout,
	})
}

func (r *CandidateRequest) tkIsOpenAIOAuthIdleLRUEnabled(ctx context.Context) bool {
	if r == nil || r.resolver == nil || r.resolver.candidateGateway == nil {
		return true
	}
	return r.resolver.candidateGateway.settingService.IsCandidateOpenAIOAuthIdleLRUEnabled(ctx)
}

func tkIsOpenAIOAuthCandidateAccount(account *Account) bool {
	return account != nil && account.Platform == PlatformOpenAI && account.Type == AccountTypeOAuth
}

// tkCandidatePathLessIgnoringSticky mirrors candidatePathLess up to effective
// priority without the final sticky tie-breaker so a sticky OpenAI OAuth
// account and its non-sticky same-tier peers are evaluated in one equivalence
// band while strictly preserving CompatibilityRank, PreferenceRank,
// TrafficProfileRank, and priority/saturation boundaries (e.g. priority=1 OAuth
// never mixes with priority=50 paid fallback #139).
func tkCandidatePathLessIgnoringSticky(key *APIKey, shape UniversalShape, counts, failureCounts map[int64]int64, a, b *candidateExecutionPath) bool {
	if candidateCompatibilityRank(a) != candidateCompatibilityRank(b) {
		return candidateCompatibilityRank(a) < candidateCompatibilityRank(b)
	}
	if ra, rb := countTokensEndpointRank(shape, a.account), countTokensEndpointRank(shape, b.account); ra != rb {
		return ra < rb
	}
	if candidatePreferenceRank(key, a.account, a.model) != candidatePreferenceRank(key, b.account, b.model) {
		return candidatePreferenceRank(key, a.account, a.model) < candidatePreferenceRank(key, b.account, b.model)
	}
	if ra, rb := candidateTrafficProfileRank(key, a, counts, failureCounts), candidateTrafficProfileRank(key, b, counts, failureCounts); ra != rb {
		return ra < rb
	}
	if ra, rb := candidateModelRoutingRank(a), candidateModelRoutingRank(b); ra != rb {
		return ra < rb
	}
	pa, pb := candidateSelectionEffectivePriority(a.account, counts, failureCounts, a.model), candidateSelectionEffectivePriority(b.account, counts, failureCounts, b.model)
	return pa < pb
}

func tkCandidatePathSameBandIgnoringSticky(key *APIKey, shape UniversalShape, counts, failureCounts map[int64]int64, a, b *candidateExecutionPath) bool {
	return !tkCandidatePathLessIgnoringSticky(key, shape, counts, failureCounts, a, b) &&
		!tkCandidatePathLessIgnoringSticky(key, shape, counts, failureCounts, b, a)
}

func tkShouldSpillStickyOpenAIOAuth(stickyAcc *Account, stickyLoad *AccountLoadInfo, minPeerInFlight int, minPeerRatio float64, hasPeer bool) bool {
	if !hasPeer || stickyAcc == nil || stickyLoad == nil || stickyAcc.Concurrency <= 0 {
		return false
	}
	inFlight := stickyLoad.CurrentConcurrency
	ratio := float64(inFlight) / float64(stickyAcc.Concurrency)
	if inFlight < tkOpenAIOAuthStickySpillMinConcurrency && ratio < tkOpenAIOAuthStickySpillLoadRatio {
		return false
	}
	return (inFlight-minPeerInFlight) >= tkOpenAIOAuthStickySpillMinSlotRelief ||
		(minPeerRatio+tkOpenAIOAuthStickySpillMinRatioRelief) <= ratio
}

func tkFreshOpenAIOAuth7dUsedPercent(account *Account, now time.Time) (float64, bool) {
	if account == nil || len(account.Extra) == 0 || openAIQuotaHeadroomSnapshotStale(account.Extra, now) {
		return 0, false
	}
	_, window7d := openAICanonicalQuotaWindows(account.Extra, now)
	if !window7d.hasUsed || window7d.reset {
		return 0, false
	}
	return window7d.usedPercent, true
}

func tkOpenAIOAuthPeerBetter(now time.Time, loads map[int64]*AccountLoadInfo, a, b *Account) bool {
	if a == nil || b == nil {
		return a != nil
	}
	ratioA := float64(loads[a.ID].CurrentConcurrency) / float64(a.Concurrency)
	ratioB := float64(loads[b.ID].CurrentConcurrency) / float64(b.Concurrency)
	if math.Abs(ratioA-ratioB) > 1e-9 {
		return ratioA < ratioB
	}

	used7dA, ok7dA := tkFreshOpenAIOAuth7dUsedPercent(a, now)
	used7dB, ok7dB := tkFreshOpenAIOAuth7dUsedPercent(b, now)
	warmA := ok7dA && used7dA >= tkOpenAIOAuthWarm7dPercentThreshold
	warmB := ok7dB && used7dB >= tkOpenAIOAuthWarm7dPercentThreshold
	if warmA != warmB {
		return !warmA
	}

	switch {
	case a.LastUsedAt == nil && b.LastUsedAt != nil:
		return true
	case a.LastUsedAt != nil && b.LastUsedAt == nil:
		return false
	case a.LastUsedAt != nil && b.LastUsedAt != nil:
		aBucket := a.LastUsedAt.Unix() / tkOpenAIOAuthLRUBucketSeconds
		bBucket := b.LastUsedAt.Unix() / tkOpenAIOAuthLRUBucketSeconds
		if aBucket != bBucket {
			return aBucket < bBucket
		}
	}

	if ok7dA && ok7dB {
		bucketA := int(used7dA / tkOpenAIOAuthHeadroomTieDelta)
		bucketB := int(used7dB / tkOpenAIOAuthHeadroomTieDelta)
		if bucketA != bucketB {
			return bucketA < bucketB
		}
	}
	return false
}

// tkOrderOpenAIOAuthPoolByIdleAndLRU upgrades CandidateRequest's intra-band
// OpenAI OAuth selection in two ways:
//  1. Stateless requests and post-503 failover selections (!hasSoftAffinity or
//     cleared sticky) rank healthy same-priority OpenAI OAuth peers by lowest
//     occupied concurrency ratio -> cool 7d quota headroom -> least-recently-
//     scheduled (LastUsedAt nil/oldest), instead of blind random selection.
//  2. Bursty keys sharing a sticky session silently spill excess concurrent
//     streams onto idle/LRU same-priority OpenAI OAuth peers once the sticky
//     account crosses the soft burst fence (>=4 in-flight or >=40% load), while
//     normal low-concurrency sessions keep sticky Prompt Cache affinity.
func (r *CandidateRequest) tkOrderOpenAIOAuthPoolByIdleAndLRU(
	ctx context.Context,
	pool []*candidateExecutionPath,
	loads map[int64]*AccountLoadInfo,
	counts, failureCounts map[int64]int64,
) {
	if r == nil || r.continuationAccountID > 0 || len(pool) <= 1 || len(loads) == 0 {
		return
	}
	if !r.tkIsOpenAIOAuthIdleLRUEnabled(ctx) {
		return
	}

	now := time.Now()
	var userID, apiKeyID int64
	if r.key != nil {
		userID = r.key.UserID
		apiKeyID = r.key.ID
	}
	scope, hasScope := tkResolveOpenAIBurstScope(apiKeyID, userID)
	observe := !r.openAIBurstTracked
	r.openAIBurstTracked = true
	burstCaller := hasScope &&
		r.tkIsOpenAIOAuthBurstFairShareEnabled(ctx) &&
		tkObserveAndIsOpenAIBurstCallerScope(scope, observe, now)
	homeAffinityEnabled := !burstCaller &&
		apiKeyID > 0 &&
		r.tkIsOpenAIOAuthKeyHomeAffinityEnabled(ctx)
	for start := 0; start < len(pool); {
		end := start + 1
		for end < len(pool) && tkCandidatePathSameBandIgnoringSticky(r.key, r.shape, counts, failureCounts, pool[start], pool[end]) {
			end++
		}
		tkOrderOpenAIOAuthBandWithAffinity(now, pool[start:end], loads, scope.id, apiKeyID, burstCaller, homeAffinityEnabled)
		start = end
	}
}

func tkOrderOpenAIOAuthBandWithAffinity(now time.Time, band []*candidateExecutionPath, loads map[int64]*AccountLoadInfo, scopeID, apiKeyID int64, burstCaller, homeAffinityEnabled bool) {
	if len(band) <= 1 {
		return
	}

	var stickyPath *candidateExecutionPath
	var stickyLoad *AccountLoadInfo
	hasPeer := false
	minPeerInFlight := 0
	minPeerRatio := 0.0

	for _, path := range band {
		if path == nil || !tkIsOpenAIOAuthCandidateAccount(path.account) {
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
		ratio := float64(load.CurrentConcurrency) / float64(path.account.Concurrency)
		if !hasPeer || ratio < minPeerRatio || (math.Abs(ratio-minPeerRatio) <= 1e-9 && load.CurrentConcurrency < minPeerInFlight) {
			hasPeer = true
			minPeerRatio = ratio
			minPeerInFlight = load.CurrentConcurrency
		}
	}

	spillSticky := false
	if stickyPath != nil {
		spillSticky = tkShouldSpillStickyOpenAIOAuth(stickyPath.account, stickyLoad, minPeerInFlight, minPeerRatio, hasPeer)
	}

	var burstPartition *tkOpenAIOAuthBurstPartition
	if burstCaller && scopeID > 0 {
		allOAuthIDs := make([]int64, 0, len(band))
		for _, path := range band {
			if path == nil || !tkIsOpenAIOAuthCandidateAccount(path.account) || candidateFull(path.account, loads) {
				continue
			}
			allOAuthIDs = append(allOAuthIDs, path.account.ID)
		}
		burstPartition = tkComputeOpenAIOAuthBurstPartition(allOAuthIDs, scopeID)
	}

	positions := make([]int, 0, len(band))
	peers := make([]*candidateExecutionPath, 0, len(band))
	for i, path := range band {
		if path == nil || !tkIsOpenAIOAuthCandidateAccount(path.account) {
			continue
		}
		if path.sticky && !spillSticky {
			// A sticky session that landed on an interactive Reserve account
			// before crossing the burst threshold must still step behind the
			// burst subset once the caller enters Burst-Lane fencing.
			if burstPartition == nil || burstPartition.tier(path.account.ID) < tkOpenAIBurstTierReserve {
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
		return tkOpenAIOAuthPeerBetter(now, loads, peers[i].account, peers[j].account)
	})
	if burstPartition != nil {
		sort.SliceStable(peers, func(i, j int) bool {
			return burstPartition.tier(peers[i].account.ID) < burstPartition.tier(peers[j].account.ID)
		})
	} else if homeAffinityEnabled && stickyPath == nil && apiKeyID > 0 {
		sort.SliceStable(peers, func(i, j int) bool {
			ci := tkIsCoolOpenAIOAuthPeer(now, peers[i].account, loads[peers[i].account.ID])
			cj := tkIsCoolOpenAIOAuthPeer(now, peers[j].account, loads[peers[j].account.ID])
			if ci != cj {
				return ci
			}
			if !ci {
				return false
			}
			hi := tkOpenAIOAuthKeyHomeAffinityHash(apiKeyID, peers[i].account.ID)
			hj := tkOpenAIOAuthKeyHomeAffinityHash(apiKeyID, peers[j].account.ID)
			if hi != hj {
				return hi < hj
			}
			return peers[i].account.ID < peers[j].account.ID
		})
	}
	for i, pos := range positions {
		band[pos] = peers[i]
	}
}
