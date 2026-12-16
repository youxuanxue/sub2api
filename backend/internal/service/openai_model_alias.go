package service

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

func lastOpenAIModelSegment(model string) string {
	model = strings.TrimSpace(model)
	if model == "" {
		return ""
	}
	if strings.Contains(model, "/") {
		parts := strings.Split(model, "/")
		model = parts[len(parts)-1]
	}
	return strings.TrimSpace(model)
}

// isOpenAIGPT56Model 判断是否 GPT-5.6 系列模型；入参可为原始模型名
// （含大小写/路径/后缀变体）或已归一化的基名，两者均能正确识别。
func isOpenAIGPT56Model(model string) bool {
	normalized := canonicalizeOpenAIModelAliasSpelling(model)
	if normalized == "gpt-5.6" {
		return true
	}
	if suffix, ok := strings.CutPrefix(normalized, "gpt-5.6-"); ok && (suffix == "max" || isKnownCodexModelSuffix(suffix)) {
		return true
	}
	for _, prefix := range []string{"gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna"} {
		if normalized == prefix || strings.HasPrefix(normalized, prefix+"-") {
			return true
		}
	}
	return false
}

// isOpenAIGPT6AstraModel reports GPT-6 Astra and dated/provider-prefixed variants.
// The public "gpt-6" alias routes to Astra; unrelated GPT-6 families stay excluded.
func isOpenAIGPT6AstraModel(model string) bool {
	normalized := canonicalizeOpenAIModelAliasSpelling(model)
	if normalized == "" {
		normalized = strings.ToLower(lastOpenAIModelSegment(model))
	}
	return normalized == "gpt-6" || normalized == "gpt-6-astra" || strings.HasPrefix(normalized, "gpt-6-astra-")
}

// CanonicalizeOpenAICompatRoutingModel normalizes OpenAI-compat model ids for
// account selection, channel restriction, and negative-cache keys. Wire spellings
// such as gpt5.4-mini collapse to gpt-5.4-mini; legacy Codex ids route to the
// OAuth-served spark wire id; non-OpenAI ids pass through trimmed.
func CanonicalizeOpenAICompatRoutingModel(model string) string {
	trimmed := strings.TrimSpace(model)
	if trimmed == "" {
		return ""
	}
	normalized := trimmed
	if canonical := canonicalizeOpenAIModelAliasSpelling(trimmed); canonical != "" {
		normalized = canonical
	}
	if alias := resolveOpenAICompatRoutingAlias(normalized); alias != "" {
		return alias
	}
	return normalized
}

func canonicalizeOpenAIModelAliasSpelling(model string) string {
	return openai.CanonicalizeOpenAIModelAliasSpelling(model)
}

func resolveOpenAICompatRoutingAlias(model string) string {
	model = strings.TrimSpace(model)
	if model == "" {
		return ""
	}
	// Wire entitlement remaps live only in remapOpenAICodexWireModel /
	// codexModelMap. Do not maintain a second GPT hand map here (SSOT).
	if target := normalizeKnownOpenAICodexModel(model); target != "" {
		return target
	}
	return model
}

// normalizeKnownOpenAICodexModel is the scheduling/routing view of the Codex
// wire owner. It only normalizes spelling then delegates to
// remapOpenAICodexWireModel — never a parallel GPT switch (SSOT).
func normalizeKnownOpenAICodexModel(model string) string {
	if stripped, ok := applyOpenAICompatContextWindowModelAlias(model); ok {
		model = stripped
	}
	normalized := canonicalizeOpenAIModelAliasSpelling(model)
	if normalized == "" {
		normalized = strings.ToLower(lastOpenAIModelSegment(model))
	}
	if normalized == "" {
		return ""
	}
	return remapOpenAICodexWireModel(normalized)
}

// settleOpenAIBillingFromUpstream prefers the price card of the model actually
// admitted upstream. ChatGPT Codex entitlement remaps (gpt-5.4→terra,
// mini→luna) therefore settle on Terra/Luna; API-key identity paths that still
// send gpt-5.4 keep the gpt-5.4 card.
func settleOpenAIBillingFromUpstream(billingModel, upstreamModel string) string {
	if settled := normalizeOpenAIBillingModel(upstreamModel); settled != "" {
		return settled
	}
	if settled := normalizeOpenAIBillingModel(billingModel); settled != "" {
		return settled
	}
	return billingModel
}

