package service

import "strings"

// TK: pre-flight HOLD estimates. These helpers price the caller-provided
// reserve inputs using conservative unit prices. Token holds are a true upper
// bound only when the caller passes a real output ceiling; callers may
// deliberately pass a lower default reserve for omitted ceilings to avoid
// rejecting ordinary traffic on stale low-balance snapshots. Exact settlement
// remains the source of truth for the final bill.

// EstimateTokenHold returns the reserve amount for a token-billed request
// (chat / responses / messages; embeddings pass maxOutputTokens=0).
//
// Conservative construction vs. computeTokenBreakdown's actual formula:
//   - input side: every prompt token is priced at the MAX of all input-side
//     unit prices (input / cache-creation 5m / 1h / priority). At billing time
//     each token is one of input | cache_read | cache_creation; cache_read is
//     the cheapest and cache_creation the dearest, so max() dominates any split.
//   - output side: the caller-provided maxOutputTokens, CLAMPED to the model's
//     own catalog output ceiling (pricing.MaxOutputTokens) because the upstream
//     cannot emit more than that however large a ceiling the client asks for,
//     at the MAX of output / priority-output / image-output unit price. This is
//     a hard upper bound only when maxOutputTokens came from an explicit client
//     ceiling.
//   - long-context: applied whenever promptTokens COULD cross the model
//     threshold (actual triggers on input+cache_read ≤ promptTokens, so this is
//     a safe over-approximation).
//   - service tier: priority/fast resolve to the priority UNIT prices already
//     taken by the max() above, so the tier multiplier must NOT be applied on
//     top of them — computeTokenBreakdown picks exactly ONE of the two
//     (billing_service.go:996-1011), and multiplying both double-counted the
//     dearest tier 2× and was the dominant term in oversized reserves. Only the
//     multiplier branch that billing can actually combine with these units
//     (i.e. a configured FastMultiplier, or a non-priority tier such as flex,
//     or `ultrafast`, which resolves to a multiplier rather than priority units)
//     is applied here.
//   - reasoning effort: the premium calculateTokenCost applies after
//     computeTokenBreakdown. An omitted effort reserves 1x, mirroring
//     settlement exactly — group policy never injects an effort into an
//     absent field (ApplyReasoningEffortPolicy, "Omitted values remain
//     untouched").
//   - DeepSeek peak/valley: catalog list prices are off-peak; settlement
//     scales by PeakMultiplier during windows. The hold always carries that
//     peak factor (not MultiplierAt(now)) so a reserve taken off-peak still
//     covers settlement that lands in a peak window.
func (s *BillingService) EstimateTokenHold(model, serviceTier, reasoningEffort string, promptTokens, maxOutputTokens int, rateMultiplier float64) (float64, error) {
	pricing, err := s.GetModelPricing(model) // already carries long-context policy
	if err != nil {
		return 0, err
	}
	pricing = tkDeepSeekHoldUpperBoundPricing(model, pricing, PricingSourceFallback)
	return estimateTokenHoldFromPricing(model, serviceTier, reasoningEffort, promptTokens, maxOutputTokens, rateMultiplier, pricing, 1.0)
}

// EstimateTokenHoldResolved prices a token hold from the same ResolvedPricing
// settlement will use (group/channel BasePricing + intervals), and multiplies
// by the dearest configured channel TimePricing period when Source is channel.
// Catalog-only callers keep using EstimateTokenHold.
func (s *BillingService) EstimateTokenHoldResolved(
	model, serviceTier, reasoningEffort string,
	promptTokens, maxOutputTokens int,
	rateMultiplier float64,
	resolved *ResolvedPricing,
	resolver *ModelPricingResolver,
) (float64, error) {
	if resolved == nil || resolver == nil || resolved.Mode != BillingModeToken {
		return s.EstimateTokenHold(model, serviceTier, reasoningEffort, promptTokens, maxOutputTokens, rateMultiplier)
	}
	// Prefer the interval that matches the reserved prompt size (settlement
	// with long-context enabled does the same). Across intervals, take the
	// max of every unit price the hold formula reads so a cheaper first-tier
	// base cannot under-reserve a higher-context request.
	base := resolver.GetIntervalPricing(resolved, promptTokens)
	if base == nil {
		base = resolved.BasePricing
	}
	if base == nil {
		return s.EstimateTokenHold(model, serviceTier, reasoningEffort, promptTokens, maxOutputTokens, rateMultiplier)
	}
	pricing := holdUpperBoundPricingAcrossIntervals(resolved, base)
	pricing = tkDeepSeekHoldUpperBoundPricing(model, pricing, resolved.Source)
	return estimateTokenHoldFromPricing(
		model, serviceTier, reasoningEffort,
		promptTokens, maxOutputTokens, rateMultiplier,
		pricing, maxChannelTimeHoldMultiplier(resolved),
	)
}

