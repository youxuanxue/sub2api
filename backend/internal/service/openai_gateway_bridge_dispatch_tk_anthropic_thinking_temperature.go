package service

import (
	"strings"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// applyNewAPIAnthropicThinkingTemperature normalizes outbound sampling for
// Anthropic-channel new-api relays.
//
// Policy (aligned with Anthropic Opus 5.5 migration + API 2026-10-21):
//   - Models that deprecate sampling (Opus 4.7+/Claude 5.x family, plus
//     claude.RejectsTemperature): omit temperature/top_p/top_k entirely.
//     Pinning to 1 still 400s with "`temperature` is deprecated for this model".
//   - Older Claude with thinking enabled: pin non-1 temperature to 1 so
//     Anthropic does not reject "temperature may only be set to 1 when thinking
//     is enabled".
func applyNewAPIAnthropicThinkingTemperature(account *Account, model string, body []byte) []byte {
	if len(body) == 0 || account == nil || account.ChannelType != newapiconstant.ChannelTypeAnthropic {
		return body
	}
	// Match Chat→Anthropic pinAnthropicThinkingTemperature: omit for the
	// fixed-sampling set (incl. haiku-5-5) plus the broader TK deprecate gate
	// (any sonnet/opus major ≥5, opus 4.7+).
	if tkModelDeprecatesSamplingParams(model) || claude.HasFixedSampling(model) {
		return tkStripTopLevelSamplingFields(body, body)
	}
	if !newAPIClaudeRequestEnablesThinking(model, body) {
		return body
	}
	temperature := gjson.GetBytes(body, "temperature")
	if !temperature.Exists() || (temperature.Type == gjson.Number && temperature.Float() == 1) {
		return body
	}
	next, err := sjson.SetBytes(body, "temperature", 1.0)
	if err != nil {
		return body
	}
	return next
}

func newAPIClaudeRequestEnablesThinking(model string, body []byte) bool {
	model = strings.TrimSpace(model)
	if model == "" || !strings.Contains(strings.ToLower(model), "claude") {
		return false
	}
	// Opus 5.5+ / RejectsTemperature models never reach the pin path
	// (omitted above). Detect thinking for older Claude that still accept
	// temperature=1 under adaptive/thinking.
	if strings.HasSuffix(model, "-thinking") {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(gjson.GetBytes(body, "reasoning_effort").String())) {
	case "low", "medium", "high", "xhigh", "max":
		return true
	}
	switch strings.ToLower(strings.TrimSpace(gjson.GetBytes(body, "reasoning.effort").String())) {
	case "low", "medium", "high", "xhigh", "max":
		return true
	}
	switch strings.ToLower(strings.TrimSpace(gjson.GetBytes(body, "thinking.type").String())) {
	case "enabled", "adaptive", "between_tools":
		return true
	}
	return gjson.GetBytes(body, "reasoning.max_tokens").Int() > 0
}
