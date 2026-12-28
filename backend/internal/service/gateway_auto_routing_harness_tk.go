package service

import (
	"sort"
	"strings"

	"github.com/tidwall/gjson"
)

const (
	// TKAutoRouteHeaderClientHarness exposes the detected client Harness
	// fingerprint transparently when Autopilot routes an Agent request.
	TKAutoRouteHeaderClientHarness = "X-TokenKey-Client-Harness"

	// Canonical client Harness fingerprints (aligned with Meta-Harness 2027 blueprint).
	TKClientHarnessClaudeCode = "claude-code"
	TKClientHarnessCodexCLI   = "codex-cli"
	TKClientHarnessCline      = "cline"
	TKClientHarnessOpenCode   = "opencode"
	TKClientHarnessOpenClaw   = "openclaw"
	TKClientHarnessPi         = "pi"

	// TKAutoRescueStopLossMultiplier is the conservative counterfactual loop
	// waste multiplier prevented when Auto-Rescue breaks a repeated tool-error loop.
	TKAutoRescueStopLossMultiplier = 3.0
)

// DetectTKClientHarness classifies an inbound gateway request into a canonical
// Coding/Agent client harness fingerprint in sub-millisecond bounded time.
// Returns "" for generic/non-harness callers (Fail-Open).
func DetectTKClientHarness(userAgent, endpoint string, body []byte, isClaudeCode bool) string {
	if isClaudeCode {
		return TKClientHarnessClaudeCode
	}
	ua := strings.ToLower(strings.TrimSpace(userAgent))
	switch {
	case strings.Contains(ua, "claude-code") || strings.Contains(ua, "claude-cli"):
		return TKClientHarnessClaudeCode
	case strings.Contains(ua, "codex"):
		return TKClientHarnessCodexCLI
	case strings.Contains(ua, "openclaw"):
		return TKClientHarnessOpenClaw
	case strings.Contains(ua, "opencode"):
		return TKClientHarnessOpenCode
	case strings.Contains(ua, "cline") || strings.Contains(ua, "roo-code") || strings.Contains(ua, "roocode"):
		return TKClientHarnessCline
	case strings.Contains(ua, "pi-coding-agent") || strings.Contains(ua, "pi-bench") || strings.HasPrefix(ua, "pi/"):
		return TKClientHarnessPi
	}

	// Bounded system-prompt fingerprint fallback (max 1536 bytes, zero full-body scan).
	if len(body) > 0 {
		sysHead := strings.ToLower(extractTKBoundedSystemHead(body, tkAutoScanMaxSystemBytes))
		switch {
		case strings.Contains(sysHead, "claude code"):
			return TKClientHarnessClaudeCode
		case strings.Contains(sysHead, "openclaw"):
			return TKClientHarnessOpenClaw
		case strings.Contains(sysHead, "opencode"):
			return TKClientHarnessOpenCode
		case strings.Contains(sysHead, "you are cline") || strings.Contains(sysHead, "roo code"):
			return TKClientHarnessCline
		case strings.Contains(sysHead, "inside pi, a coding agent harness"):
			return TKClientHarnessPi
		}
	}

	ep := strings.ToLower(strings.TrimSpace(endpoint))
	if strings.Contains(ep, "/responses") && len(body) > 0 && gjson.GetBytes(body, "instructions").Exists() {
		return TKClientHarnessCodexCLI
	}
	return ""
}