func estimateTokenHoldFromPricing(
	model, serviceTier, reasoningEffort string,
	promptTokens, maxOutputTokens int,
	rateMultiplier float64,
	pricing *ModelPricing,
	timeMultiplier float64,
) (float64, error) {
	if pricing == nil {
		return 0, ErrModelPricingUnavailable
	}
	if promptTokens < 0 {
		promptTokens = 0
	}
	if maxOutputTokens < 0 {
		maxOutputTokens = 0
	}
	// A client ceiling above the model's own catalog output limit is not
	// reservable cost: the upstream physically cannot bill beyond that limit, so
	// honoring an arbitrarily large max_output_tokens verbatim pinned a large
	// share of the user's balance for output that could never be produced.
	// Resolved via the registry (alias-aware) rather than a ModelPricing field,
	// so an alias and its owner clamp identically — see tkRegistryMaxOutputTokens.
	if outputCeiling := tkRegistryMaxOutputTokens(model); outputCeiling > 0 && maxOutputTokens > outputCeiling {
		maxOutputTokens = outputCeiling
	}
	// Only clamp promptTokens when the catalog max_input_tokens strictly exceeds
	// every long-context/interval threshold. Some models (e.g. claude-sonnet-4 /
	// claude-sonnet-4-5) list a 200k base max_input_tokens while also declaring
	// above_200k pricing intervals; clamping those to 200k would under-reserve
	// valid >200k beta-context requests.
	if inputCeiling := tkRegistryMaxInputTokens(model); inputCeiling > 0 && promptTokens > inputCeiling &&
		tkHoldInputClampSafe(inputCeiling, pricing) {
		promptTokens = inputCeiling
	}

	// Every input-side unit price billing could select, priority variants
	// included. CacheCreationPricePerTokenPriority must be in this max(): it is
	// the dearest input unit on priority-capable models, and omitting it made the
	// estimate rely on the tier multiplier to cover a cache-creation-heavy
	// priority request.
	unitIn := maxFloat(
		pricing.InputPricePerToken,
		pricing.InputPricePerTokenPriority,
		pricing.ImageInputPricePerToken,
		pricing.CacheCreationPricePerToken,
		pricing.CacheCreationPricePerTokenPriority,
		pricing.CacheCreation5mPrice,
		pricing.CacheCreation1hPrice,
	)
	unitOut := maxFloat(
		pricing.OutputPricePerToken,
		pricing.OutputPricePerTokenPriority,
		pricing.ThinkingOutputPricePerToken,
		pricing.ImageOutputPricePerToken,
	)

	lcIn, lcOut := 1.0, 1.0
	longContextApplies := promptTokens > pricing.LongContextInputThreshold
	if pricing.LongContextThresholdInclusive {
		longContextApplies = promptTokens >= pricing.LongContextInputThreshold
	}
	if pricing.LongContextInputThreshold > 0 && longContextApplies {
		if pricing.LongContextInputMultiplier > 1 {
			lcIn = pricing.LongContextInputMultiplier
		}
		if pricing.LongContextOutputMultiplier > 1 {
			lcOut = pricing.LongContextOutputMultiplier
		}
	}

	// Mirror computeTokenBreakdown's either/or: when the priority unit prices are
	// the ones billing would use, they are already folded into unitIn/unitOut
	// above and carry the tier premium themselves. Applying a tier multiplier as
	// well would charge the premium twice.
	//
	// The either/or holds only for the tiers computeTokenBreakdown actually
	// resolves to those unit prices, i.e. priority/fast. `ultrafast` is NOT one
	// of them (usePriorityServiceTierPricing matches priority/fast only), so
	// settlement bills it as unit price × UltrafastMultiplier — 6x on
	// gpt-6-astra. Suppressing the multiplier for every tier would therefore
	// under-reserve ultrafast by that factor, so it is suppressed on exactly the
	// priority-unit branch and applied otherwise.
	if rateMultiplier < 0 {
		rateMultiplier = 0
	}
	if timeMultiplier < 0 {
		timeMultiplier = 0
	}
	if timeMultiplier == 0 {
		timeMultiplier = 1
	}

	tier := configuredServiceTierMultiplier(serviceTier, pricing)
	if usePriorityServiceTierPricing(serviceTier, pricing) {
		// Priority units already carry the premium; the multiplier branch is
		// unreachable for this tier.
		tier = 1.0
	}

	total := float64(promptTokens)*unitIn*lcIn + float64(maxOutputTokens)*unitOut*lcOut
	return total * tier * reasoningEffortHoldMultiplier(model, reasoningEffort, pricing) * rateMultiplier * timeMultiplier, nil
}

