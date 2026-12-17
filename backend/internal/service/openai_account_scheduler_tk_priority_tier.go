package service

import "sort"

// tkOpenAICandidateEffectivePriority returns the candidate's effective
// scheduling priority, falling back to Account.EffectivePriorityForModel when a
// caller constructs openAIAccountCandidateScore directly in unit tests.
func tkOpenAICandidateEffectivePriority(c openAIAccountCandidateScore) int {
	if c.priority != 0 || c.account == nil {
		return c.priority
	}
	return openAIAccountSchedulingPriority(c.account, c.requestedModel)
}

func tkOpenAICandidatePriorityTierKey(c openAIAccountCandidateScore) int {
	tier := tkOpenAICandidateEffectivePriority(c)
	if c.saturationScorePenalty > 0 {
		tier += saturationPriorityPenalty
	}
	return tier
}

func tkIsOpenAIWeightedStickyCandidate(req OpenAIAccountScheduleRequest, c openAIAccountCandidateScore) bool {
	if !req.StickyWeighted || c.account == nil || c.account.ID <= 0 {
		return false
	}
	return (req.StickyPreviousAccountID > 0 && c.account.ID == req.StickyPreviousAccountID) ||
		(req.StickyAccountID > 0 && c.account.ID == req.StickyAccountID)
}

// tkBuildOpenAIPriorityTieredSelectionOrder isolates distinct priority tiers in
// OpenAIAccountScheduler so lower-priority paid fallback accounts (for example
// priority=50 TokenSea relay #139 behind priority=1 OAuth accounts) cannot enter
// Top-K weighted random selection while higher-priority healthy accounts still
// have open concurrency slots, yet remain deterministically available as
// slot-exhaustion fallbacks after all top-tier candidates are tried.
//
// When all candidates share the same effective priority (or any candidate lacks
// an Account pointer), handled=false is returned so callers run the untouched
// upstream path.
func tkBuildOpenAIPriorityTieredSelectionOrder(
	pool []openAIAccountCandidateScore,
	req OpenAIAccountScheduleRequest,
	plan openAIAccountLoadPlan,
) ([]openAIAccountCandidateScore, bool) {
	if len(pool) <= 1 || plan.topK <= 0 {
		return nil, false
	}

	normalized := make([]openAIAccountCandidateScore, len(pool))
	for i, c := range pool {
		if c.account == nil {
			return nil, false
		}
		if c.loadInfo == nil {
			c.loadInfo = &AccountLoadInfo{AccountID: c.account.ID}
		}
		normalized[i] = c
	}

	minPri := tkOpenAICandidateEffectivePriority(normalized[0])
	maxPri := minPri
	bestTier := tkOpenAICandidatePriorityTierKey(normalized[0])
	for i := 1; i < len(normalized); i++ {
		pri := tkOpenAICandidateEffectivePriority(normalized[i])
		if pri < minPri {
			minPri = pri
		}
		if pri > maxPri {
			maxPri = pri
		}
		if tier := tkOpenAICandidatePriorityTierKey(normalized[i]); tier < bestTier {
			bestTier = tier
		}
	}
	if minPri == maxPri {
		return nil, false
	}

	topTier := make([]openAIAccountCandidateScore, 0, len(normalized))
	lowerTiers := make([]openAIAccountCandidateScore, 0, len(normalized))
	for _, candidate := range normalized {
		tier := tkOpenAICandidatePriorityTierKey(candidate)
		if tier == bestTier || (candidate.saturationScorePenalty == 0 && tkIsOpenAIWeightedStickyCandidate(req, candidate)) {
			topTier = append(topTier, candidate)
			continue
		}
		// Keep lower-priority and saturated candidates ordered behind bestTier as
		// soft fallbacks rather than dropping them from selectionOrder.
		lowerTiers = append(lowerTiers, candidate)
	}
	if len(topTier) == 0 {
		return nil, false
	}

	groupTopK := plan.topK
	if groupTopK > len(topTier) {
		groupTopK = len(topTier)
	}
	ranked := selectTopKOpenAICandidates(topTier, groupTopK)

	var primary []openAIAccountCandidateScore
	if req.StickyWeighted {
		for _, stickyID := range []int64{req.StickyPreviousAccountID, req.StickyAccountID} {
			if stickyID <= 0 {
				continue
			}
			for i, candidate := range ranked {
				if candidate.account != nil && candidate.account.ID == stickyID {
					primary = append([]openAIAccountCandidateScore{candidate}, ranked[:i]...)
					primary = append(primary, ranked[i+1:]...)
					break
				}
			}
			if len(primary) > 0 {
				break
			}
		}
	}
	if len(primary) == 0 {
		primary = buildOpenAIWeightedSelectionOrder(ranked, req)
	}

	ordered := make([]openAIAccountCandidateScore, 0, len(topTier)+len(lowerTiers))
	ordered = append(ordered, primary...)

	// Multi-priority pools always exhaust remaining top-tier candidates before
	// stepping down into worse-priority fallback tiers (and preserve any
	// StickyWeighted candidate that did not enter ranked when lowerTiers is empty).
	if groupTopK < len(topTier) {
		selected := make(map[int64]struct{}, len(primary))
		for _, candidate := range primary {
			selected[candidate.account.ID] = struct{}{}
		}
		topOverflow := make([]openAIAccountCandidateScore, 0, len(topTier)-len(primary))
		for _, candidate := range topTier {
			if _, ok := selected[candidate.account.ID]; !ok {
				topOverflow = append(topOverflow, candidate)
			}
		}
		sort.Slice(topOverflow, func(i, j int) bool {
			return isOpenAIAccountCandidateBetter(topOverflow[i], topOverflow[j])
		})
		ordered = append(ordered, topOverflow...)
	}

	if len(lowerTiers) > 0 {
		sort.Slice(lowerTiers, func(i, j int) bool {
			ti, tj := tkOpenAICandidatePriorityTierKey(lowerTiers[i]), tkOpenAICandidatePriorityTierKey(lowerTiers[j])
			if ti != tj {
				return ti < tj
			}
			return isOpenAIAccountCandidateBetter(lowerTiers[i], lowerTiers[j])
		})
		ordered = append(ordered, lowerTiers...)
	}

	return ordered, true
}