func extractTKBoundedSystemHead(body []byte, maxBytes int) string {
	if len(body) == 0 || maxBytes <= 0 {
		return ""
	}
	if sys := gjson.GetBytes(body, "system"); sys.Exists() {
		if sys.Type == gjson.String {
			return clampSliceBytes(sys.Str, maxBytes)
		}
		if sys.IsArray() {
			var b strings.Builder
			sys.ForEach(func(_, item gjson.Result) bool {
				if t := item.Get("text").Str; t != "" {
					rem := maxBytes - b.Len()
					if rem <= 0 {
						return false
					}
					_, _ = b.WriteString(clampSliceBytes(t, rem))
					_ = b.WriteByte(' ')
				}
				return b.Len() < maxBytes
			})
			return clampSliceBytes(b.String(), maxBytes)
		}
	}
	if instr := gjson.GetBytes(body, "instructions"); instr.Exists() && instr.Type == gjson.String {
		return clampSliceBytes(instr.Str, maxBytes)
	}
	msgs := gjson.GetBytes(body, "messages")
	if msgs.Exists() && msgs.IsArray() {
		var b strings.Builder
		msgs.ForEach(func(_, m gjson.Result) bool {
			role := strings.ToLower(m.Get("role").Str)
			if role != "system" && role != "developer" {
				return false
			}
			c := m.Get("content")
			if c.Type == gjson.String {
				rem := maxBytes - b.Len()
				if rem <= 0 {
					return false
				}
				_, _ = b.WriteString(clampSliceBytes(c.Str, rem))
				_ = b.WriteByte(' ')
			}
			return b.Len() < maxBytes
		})
		return clampSliceBytes(b.String(), maxBytes)
	}
	return ""
}

func clampSliceBytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	return s[:maxBytes]
}

// orderCandidatesByTKHarnessWeights stably prioritizes tier candidates using
// optional per-harness compatibility weights (populated from Observatory 4x6
// Harness x Model matrix). When harness is empty or unconfigured, preserves
// exact input order (Fail-Open).
func orderCandidatesByTKHarnessWeights(
	candidates []string,
	harness string,
	weights map[string]map[string]float64,
) []string {
	if len(candidates) <= 1 || harness == "" || len(weights) == 0 {
		return candidates
	}
	hw, ok := weights[strings.ToLower(strings.TrimSpace(harness))]
	if !ok || len(hw) == 0 {
		return candidates
	}
	out := append([]string(nil), candidates...)
	sort.SliceStable(out, func(i, j int) bool {
		wi := tkHarnessModelWeight(hw, out[i])
		wj := tkHarnessModelWeight(hw, out[j])
		return wi > wj
	})
	return out
}

func tkHarnessModelWeight(hw map[string]float64, model string) float64 {
	if w, ok := hw[strings.ToLower(strings.TrimSpace(model))]; ok && w > 0 {
		return w
	}
	return 1.0
}

// IsTKSamplingParamsRestrictedModel reports whether resolvedModel rejects
// non-default sampling params (e.g. temperature=0.0 on adaptive-thinking Claude
// 5.5/5.6/Fable or OpenAI GPT-5/GPT-6 reasoning models). Used by Autopilot
// middleware when rewriting a virtual tokenkey/auto* model so clients sending
// temperature=0 (OpenCode/Cline/benchmarks) do not hit upstream HTTP 400.
func IsTKSamplingParamsRestrictedModel(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return false
	}
	if idx := strings.LastIndex(m, "/"); idx >= 0 && idx+1 < len(m) {
		m = m[idx+1:]
	}
	if strings.HasPrefix(m, "claude-opus-5") ||
		strings.HasPrefix(m, "claude-sonnet-5-5") ||
		strings.HasPrefix(m, "claude-sonnet-5-6") ||
		strings.HasPrefix(m, "claude-fable-5") {
		return true
	}
	if strings.HasPrefix(m, "gpt-5") || strings.HasPrefix(m, "gpt-6") || strings.HasPrefix(m, "o1") || strings.HasPrefix(m, "o3") || strings.HasPrefix(m, "o4") {
		return true
	}
	return false
}

// IsTKAutoRescueReason reports whether a recorded Autopilot route_reason
// represents an automated Boss-Model Auto-Rescue triggered by tool-error loops.
func IsTKAutoRescueReason(reason string) bool {
	r := strings.ToLower(strings.TrimSpace(reason))
	return strings.Contains(r, "tool_error_loop") || strings.Contains(r, "tool_error_after_downgrade") || strings.Contains(r, "auto_rescue")
}
