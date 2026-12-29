package usagestats

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestClassifyDashboardModelFamily(t *testing.T) {
	cases := []struct {
		model string
		want  string
	}{
		{"deepseek-v4.1-flash-1214", "deepseek"},
		{"deepseek/deepseek-r1", "deepseek"},
		{"kimi-k3.1-pro", "kimi"},
		{"moonshot/kimi-k2", "kimi"},
		{"qwen3.8-flash", "qwen"},
		{"dashscope/qwq-32b", "qwen"},
		{"glm-5.4", "glm"},
		{"zhipu/chatglm4", "glm"},
		{"minimax-m4", "minimax"},
		{"abab6.5s-chat", "minimax"},
		{"doubao-seed-2.1-pro", "doubao"},
		{"volcengine/doubao-1.5-pro", "doubao"},
		{"claude-opus-4-6", "anthropic"},
		{"anthropic.claude-sonnet-4-6", "anthropic"},
		{"gpt-6.3-astra", "openai"},
		{"openai/o3-mini", "openai"},
		{"codex-auto-review", "openai"},
		{"text-embedding-v4", "openai"},
		{"gemini-3.1-flash-image", "google"},
		{"vertex_ai/imagen-3.0", "google"},
		{"grok-4.7", "grok"},
		{"x-ai/grok-4.6", "grok"},
		{"hunyuan-turbos-latest", "hunyuan"},
		{"ernie-4.5-turbo", "ernie"},
		{"step-2-16k", "stepfun"},
		{"yi-lightning", "yi"},
		{"", "other"},
		{"custom-internal-model", "other"},
	}

	for _, tc := range cases {
		t.Run(tc.model, func(t *testing.T) {
			require.Equal(t, tc.want, ClassifyDashboardModelFamily(tc.model))
		})
	}
}

func TestAggregateDashboardModelFamilyStats(t *testing.T) {
	rows := []PlatformDashboardStats{
		{Platform: "deepseek", TotalRequests: 100, TotalTokens: 1000, TotalActualCost: 5.5, TodayRequests: 10, TodayTokens: 100, TodayActualCost: 0.5},
		{Platform: "deepseek", TotalRequests: 20, TotalTokens: 200, TotalActualCost: 1.5, TodayRequests: 0, TodayTokens: 0, TodayActualCost: 0},
		{Platform: "kimi", TotalRequests: 50, TotalTokens: 800, TotalActualCost: 12.0, TodayRequests: 5, TodayTokens: 80, TodayActualCost: 1.2},
		{Platform: "other", TotalRequests: 0, TotalTokens: 0, TotalActualCost: 0},
	}

	got := AggregateDashboardModelFamilyStats(rows)
	require.Len(t, got, 2)
	require.Equal(t, "kimi", got[0].Platform)
	require.InDelta(t, 12.0, got[0].TotalActualCost, 1e-9)
	require.Equal(t, "deepseek", got[1].Platform)
	require.Equal(t, int64(120), got[1].TotalRequests)
	require.Equal(t, int64(1200), got[1].TotalTokens)
	require.InDelta(t, 7.0, got[1].TotalActualCost, 1e-9)
	require.Equal(t, int64(10), got[1].TodayRequests)
}
