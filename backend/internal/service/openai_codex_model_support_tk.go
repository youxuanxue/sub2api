package service

import "strings"

// isOpenAICodexClaudeModel identifies the known foreign family rejected by
// ChatGPT/Codex. Both empty-mapping admission and resolved Plan checks use it;
// explicit aliases must be resolved before applying the supply negative.
func isOpenAICodexClaudeModel(model string) bool {
	return strings.HasPrefix(strings.ToLower(lastOpenAIModelSegment(model)), "claude-")
}

// Apply retirement to the mapped model before wire alias expansion.
func openAICodexSupportsResolvedModel(account *Account, resolvedModel string) bool {
	if account == nil || (!account.IsOpenAIOAuthLike() && !account.IsShadow()) {
		return true
	}
	return !isOpenAICodexClaudeModel(resolvedModel) && !isRetiredOpenAISubscriptionModel(account, lastOpenAIModelSegment(resolvedModel))
}

// Match the forwarding owner's mapping/passthrough behavior, rather than
// rejecting the raw client alias before an explicit supported remap.
func openAICodexSupportsRequestedModel(account *Account, requestedModel string) bool {
	if account == nil || (!account.IsOpenAIOAuthLike() && !account.IsShadow()) {
		return true
	}
	resolved := resolveOpenAIAccountUpstreamModelForRequest(account, requestedModel, false)
	return openAICodexSupportsResolvedModel(account, resolved)
}
