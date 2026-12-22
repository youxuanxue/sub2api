//go:build unit

package service

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// resetKimiStreamCacheHints clears the in-process hint store (test isolation).
func resetKimiStreamCacheHints() {
	kimiStreamHintMu.Lock()
	defer kimiStreamHintMu.Unlock()
	kimiStreamHintStore = make(map[string]kimiStreamCacheHint)
}

// Upstream ground truth from 14 controlled cn-prod Volc Plan probes on
// 2026-12-22 (kimi-k3.1-pro, prompt_tokens from real /api/plan/v3 responses).
func TestKimiCalibratedPromptTokensEstimate(t *testing.T) {
	tiny := []byte(`{"messages":[{"role":"user","content":"Reply OK"}]}`)
	multiturn := []byte(`{"messages":[{"role":"system","content":"Reply briefly."},{"role":"user","content":"Hello"},{"role":"assistant","content":"Hi"},{"role":"user","content":"How are you"},{"role":"assistant","content":"Fine"},{"role":"user","content":"Reply OK"}]}`)
	ascii := []byte(fmt.Sprintf(`{"messages":[{"role":"system","content":%q},{"role":"user","content":"Reply OK"}]}`,
		"probe cache write contract check"+strings.Repeat(" book", 1100)))
	cjk := []byte(fmt.Sprintf(`{"messages":[{"role":"system","content":%q},{"role":"user","content":"Reply OK"}]}`,
		strings.Repeat("这是一段用于校准缓存写入估算的中文文本，包含常见汉字与标点。", 90)))
	cjkPunct := []byte(fmt.Sprintf(`{"messages":[{"role":"system","content":%q},{"role":"user","content":"Reply OK"}]}`,
		strings.Repeat("「名称」：测试，「描述」：缓存写入校准样本。", 60)))

	for _, tc := range []struct {
		name, body string
		real, tol  int
	}{
		{"ascii", string(ascii), 1203, 30},
		{"cjk", string(cjk), 1538, 120},
		{"cjk-punct", string(cjkPunct), 939, 120},
		{"tiny", string(tiny), 100, 20},
		{"multiturn", string(multiturn), 175, 15},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := kimiCalibratedPromptTokensEstimate([]byte(tc.body))
			require.InDelta(t, float64(tc.real), float64(got), float64(tc.tol), "calibrated estimate vs upstream prompt_tokens")
		})
	}
}

func kimiTestStreamMeter(t *testing.T, body []byte, account *Account, model string) *kimiCacheWriteMeter {
	t.Helper()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	StashUsageEstimateUpstreamBody(c, body)
	m := newKimiCacheWriteMeter(c, account, model)
	require.NotNil(t, m)
	return m
}

func TestKimiStreamCacheHintReducesFollowUpWriteEstimate(t *testing.T) {
	resetKimiStreamCacheHints()
	account := volcEnginePlanTestAccount()
	account.ID = 235
	model := "kimi-k3.1-pro"
	system := strings.Repeat(" book", 1100)
	first := []byte(fmt.Sprintf(`{"model":%q,"stream":true,"messages":[{"role":"system","content":%q},{"role":"user","content":"first"}]}`, model, system))

	m1 := kimiTestStreamMeter(t, first, account, model)
	require.Equal(t, kimiStreamCacheWriteEstimate(first), m1.streamEstimate, "first turn uses calibrated cold-write estimate")
	m1.ensureHeaders()
	require.Equal(t, fmt.Sprintf("%d", m1.streamEstimate), m1.header.Get(kimiCacheWriteHeader5m))
	require.Equal(t, "0", m1.header.Get(kimiCacheWriteHeader1h))

	// Settle first turn from real usage (cold write of 1024 tokens).
	u := &OpenAIUsage{InputTokens: 1183, CacheReadInputTokens: 0}
	payload := `{"choices":[],"usage":{"prompt_tokens":1183,"prompt_tokens_details":{"cached_tokens":0}}}`
	settleKimiCacheWriteOnChatPayload(m1, payload, u)
	require.Equal(t, 1024, u.CacheCreation5mTokens)

	// Follow-up turn keeps the previous prefix and appends conversation turns.
	follow := []byte(fmt.Sprintf(`{"model":%q,"stream":true,"messages":[{"role":"system","content":%q},{"role":"user","content":"first"},{"role":"assistant","content":"answer"},{"role":"user","content":"second"}]}`, model, system))
	m2 := kimiTestStreamMeter(t, follow, account, model)
	require.Less(t, m2.streamEstimate, kimiStreamCacheWriteEstimate(follow), "hint must reduce cold-write overestimate")
	require.GreaterOrEqual(t, m2.streamEstimate, kimiCacheBlockTokens, "keep one block of write headroom")
	require.Equal(t, kimiCacheBlockTokens, m2.streamEstimate, "covered blocks capped at blocks-1")

	// Topic switch does not match the previous prefix: fall back to cold write.
	other := []byte(fmt.Sprintf(`{"model":%q,"stream":true,"messages":[{"role":"system","content":%q},{"role":"user","content":"unrelated"}]}`, model, strings.Repeat(" lambda", 1100)))
	m3 := kimiTestStreamMeter(t, other, account, model)
	require.Equal(t, kimiStreamCacheWriteEstimate(other), m3.streamEstimate)

	// Different account or model must not share the hint.
	otherAccount := *account
	otherAccount.ID = 236
	m4 := kimiTestStreamMeter(t, follow, &otherAccount, model)
	require.Equal(t, kimiStreamCacheWriteEstimate(follow), m4.streamEstimate)
	m5 := kimiTestStreamMeter(t, follow, account, "kimi-k3")
	require.Equal(t, kimiStreamCacheWriteEstimate(follow), m5.streamEstimate)

	// Long-context follow-up: hint removes the previously cached prefix so the
	// header tracks the newly added turn instead of the whole conversation.
	resetKimiStreamCacheHints()
	longSystem := strings.Repeat(" book", 12000)
	longFirst := []byte(fmt.Sprintf(`{"model":%q,"stream":true,"messages":[{"role":"system","content":%q},{"role":"user","content":"first"}]}`, model, longSystem))
	longMeter := kimiTestStreamMeter(t, longFirst, account, model)
	settleKimiCacheWriteOnChatPayload(longMeter,
		`{"choices":[],"usage":{"prompt_tokens":12000,"prompt_tokens_details":{"cached_tokens":0}}}`,
		&OpenAIUsage{InputTokens: 12000})
	require.Equal(t, 11776, longMeter.write)
	longFollow := []byte(fmt.Sprintf(`{"model":%q,"stream":true,"messages":[{"role":"system","content":%q},{"role":"user","content":"first"},{"role":"assistant","content":"answer"},{"role":"user","content":%q}]}`, model, longSystem, strings.Repeat(" newturn", 1200)))
	longHinted := kimiTestStreamMeter(t, longFollow, account, model)
	require.Equal(t, kimiStreamCacheWriteEstimate(longFollow)-11776, longHinted.streamEstimate)
	require.Less(t, longHinted.streamEstimate, kimiStreamCacheWriteEstimate(longFollow)/4)
}

