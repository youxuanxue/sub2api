package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type harnessTestStickyCache struct {
	store map[string]string
}

func (c *harnessTestStickyCache) GetStickyModel(_ context.Context, sessionKey string) (string, error) {
	return c.store[sessionKey], nil
}

func (c *harnessTestStickyCache) SetStickyModel(_ context.Context, sessionKey, model string, _ int) error {
	c.store[sessionKey] = model
	return nil
}

func TestDetectTKClientHarness(t *testing.T) {
	require.Equal(t, TKClientHarnessClaudeCode, DetectTKClientHarness("curl/8.0", "/v1/messages", nil, true))
	require.Equal(t, TKClientHarnessCodexCLI, DetectTKClientHarness("codex-cli/1.2", "/v1/responses", nil, false))
	require.Equal(t, TKClientHarnessOpenCode, DetectTKClientHarness("OpenCode/0.9", "/v1/chat/completions", nil, false))
	require.Equal(t, TKClientHarnessOpenClaw, DetectTKClientHarness("OpenClaw/2.1", "/v1/chat/completions", nil, false))
	require.Equal(t, TKClientHarnessCline, DetectTKClientHarness("Cline/3.0", "/v1/messages", nil, false))
	require.Equal(t, TKClientHarnessPi, DetectTKClientHarness("pi-coding-agent/1.0", "/v1/chat/completions", nil, false))
	require.Equal(t, TKClientHarnessCodexCLI, DetectTKClientHarness("openai-go/1.0", "/v1/responses", []byte(`{"instructions":"act as coding agent"}`), false))
	require.Equal(t, "", DetectTKClientHarness("curl/8.7.1", "/v1/chat/completions", []byte(`{"messages":[{"role":"user","content":"hi"}]}`), false))
}

func TestTKAutoRouter_HarnessWeightsAndSingleTurnAutoRescueRelease(t *testing.T) {
	cfg := DefaultTKAutoRoutingConfig()
	cfg.Enabled = true
	cfg.SingleTurnAutoRescue = true
	cfg.AllowedAPIKeyIDs = []int64{845}
	cfg.Modes[TKAutoRouteModeAutoCode] = TKAutoRouteTierModels{
		Simple:  []string{"deepseek-v4.1-flash", "glm-5.3-flash"},
		Medium:  []string{"claude-sonnet-5-6", "qwen4-max", "gpt-6.1-sol"},
		Complex: []string{"claude-opus-5-6", "gpt-6.3-astra"},
	}
	cfg.HarnessWeights = map[string]map[string]float64{
		TKClientHarnessCodexCLI: {
			"gpt-6.1-sol":       1.30,
			"claude-sonnet-5-6": 0.90,
		},
	}

	sticky := &harnessTestStickyCache{store: make(map[string]string)}
	router := NewTKAutoRouter(nil, sticky, nil)
	router.SetStaticConfig(cfg)

	// 1. Codex CLI harness weight boosts gpt-6.1-sol ahead of claude-sonnet-5-6 in Medium tier
	mediumBody := []byte(`{"model":"tokenkey/auto-code","messages":[{"role":"user","content":"Write a Go function parseConfig with unit tests and edge-case validation."}]}`)
	dec1, err := router.Resolve(context.Background(), TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       845,
		Endpoint:       "/v1/chat/completions",
		RequestedModel: TKAutoRouteModelCode,
		UserAgent:      "codex-cli/1.0",
		SessionKey:     "sess-harness-1",
		Body:           mediumBody,
	})
	require.NoError(t, err)
	require.Equal(t, TKClientHarnessCodexCLI, dec1.ClientHarness)
	require.Equal(t, "gpt-6.1-sol", dec1.ResolvedModel)

	// 2. Repeated tool_result error triggers Boss-Model Auto-Rescue
	errBody := []byte(`{"model":"tokenkey/auto-code","messages":[
		{"role":"user","content":"fix bug"},
		{"role":"assistant","content":"running"},
		{"role":"user","content":[{"type":"tool_result","is_error":true,"content":"FAIL: compilation failed"}]},
		{"role":"assistant","content":"retrying"},
		{"role":"user","content":[{"type":"tool_result","is_error":true,"content":"FAIL: tests failed exit code 1"}]}
	]}`)
	dec2, err := router.Resolve(context.Background(), TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       845,
		Endpoint:       "/v1/messages",
		RequestedModel: TKAutoRouteModelCode,
		UserAgent:      "codex-cli/1.0",
		SessionKey:     "sess-harness-1",
		Body:           errBody,
	})
	require.NoError(t, err)
	require.True(t, dec2.Escalated)
	require.True(t, dec2.AutoRescue)
	require.Equal(t, "claude-opus-5-6", dec2.ResolvedModel)

	// 3. Subsequent clean tool_result WITH the 2 historical failed tool_results still in messages
	// MUST release the escalated lock and NOT immediately re-escalate on historical error count!
	cleanBody := []byte(`{"model":"tokenkey/auto-code","messages":[
		{"role":"user","content":"fix bug"},
		{"role":"assistant","content":"running"},
		{"role":"user","content":[{"type":"tool_result","is_error":true,"content":"FAIL: compilation failed"}]},
		{"role":"assistant","content":"retrying"},
		{"role":"user","content":[{"type":"tool_result","is_error":true,"content":"FAIL: tests failed exit code 1"}]},
		{"role":"assistant","content":"boss model fixed"},
		{"role":"user","content":[{"type":"tool_result","is_error":false,"content":"PASS ok 0.04s"}]}
	]}`)
	dec3, err := router.Resolve(context.Background(), TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       845,
		Endpoint:       "/v1/messages",
		RequestedModel: TKAutoRouteModelCode,
		UserAgent:      "codex-cli/1.0",
		SessionKey:     "sess-harness-1",
		Body:           cleanBody,
	})
	require.NoError(t, err)
	require.False(t, dec3.Escalated, "single-turn Auto-Rescue should release escalated lock even with historical errors in messages")
	require.Contains(t, dec3.Reason, "auto_rescue_released")
}

func TestIsTKSamplingParamsRestrictedModel(t *testing.T) {
	require.True(t, IsTKSamplingParamsRestrictedModel("claude-sonnet-5-5"))
	require.True(t, IsTKSamplingParamsRestrictedModel("anthropic/claude-opus-5-6"))
	require.True(t, IsTKSamplingParamsRestrictedModel("claude-fable-5-2"))
	require.True(t, IsTKSamplingParamsRestrictedModel("openai/gpt-6.2-sol"))
	require.False(t, IsTKSamplingParamsRestrictedModel("deepseek-chat"))
	require.False(t, IsTKSamplingParamsRestrictedModel("qwen4-max"))
}