// normalizeOpenAIBillingModel maps OpenAI/Codex ids to settlement price keys.
// Prefer the admitted upstream / wire id when callers pass it (see
// resolveOpenAIForwardMappedModels): gpt-5.6-terra and gpt-5.6-luna settle on
// themselves. Client-facing gpt-5.4 / gpt-5.4-mini ids keep their own cards for
// API-key paths that still send those wire ids unchanged.
func normalizeOpenAIBillingModel(model string) string {
	normalized := canonicalizeOpenAIModelAliasSpelling(model)
	if normalized == "" {
		normalized = strings.ToLower(lastOpenAIModelSegment(model))
	}
	if normalized == "" {
		return ""
	}

	if base := openai.GPT63ModelID(normalized); base != "" {
		return base
	}
	if openai.IsGPT62AstraModelSpelling(normalized) {
		return "gpt-6.2-astra"
	}
	if openai.IsGPT62SolModelSpelling(normalized) {
		return "gpt-6.2-sol"
	}
	if openai.IsGPT61TerraModelSpelling(normalized) {
		return "gpt-6.1-terra"
	}
	if openai.IsGPT61SolModelSpelling(normalized) {
		return "gpt-6.1-sol"
	}
	if openai.IsGPT6SolOrLunaModelSpelling(normalized) {
		if strings.HasPrefix(normalized, "gpt-6-sol") {
			return "gpt-6-sol"
		}
		return "gpt-6-luna"
	}
	switch {
	case strings.Contains(normalized, "gpt-5.6-luna"):
		return "gpt-5.6-luna"
	case strings.Contains(normalized, "gpt-5.6-terra"):
		return "gpt-5.6-terra"
	case strings.Contains(normalized, "gpt-5.6-chat-latest"),
		strings.Contains(normalized, "gpt-5.6-sol"),
		normalized == "gpt-5.6":
		return "gpt-5.6-sol"
	case strings.HasPrefix(normalized, "gpt-5.6-"):
		suffix := strings.TrimPrefix(normalized, "gpt-5.6-")
		if suffix == "max" || isKnownCodexModelSuffix(suffix) {
			return "gpt-5.6-sol"
		}
		return ""
	case isOpenAIGPT6AstraModel(normalized):
		return "gpt-6-astra"
	case strings.Contains(normalized, "gpt-5.5-pro"):
		return "gpt-5.5"
	case strings.Contains(normalized, "gpt-5.5"):
		return "gpt-5.5"
	case strings.Contains(normalized, "gpt-5.4-mini"):
		return "gpt-5.4-mini"
	case strings.Contains(normalized, "gpt-5.4-nano"):
		return "gpt-5.4-nano"
	case strings.Contains(normalized, "gpt-5.4"):
		return "gpt-5.4"
	case strings.Contains(normalized, "gpt-5.2"):
		return "gpt-5.2"
	// Retired spark spellings keep the historical spark price card.
	case strings.Contains(normalized, "gpt-5.3-codex-spark"):
		return "gpt-5.3-codex-spark"
	case strings.Contains(normalized, "gpt-5.3-codex"):
		return "gpt-5.3-codex-spark"
	case strings.Contains(normalized, "gpt-5-codex"):
		return "gpt-5.3-codex-spark"
	case normalized == "gpt-5.3":
		return "gpt-5.3-codex-spark"
	case normalized == "codex-auto-review", normalized == "gpt-6.3-astra":
		return normalized
	case strings.Contains(normalized, "codex"):
		return "gpt-5.3-codex-spark"
	case strings.Contains(normalized, "gpt-5-chat"):
		return "gpt-5.5"
	case normalized == "gpt-5":
		return "gpt-5.5"
	case strings.Contains(normalized, "gpt-5"):
		// Legacy gpt-5.1 / gpt-5-mini / etc. keep the gpt-5.4 settlement owner.
		return "gpt-5.4"
	default:
		return ""
	}
}

func appendUsageBillingModelCandidate(candidates []string, seen map[string]struct{}, model string) []string {
	trimmed := strings.TrimSpace(model)
	if trimmed == "" {
		return candidates
	}
	add := func(candidate string) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			return
		}
		key := strings.ToLower(candidate)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		candidates = append(candidates, candidate)
	}

	add(trimmed)
	if canonical := canonicalizeOpenAIModelAliasSpelling(trimmed); canonical != "" {
		add(canonical)
	}
	if normalized := normalizeOpenAIBillingModel(trimmed); normalized != "" {
		add(normalized)
	}
	return candidates
}

func usageBillingModelCandidates(primary string, alternates ...string) []string {
	seen := make(map[string]struct{}, 1+len(alternates))
	candidates := appendUsageBillingModelCandidate(nil, seen, primary)
	for _, alternate := range alternates {
		candidates = appendUsageBillingModelCandidate(candidates, seen, alternate)
	}
	return candidates
}

func firstUsageBillingModel(candidates []string) string {
	for _, candidate := range candidates {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func isOpenAIGPT6Model(model string) bool {
	return openai.GPT63ModelID(model) != "" || openai.IsGPT61TerraModelSpelling(model) || isOpenAIGPT6AstraModel(model) ||
		openai.IsGPT6SolOrLunaModelSpelling(model) || openai.IsGPT61SolModelSpelling(model) ||
		openai.IsGPT62SolModelSpelling(model) || openai.IsGPT62AstraModelSpelling(model)
}