func TestKimiStreamCacheHintRespectsTTLAndExactSettlement(t *testing.T) {
	resetKimiStreamCacheHints()
	account := volcEnginePlanTestAccount()
	account.ID = 235
	model := "kimi-k3.1-pro"
	system := strings.Repeat(" book", 1100)
	body := []byte(fmt.Sprintf(`{"model":%q,"stream":true,"messages":[{"role":"system","content":%q},{"role":"user","content":"first"}]}`, model, system))

	// Record a hint that has already expired.
	past := time.Now().Add(-10 * time.Minute)
	kimiStreamCacheHintRecord(account.ID, model, kimiCacheTTL5m, body, 0, 1024, past)
	m := kimiTestStreamMeter(t, body, account, model)
	require.Equal(t, kimiStreamCacheWriteEstimate(body), m.streamEstimate, "expired hint must not be used")

	// 1h hint stays live, and usage settlement remains exact even when headers used a hint.
	resetKimiStreamCacheHints()
	ttlBody, err := sjson.SetBytes(body, "prompt_cache_options.ttl", kimiCacheTTL1h)
	require.NoError(t, err)
	kimiStreamCacheHintRecord(account.ID, model, kimiCacheTTL1h, ttlBody, 0, 1024, time.Now())
	m = kimiTestStreamMeter(t, ttlBody, account, model)
	require.GreaterOrEqual(t, m.streamEstimate, kimiCacheBlockTokens, "blocks-1 headroom keeps one extra block")
	require.Less(t, m.streamEstimate, kimiStreamCacheWriteEstimate(ttlBody))
	m.ensureHeaders()
	require.Equal(t, "0", m.header.Get(kimiCacheWriteHeader5m))
	u := &OpenAIUsage{InputTokens: 1183, CacheReadInputTokens: 1024}
	usage := `{"prompt_tokens":1183,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":1024}}`
	updated := settleKimiCacheWriteOnChatPayload(m, usage, u)
	require.Equal(t, 0, u.CacheCreation1hTokens, "exact settlement from usage, not the header estimate")
	require.EqualValues(t, 0, gjson.Get(updated, "usage.prompt_tokens_details.cache_write_tokens").Int())
}

func TestKimiStreamPrefixProbeMatches(t *testing.T) {
	base := strings.Repeat(" book", 1100)
	last := kimiStreamPrefixProbe(base)
	require.NotEmpty(t, last)
	require.True(t, kimiStreamPrefixProbeMatches(last, kimiStreamPrefixProbe(base+" extra user message")))
	require.False(t, kimiStreamPrefixProbeMatches(last, kimiStreamPrefixProbe("completely different prefix")))

	// Probe only stores hashes, never plaintext prompt text.
	raw, err := json.Marshal(kimiStreamHintStore)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "book")
}
