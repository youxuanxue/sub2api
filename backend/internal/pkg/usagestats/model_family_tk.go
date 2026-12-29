package usagestats

import (
	"sort"
	"strings"
)

var dashboardModelProviderPrefixes = []string{
	"anthropic.",
	"openai.",
	"google.",
	"xai.",
	"amazon.",
	"accounts/fireworks/models/",
	"openrouter/",
	"vertex_ai/",
	"dashscope/",
	"volcengine/",
	"bytedance/",
	"deepseek/",
	"moonshot/",
	"moonshotai/",
	"zhipu/",
	"zhipuai/",
	"minimax/",
	"alibaba/",
	"qwen/",
	"tencent/",
	"baidu/",
	"01-ai/",
	"stepfun/",
	"anthropic/",
	"openai/",
	"google/",
	"x-ai/",
	"xai/",
	"meta-llama/",
}

// ClassifyDashboardModelFamily maps a raw or provider-qualified model ID into
// a canonical model-family bucket so mixed gateway platforms (e.g. newapi)
// split cleanly by actual model family (DeepSeek, Kimi, Qwen, GLM, MiniMax,
// Doubao, Anthropic, OpenAI, Google, Grok, etc.).
func ClassifyDashboardModelFamily(model string) string {
	normalized := strings.ToLower(strings.TrimSpace(model))
	if normalized == "" {
		return "other"
	}

	// Strip one or more known provider qualifiers/prefixes.
	for {
		stripped := false
		for _, prefix := range dashboardModelProviderPrefixes {
			if strings.HasPrefix(normalized, prefix) {
				normalized = strings.TrimPrefix(normalized, prefix)
				stripped = true
				break
			}
		}
		if !stripped {
			break
		}
	}

	// Handle generic vendor/model paths (e.g. "custom-org/deepseek-r1").
	if idx := strings.LastIndex(normalized, "/"); idx >= 0 && idx+1 < len(normalized) {
		normalized = normalized[idx+1:]
	}

	switch {
	case strings.HasPrefix(normalized, "deepseek"):
		return "deepseek"
	case strings.HasPrefix(normalized, "kimi"), strings.HasPrefix(normalized, "moonshot"):
		return "kimi"
	case strings.HasPrefix(normalized, "qwen"), strings.HasPrefix(normalized, "qwq"), strings.HasPrefix(normalized, "wanx"), strings.HasPrefix(normalized, "wan-"), strings.HasPrefix(normalized, "wan2"):
		return "qwen"
	case strings.HasPrefix(normalized, "glm"), strings.HasPrefix(normalized, "chatglm"), strings.HasPrefix(normalized, "cogview"), strings.HasPrefix(normalized, "cogvideo"):
		return "glm"
	case strings.HasPrefix(normalized, "minimax"), strings.HasPrefix(normalized, "abab"):
		return "minimax"
	case strings.HasPrefix(normalized, "doubao"), strings.HasPrefix(normalized, "seed"), strings.HasPrefix(normalized, "skylark"):
		return "doubao"
	case strings.HasPrefix(normalized, "hunyuan"):
		return "hunyuan"
	case strings.HasPrefix(normalized, "ernie"), strings.HasPrefix(normalized, "wenxin"):
		return "ernie"
	case strings.HasPrefix(normalized, "step-"), strings.HasPrefix(normalized, "step1"), strings.HasPrefix(normalized, "step2"):
		return "stepfun"
	case strings.HasPrefix(normalized, "yi-"), strings.HasPrefix(normalized, "yi1"), strings.HasPrefix(normalized, "yi2"):
		return "yi"
	case strings.HasPrefix(normalized, "claude"):
		return "anthropic"
	case strings.HasPrefix(normalized, "gpt-"),
		strings.HasPrefix(normalized, "gpt4"),
		strings.HasPrefix(normalized, "gpt5"),
		strings.HasPrefix(normalized, "gpt6"),
		strings.HasPrefix(normalized, "o1"),
		strings.HasPrefix(normalized, "o3"),
		strings.HasPrefix(normalized, "o4"),
		strings.HasPrefix(normalized, "chatgpt"),
		strings.HasPrefix(normalized, "codex"),
		strings.HasPrefix(normalized, "text-embedding"),
		strings.HasPrefix(normalized, "whisper"),
		strings.HasPrefix(normalized, "tts-"),
		strings.HasPrefix(normalized, "dall-e"),
		strings.HasPrefix(normalized, "sora"):
		return "openai"
	case strings.HasPrefix(normalized, "gemini"),
		strings.HasPrefix(normalized, "imagen"),
		strings.HasPrefix(normalized, "veo"),
		strings.HasPrefix(normalized, "gemma"):
		return "google"
	case strings.HasPrefix(normalized, "grok"):
		return "grok"
	default:
		return "other"
	}
}

// AggregateDashboardModelFamilyStats merges PlatformDashboardStats rows by
// their canonical model family key and sorts descending by TotalActualCost.
func AggregateDashboardModelFamilyStats(rows []PlatformDashboardStats) []PlatformDashboardStats {
	if len(rows) == 0 {
		return nil
	}
	merged := make(map[string]*PlatformDashboardStats, len(rows))
	for _, row := range rows {
		family := row.Platform
		if family == "" {
			family = "other"
		}
		cur, ok := merged[family]
		if !ok {
			copied := row
			copied.Platform = family
			merged[family] = &copied
			continue
		}
		cur.TotalRequests += row.TotalRequests
		cur.TotalTokens += row.TotalTokens
		cur.TotalActualCost += row.TotalActualCost
		cur.TodayRequests += row.TodayRequests
		cur.TodayTokens += row.TodayTokens
		cur.TodayActualCost += row.TodayActualCost
	}

	out := make([]PlatformDashboardStats, 0, len(merged))
	for _, item := range merged {
		if item.TotalRequests == 0 && item.TotalTokens == 0 && item.TotalActualCost == 0 &&
			item.TodayRequests == 0 && item.TodayTokens == 0 && item.TodayActualCost == 0 {
			continue
		}
		out = append(out, *item)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].TotalActualCost != out[j].TotalActualCost {
			return out[i].TotalActualCost > out[j].TotalActualCost
		}
		if out[i].TodayActualCost != out[j].TodayActualCost {
			return out[i].TodayActualCost > out[j].TodayActualCost
		}
		if out[i].TotalRequests != out[j].TotalRequests {
			return out[i].TotalRequests > out[j].TotalRequests
		}
		return out[i].Platform < out[j].Platform
	})
	return out
}