func tkHoldInputClampSafe(inputCeiling int, pricing *ModelPricing) bool {
	if inputCeiling <= 0 || pricing == nil {
		return false
	}
	if pricing.LongContextInputThreshold > 0 && inputCeiling <= pricing.LongContextInputThreshold {
		return false
	}
	for i := range pricing.Intervals {
		if pricing.Intervals[i].MinTokens > 0 && inputCeiling <= pricing.Intervals[i].MinTokens {
			return false
		}
	}
	return true
}

// tkDeepSeekHoldUpperBoundPricing scales catalog DeepSeek units by the policy
// PeakMultiplier so the hold covers settlement that lands in a peak window.
// Channel/group pricing is left untouched — peak/valley does not apply there.
func tkDeepSeekHoldUpperBoundPricing(model string, pricing *ModelPricing, pricingSource string) *ModelPricing {
	if pricing == nil {
		return nil
	}
	policy := loadTkDeepSeekPeakValleyPolicy()
	if pricing.registrySnapshot != nil {
		policy = pricing.registrySnapshot.DeepSeekPeakValley
	}
	if !tkDeepSeekPeakValleyAppliesWithPolicy(policy, model, pricingSource) {
		return pricing
	}
	if policy == nil || policy.PeakMultiplier <= 1 {
		return pricing
	}
	return tkScaleModelPricingByFactor(pricing, policy.PeakMultiplier)
}

// maxChannelTimeHoldMultiplier returns the dearest configured channel
// TimePricing period multiplier. Settlement uses MultiplierAt(pricingAt); the
// hold cannot know that clock, so it takes the max period (default 1 when
// unset). Mirrors resolvedChannelTimeMultiplier's channel-only gate.
func maxChannelTimeHoldMultiplier(resolved *ResolvedPricing) float64 {
	if resolved == nil || resolved.Source != PricingSourceChannel || resolved.channelPricing == nil || resolved.channelPricing.TimePricing == nil {
		return 1
	}
	m := 1.0
	for _, p := range resolved.channelPricing.TimePricing.Periods {
		if p.Multiplier > m {
			m = p.Multiplier
		}
	}
	return m
}

// holdUpperBoundPricingAcrossIntervals folds every interval's unit prices into
// a single ModelPricing whose max()-based hold formula dominates any interval
// settlement could pick for the reserved prompt size.
func holdUpperBoundPricingAcrossIntervals(resolved *ResolvedPricing, base *ModelPricing) *ModelPricing {
	if base == nil {
		return nil
	}
	out := *base
	if resolved == nil || len(resolved.Intervals) == 0 {
		return &out
	}
	for i := range resolved.Intervals {
		overlay := tkOverlayIntervalOntoBasePricing(base, &resolved.Intervals[i], resolved.SupportsCacheBreakdown)
		if overlay == nil {
			continue
		}
		out.InputPricePerToken = maxFloat(out.InputPricePerToken, overlay.InputPricePerToken)
		out.InputPricePerTokenPriority = maxFloat(out.InputPricePerTokenPriority, overlay.InputPricePerTokenPriority)
		out.ImageInputPricePerToken = maxFloat(out.ImageInputPricePerToken, overlay.ImageInputPricePerToken)
		out.CacheCreationPricePerToken = maxFloat(out.CacheCreationPricePerToken, overlay.CacheCreationPricePerToken)
		out.CacheCreationPricePerTokenPriority = maxFloat(out.CacheCreationPricePerTokenPriority, overlay.CacheCreationPricePerTokenPriority)
		out.CacheCreation5mPrice = maxFloat(out.CacheCreation5mPrice, overlay.CacheCreation5mPrice)
		out.CacheCreation1hPrice = maxFloat(out.CacheCreation1hPrice, overlay.CacheCreation1hPrice)
		out.OutputPricePerToken = maxFloat(out.OutputPricePerToken, overlay.OutputPricePerToken)
		out.OutputPricePerTokenPriority = maxFloat(out.OutputPricePerTokenPriority, overlay.OutputPricePerTokenPriority)
		out.ThinkingOutputPricePerToken = maxFloat(out.ThinkingOutputPricePerToken, overlay.ThinkingOutputPricePerToken)
		out.ImageOutputPricePerToken = maxFloat(out.ImageOutputPricePerToken, overlay.ImageOutputPricePerToken)
	}
	return &out
}

