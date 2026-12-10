package service

import (
	"context"
	"strings"
)

const tkKiroNativeModelPenalty = 1000

func tkShouldClearStickyForKiroModelMismatch(account *Account, requestedModel string) bool {
	if account == nil || strings.TrimSpace(requestedModel) == "" {
		return false
	}
	if !tkIsKiroMixedSupply(account) {
		return false
	}
	return !kiroSupportsModel(requestedModel)
}

func tkIsKiroMixedSupply(account *Account) bool {
	if account == nil {
		return false
	}

	return account.IsKiro() && account.IsMixedSchedulingEnabled()
}

// tkKiroSelectionPenalty returns a bounded ranking penalty for mirror
// stubs (and mixed Kiro OAuth) on models outside the Kiro catalog when the model
// is otherwise valid on native Anthropic relays.
func tkKiroSelectionPenalty(account *Account, requestedModel string) int {
	if account == nil || !tkIsKiroMixedSupply(account) {
		return 0
	}
	requestedModel = strings.TrimSpace(requestedModel)
	if requestedModel == "" {
		return 0
	}
	if kiroSupportsModel(requestedModel) {
		return 0
	}
	if !tkIsForwardableAnthropicModelName(requestedModel) {
		return 0
	}
	return tkKiroNativeModelPenalty
}

// computeAnthropicKiroPenalties folds native-first preference and
// traffic-profile coding_interactive Kiro preference into the existing
// saturationPenalty slot.
func computeAnthropicKiroPenalties(ctx context.Context, candidates []accountWithLoad, requestedModel string) {
	if len(candidates) == 0 || strings.TrimSpace(requestedModel) == "" {
		return
	}
	preferKiro := false
	if decision, ok := TrafficProfileDecisionFromContext(ctx); ok && decision != nil &&
		decision.Mode == TrafficProfileModeEnforce &&
		decision.PreferKiro &&
		decision.RoutingPreference != RoutingPreferenceTokenseaFirst &&
		kiroSupportsModel(requestedModel) {
		preferKiro = true
	}
	for i := range candidates {
		penalty := tkKiroSelectionPenalty(candidates[i].account, requestedModel)
		if penalty > candidates[i].saturationPenalty {
			candidates[i].saturationPenalty = penalty
		}
		if preferKiro && candidates[i].account != nil && !candidates[i].account.IsKiro() {
			candidates[i].saturationPenalty += tkTrafficProfilePreferKiroPenalty
		}
	}
}