// reasoningEffortHoldMultiplier returns the reasoning-effort premium settlement
// will apply on top of computeTokenBreakdown (calculateTokenCost does so via
// tokenKeyReasoningEffortBillingMultiplier, billing_service.go:1021). The hold
// has to carry it or a `max` effort request on a model with a configured premium
// settles above its reserve — Fable 5.1 bills max at 3x by default, so the
// reserve covered a third of the bill and the overdraw guard did not hold.
//
// An omitted effort reserves 1x, mirroring settlement exactly: the premium is
// keyed on the effort finally forwarded, and an absent field stays absent (the
// group policy caps and maps declared values but never injects one — see
// ApplyReasoningEffortPolicy, "Omitted values remain untouched"). Reserving the
// dearest premium for an unspecified effort would re-introduce the oversized
// reserve this path exists to remove.
func reasoningEffortHoldMultiplier(model, reasoningEffort string, pricing *ModelPricing) float64 {
	return tokenKeyReasoningEffortBillingMultiplier(model, reasoningEffort, pricing.ReasoningEffortMultipliers)
}

// EstimateImageHold returns an upper bound on an image-generation request:
// CalculateImageCost over the REQUESTED image count (actual delivers ≤ n) at
// the requested size tier. An empty/unknown size tier is priced as 4K (the
// dearest tier, 2× base) so a request that omits size cannot under-reserve.
func (s *BillingService) EstimateImageHold(model, sizeTier string, n int, groupConfig *ImagePriceConfig, rateMultiplier float64) float64 {
	if n <= 0 {
		n = 1
	}
	if strings.TrimSpace(sizeTier) == "" {
		sizeTier = "4K"
	}
	bd := s.CalculateImageCost(model, sizeTier, n, groupConfig, rateMultiplier)
	if bd == nil {
		return 0
	}
	return bd.ActualCost
}

// EstimateVideoHold returns the same per-request amount used by video settlement.
func (s *BillingService) EstimateVideoHold(model string, seconds int64, rateMultiplier float64, resolution string, groupConfig *VideoPriceConfig, opts *VideoBillingOptions) float64 {
	if seconds <= 0 {
		seconds = int64(VideoBillingDefaultDurationSeconds)
	}
	resolution = NormalizeVideoBillingResolutionForModel(model, resolution)
	bd := s.CalculateVideoCost(model, resolution, 1, int(seconds), groupConfig, rateMultiplier, opts)
	if bd == nil {
		return 0
	}
	return bd.ActualCost
}

// EstimateTTSHold returns an upper bound for character-priced TTS: the request
// input rune count (settlement uses upstream usage.characters when present,
// else the same rune count) billed via CalculateAudioCostForModel.
func (s *BillingService) EstimateTTSHold(model string, characterCount int, groupConfig *audioPriceConfig, rateMultiplier float64) float64 {
	if characterCount <= 0 {
		return 0
	}
	bd := s.CalculateAudioCostForModel(model, "tts", float64(characterCount)/1_000_000.0, groupConfig, rateMultiplier)
	if bd == nil {
		return 0
	}
	return bd.ActualCost
}

// maxFloat returns the largest of the given values (0 for an empty list).
func maxFloat(vs ...float64) float64 {
	m := 0.0
	for _, v := range vs {
		if v > m {
			m = v
		}
	}
	return m
}
