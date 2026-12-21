//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type memoryAutoStickyDigestCache struct {
	*memoryAutoStickyCache
	digests map[string]string
}

func newMemoryAutoStickyDigestCache() *memoryAutoStickyDigestCache {
	return &memoryAutoStickyDigestCache{
		memoryAutoStickyCache: newMemoryAutoStickyCache(),
		digests:               make(map[string]string),
	}
}

func (m *memoryAutoStickyDigestCache) CheckAndRecordPromptDigest(_ context.Context, sessionKey, digest string, _ int) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	prev := m.digests[sessionKey]
	m.digests[sessionKey] = digest
	return prev != "" && prev == digest, nil
}

type captureAutoRoutingLedgerRepo struct {
	mu      sync.Mutex
	entries []*TKAutoRoutingLedgerEntry
}

func (c *captureAutoRoutingLedgerRepo) RecordDecisionSettlement(_ context.Context, entry *TKAutoRoutingLedgerEntry) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	copied := *entry
	c.entries = append(c.entries, &copied)
	return nil
}

func (c *captureAutoRoutingLedgerRepo) GetUserSavingsSummary(_ context.Context, _ int64, _ *int64, _, _ time.Time) (*TKAutoRoutingSavingsSummary, error) {
	return &TKAutoRoutingSavingsSummary{}, nil
}

func (c *captureAutoRoutingLedgerRepo) ListRecentUserDecisions(_ context.Context, _ int64, _ *int64, _, _ time.Time, _ int) ([]TKAutoRoutingLedgerEntry, error) {
	return nil, nil
}

func (c *captureAutoRoutingLedgerRepo) GetUserDecisionsByRequestIDs(_ context.Context, _ int64, _ []string) (map[string]TKAutoRoutingLedgerEntry, error) {
	return nil, nil
}

func TestTKAutoRouter_FourModes_AutoQualityAndAutoEco(t *testing.T) {
	ctx := context.Background()
	router := NewTKAutoRouter(nil, nil, nil)
	router.SetStaticConfig(TKAutoRoutingConfig{
		Enabled:       true,
		MaxTTFTMs:     tkAutoFloat64Ptr(30000),
		BaselineModel: "claude-opus-5-5",
		HealthOverrides: map[string]TKAutoModelHealth{
			"claude-opus-5-5":   {Score: tkAutoFloat64Ptr(1.0), TTFTMs: tkAutoFloat64Ptr(3592.0)},
			"gpt-6.2-astra":     {Score: tkAutoFloat64Ptr(1.0), TTFTMs: tkAutoFloat64Ptr(27565.0)},
			"claude-sonnet-5-5": {Score: tkAutoFloat64Ptr(0.95), TTFTMs: tkAutoFloat64Ptr(2134.0)},
		},
	})

	// 1. auto-quality picks top frontier model and avoids slow 27.5s TTFT gpt-6.2-astra when opus is 3.5s.
	qDec, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		RequestedModel: TKAutoRouteModelQuality,
		Body:           []byte(`{"model":"tokenkey/auto-quality","messages":[{"role":"user","content":"Analyze subtle distributed transaction anomaly"}]}`),
	})
	require.NoError(t, err)
	require.Equal(t, TKAutoRouteModeAutoQuality, qDec.Mode)
	require.Equal(t, "claude-opus-5-5", qDec.ResolvedModel)

	// If claude-opus-5-5 degrades in Observatory score to 0.70 while gpt-6.2-astra is 1.0 (and fast), auto-quality shifts dynamically!
	router.SetStaticConfig(TKAutoRoutingConfig{
		Enabled:   true,
		MaxTTFTMs: tkAutoFloat64Ptr(30000),
		HealthOverrides: map[string]TKAutoModelHealth{
			"claude-opus-5-5":   {Score: tkAutoFloat64Ptr(0.70), TTFTMs: tkAutoFloat64Ptr(3500.0)},
			"gpt-6.2-astra":     {Score: tkAutoFloat64Ptr(1.0), TTFTMs: tkAutoFloat64Ptr(4100.0)},
			"claude-sonnet-5-5": {Score: tkAutoFloat64Ptr(0.92), TTFTMs: tkAutoFloat64Ptr(2100.0)},
		},
	})
	qDec2, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		RequestedModel: TKAutoRouteModelQuality,
		Body:           []byte(`{"model":"tokenkey/auto-quality","messages":[{"role":"user","content":"Analyze subtle distributed transaction anomaly"}]}`),
	})
	require.NoError(t, err)
	require.Equal(t, "gpt-6.2-astra", qDec2.ResolvedModel)
	require.True(t, qDec2.HealthAvoided)
	require.Contains(t, qDec2.Reason, "health_reroute")

	// 2. auto-eco routes simple/cleaning traffic to top-rated ultra-low-cost domestic flash model.
	ecoDec, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		RequestedModel: TKAutoRouteModelEco,
		Body:           []byte(`{"model":"tokenkey/auto-eco","messages":[{"role":"user","content":"Extract JSON fields from this customer ticket: order 12345"}]}`),
	})
	require.NoError(t, err)
	require.Equal(t, TKAutoRouteModeAutoEco, ecoDec.Mode)
	require.Equal(t, TKAutoRouteTierSimple, ecoDec.Tier)
	require.Equal(t, "glm-5.3-flash", ecoDec.ResolvedModel)
}

func TestTKAutoRouter_KeyScopeFiltering_PreventsLegacySingleGroup403(t *testing.T) {
	ctx := context.Background()
	resolver := NewUniversalRoutingResolver(nil)
	router := NewTKAutoRouter(nil, nil, nil)
	router.SetStaticConfig(TKAutoRoutingConfig{Enabled: true})
	resolver.SetAutoRouter(router)

	// Legacy customer API Key bound strictly to a single Anthropic group ("claude-1").
	gid := int64(1747)
	claudeOnlyGroup := &Group{
		ID:       gid,
		Name:     "claude-1",
		Platform: PlatformAnthropic,
		Status:   StatusActive,
	}
	legacyKey := &APIKey{
		ID:      88,
		UserID:  16,
		GroupID: &gid,
		Group:   claudeOnlyGroup,
	}

	admitter := resolver.AutoRouteModelAdmitter(ctx, legacyKey, ShapeAnthropicMessages, "")
	require.NotNil(t, admitter)

	// Simple translation normally routes to deepseek-v4.1-flash, which would 403 on an Anthropic-only key.
	// With Key-Scope filtering, it safely intersects with Anthropic models -> claude-sonnet-5-5!
	dec, err := resolver.ResolveAutoRoute(ctx, TKAutoRouteInput{
		UserID:         legacyKey.UserID,
		APIKeyID:       legacyKey.ID,
		GroupID:        legacyKey.GroupID,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           []byte(`{"model":"tokenkey/auto","messages":[{"role":"user","content":"Translate hello to French"}]}`),
		ModelAdmitted:  admitter,
	})
	require.NoError(t, err)
	require.Equal(t, "claude-sonnet-5-5", dec.ResolvedModel)
	require.Contains(t, dec.Reason, "key_scope_tier_fallback_medium")

	// Group with explicit ModelAllowlist restricting only to gpt-* models.
	gptAllowGroup := &Group{
		ID:             25,
		Platform:       PlatformOpenAI,
		Status:         StatusActive,
		ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"gpt-*"}},
	}
	gptKey := &APIKey{ID: 89, UserID: 17, GroupID: &gptAllowGroup.ID, Group: gptAllowGroup}
	gptAdmit := resolver.AutoRouteModelAdmitter(ctx, gptKey, ShapeOpenAIChat, "")
	decGPT, err := resolver.ResolveAutoRoute(ctx, TKAutoRouteInput{
		UserID:         gptKey.UserID,
		APIKeyID:       gptKey.ID,
		GroupID:        gptKey.GroupID,
		RequestedModel: TKAutoRouteModelCode,
		Body:           []byte(`{"model":"tokenkey/auto-code","messages":[{"role":"user","content":"Write unit tests for auth handler"}]}`),
		ModelAdmitted:  gptAdmit,
	})
	require.NoError(t, err)
	require.Equal(t, "gpt-6.1-sol", decGPT.ResolvedModel)
	require.Contains(t, decGPT.Reason, "key_scope_filtered")

	// Group whose allowlist permits ZERO auto-router candidates fails closed cleanly.
	noneGroup := &Group{
		ID:             99,
		Platform:       PlatformOpenAI,
		Status:         StatusActive,
		ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"custom-embedding-only"}},
	}
	noneKey := &APIKey{ID: 90, UserID: 18, GroupID: &noneGroup.ID, Group: noneGroup}
	_, err = resolver.ResolveAutoRoute(ctx, TKAutoRouteInput{
		UserID:         noneKey.UserID,
		APIKeyID:       noneKey.ID,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           []byte(`{"model":"tokenkey/auto","messages":[{"role":"user","content":"hello"}]}`),
		ModelAdmitted:  resolver.AutoRouteModelAdmitter(ctx, noneKey, ShapeOpenAIChat, ""),
	})
	require.ErrorIs(t, err, ErrTKAutoRoutingDenied)
}

func TestTKAutoRouter_SessionAutoEscalation_PreventsRetryTax(t *testing.T) {
	ctx := context.Background()
	cache := newMemoryAutoStickyDigestCache()
	router := NewTKAutoRouter(nil, cache, nil)
	router.SetStaticConfig(TKAutoRoutingConfig{Enabled: true})

	// Scenario 1: Turn 1 routed to medium (claude-sonnet-5-5), Turn 2 returns tool_result with is_error=true -> escalates to claude-opus-5-5 and locks!
	turn1 := `{"model":"tokenkey/auto-code","tools":[{"name":"bash"}],"messages":[{"role":"user","content":"Fix subtle parser bug"}]}`
	d1, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       5,
		SessionKey:     "sess-agent-1",
		RequestedModel: TKAutoRouteModelCode,
		Body:           []byte(turn1),
	})
	require.NoError(t, err)
	require.Equal(t, "claude-sonnet-5-5", d1.ResolvedModel)
	require.False(t, d1.Escalated)

	turn2Err := `{
		"model":"tokenkey/auto-code",
		"tools":[{"name":"bash"}],
		"messages":[
			{"role":"user","content":"Fix subtle parser bug"},
			{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"bash"}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":"--- FAIL: TestParser (0.01s)\nexit status 1"}]}
		]
	}`
	d2, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       5,
		SessionKey:     "sess-agent-1",
		RequestedModel: TKAutoRouteModelCode,
		Body:           []byte(turn2Err),
	})
	require.NoError(t, err)
	require.True(t, d2.Escalated)
	require.Equal(t, "claude-opus-5-5", d2.ResolvedModel)
	require.Contains(t, d2.Reason, "session_auto_escalation+tool_error_after_downgrade")

	// Turn 3 (normal tool_result success): MUST stay sticky-locked on escalated claude-opus-5-5!
	turn3Ok := `{
		"model":"tokenkey/auto-code",
		"tools":[{"name":"bash"}],
		"messages":[
			{"role":"user","content":"Fix subtle parser bug"},
			{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"bash"}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"PASS"}]},
			{"role":"assistant","content":"Fixed!"},
			{"role":"user","content":"Now clean up comments"}
		]
	}`
	d3, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       5,
		SessionKey:     "sess-agent-1",
		RequestedModel: TKAutoRouteModelCode,
		Body:           []byte(turn3Ok),
	})
	require.NoError(t, err)
	require.True(t, d3.Escalated)
	require.True(t, d3.StickyHit)
	require.Equal(t, "claude-opus-5-5", d3.ResolvedModel)
	require.Equal(t, "session_escalated_sticky_lock", d3.Reason)

	// Scenario 2: User explicit correction in Chinese ("不对，还是报错，重新写") escalates to Complex!
	corrBody := `{
		"model":"tokenkey/auto",
		"messages":[
			{"role":"user","content":"写个正则匹配嵌套括号"},
			{"role":"assistant","content":"可以用 \\(.*\\)"},
			{"role":"user","content":"不对，还是报错，根本没处理嵌套，重新写"}
		]
	}`
	dCorr, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       5,
		SessionKey:     "sess-chat-corr",
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           []byte(corrBody),
	})
	require.NoError(t, err)
	require.True(t, dCorr.Escalated)
	require.Equal(t, "claude-opus-5-5", dCorr.ResolvedModel)
	require.Contains(t, dCorr.Reason, "session_auto_escalation+user_correction_retry")

	// Scenario 3: Rapid regenerate retry (exact same prompt sent twice on downgraded session).
	regenBody := `{"model":"tokenkey/auto","messages":[{"role":"user","content":"Translate this tricky idiom"}]}`
	dRegen1, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       5,
		SessionKey:     "sess-regen-1",
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           []byte(regenBody),
	})
	require.NoError(t, err)
	require.Equal(t, "deepseek-v4.1-flash", dRegen1.ResolvedModel)

	dRegen2, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       5,
		SessionKey:     "sess-regen-1",
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           []byte(regenBody),
	})
	require.NoError(t, err)
	require.True(t, dRegen2.Escalated)
	require.Equal(t, "claude-opus-5-5", dRegen2.ResolvedModel)
	require.Contains(t, dRegen2.Reason, "session_auto_escalation+rapid_regenerate_retry")
}

func TestTKAutoRouter_Layer2Classifier_GeminiDecision2AndTimeoutFallback(t *testing.T) {
	ctx := context.Background()

	// Mock live Google /v1beta/decisions endpoint returning calibrated "answers" map
	// where raw choice is "medium" (0.58) yet P(complex)=0.33 >= 0.30 -> Asymmetric Guard promotes to complex + high effort!
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "test-secret-redacted", r.Header.Get("x-goog-api-key"))
		var reqDoc map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&reqDoc))
		require.Equal(t, "gemini-decision-2", reqDoc["model"])
		require.NotEmpty(t, reqDoc["input"])
		questionsMap, ok := reqDoc["questions"].(map[string]any)
		require.True(t, ok)
		for _, qKey := range []string{"tier", "effort"} {
			qObj, qOK := questionsMap[qKey].(map[string]any)
			require.True(t, qOK)
			_, hasOptions := qObj["options"]
			require.False(t, hasOptions, "Google /v1beta/decisions rejects unknown 'options' parameter on %s", qKey)
			require.NotEmpty(t, qObj["instructions"])
			require.NotEmpty(t, qObj["criteria"])
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"answers": map[string]any{
				"tier": map[string]any{
					"type":       "choice",
					"choice":     "medium",
					"confidence": 0.58,
					"probabilities": map[string]float64{
						"simple":  0.09,
						"medium":  0.58,
						"complex": 0.33,
					},
				},
				"effort": map[string]any{
					"type":          "choice",
					"choice":        "medium",
					"confidence":    0.61,
					"probabilities": map[string]float64{"low": 0.05, "medium": 0.61, "high": 0.34},
				},
			},
			"usage": map[string]any{
				"total_tokens":        240,
				"total_input_tokens":  240,
				"total_output_tokens": 0,
			},
		})
	}))
	defer srv.Close()

	router := NewTKAutoRouter(nil, nil, nil)
	router.SetStaticConfig(TKAutoRoutingConfig{
		Enabled: true,
		Layer2: &TKAutoLayer2Config{
			Enabled:   true,
			Provider:  TKAutoLayer2ProviderGeminiDecision2,
			Endpoint:  srv.URL,
			APIKey:    "test-secret-redacted",
			TimeoutMs: 420,
		},
	})

	// Short 55-char prompt with NO regex buzzwords (Layer 1 alone would misclassify as simple!).
	// Layer 2 Gemini Decision 2 + Asymmetric Probability Guard promotes to claude-opus-5-5!
	dec, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       5,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           []byte(`{"model":"tokenkey/auto","messages":[{"role":"user","content":"Find all integer solutions to x^3 + y^3 + z^3 = 42."}]}`),
	})
	require.NoError(t, err)
	require.Equal(t, TKAutoRouteTierComplex, dec.Tier)
	require.Equal(t, "claude-opus-5-5", dec.ResolvedModel)
	require.Equal(t, TKAutoClassifierGeminiDecision2, dec.ClassifierSource)
	require.Equal(t, "high", dec.RecommendedEffort)

	// Timeout fail-open check: slow Layer 2 server exceeding 30ms timeout seamlessly degrades to conservative MEDIUM (never simple!).
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(120 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer slowSrv.Close()

	router.SetStaticConfig(TKAutoRoutingConfig{
		Enabled: true,
		Layer2: &TKAutoLayer2Config{
			Enabled:   true,
			Provider:  TKAutoLayer2ProviderJev,
			Endpoint:  slowSrv.URL,
			TimeoutMs: 30,
		},
	})
	fbDec, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       5,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           []byte(`{"model":"tokenkey/auto","messages":[{"role":"user","content":"Find all integer solutions to x^3 + y^3 + z^3 = 42."}]}`),
	})
	require.NoError(t, err)
	require.Equal(t, TKAutoClassifierLayer1Rules, fbDec.ClassifierSource)
	require.Equal(t, TKAutoRouteTierMedium, fbDec.Tier, "Layer-2 timeout on ambiguous prompt must clamp to conservative medium, never simple")
	require.Equal(t, "claude-sonnet-5-5", fbDec.ResolvedModel)
	require.Contains(t, fbDec.Signals, "layer2_fallback_layer1")
}

func TestTKAutoRouting_ExactDualTrackSavingsSettlement_BothGateways(t *testing.T) {
	bs := newTestBillingServiceWithPrices(map[string]*ModelPricing{
		"deepseek-v4.1-flash": {
			InputPricePerToken:     0.20e-6,
			OutputPricePerToken:    0.80e-6,
			CacheReadPricePerToken: 0.02e-6,
		},
		"claude-opus-5-5": {
			InputPricePerToken:         15.0e-6,
			OutputPricePerToken:        75.0e-6,
			CacheCreationPricePerToken: 18.75e-6,
			CacheReadPricePerToken:     1.50e-6,
		},
	})
	ledger := &captureAutoRoutingLedgerRepo{}

	gw := &GatewayService{billingService: bs}
	openaiGw := &OpenAIGatewayService{billingService: bs}
	_ = ProvideTKAutoRoutingSettlement(gw, openaiGw, ledger)

	decision := &TKAutoRouteDecision{
		RequestedModel:   TKAutoRouteModelGeneral,
		ResolvedModel:    "deepseek-v4.1-flash",
		BaselineModel:    "claude-opus-5-5",
		RoutingFeeMode:   TKAutoRoutingFeeModeZeroMarkup,
		SessionKey:       "sess-bill-1",
		Mode:             TKAutoRouteModeAuto,
		Tier:             TKAutoRouteTierSimple,
		Reason:           "complexity_simple+health_reroute",
		ClassifierSource: TKAutoClassifierLayer1Rules,
		ComplexityScore:  -1,
		HealthAvoided:    true,
	}
	ctx := WithTKAutoRouteDecision(context.Background(), decision)
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

	// 10,000 input + 1,000 output + 20,000 cache_read at customer 0.3x multiplier:
	// Actual (deepseek-v4.1-flash): (10000*0.20e-6 + 1000*0.80e-6 + 20000*0.02e-6) * 0.3 = (0.002 + 0.0008 + 0.0004) * 0.3 = 0.00096 USD
	// Baseline (claude-opus-5-5):   (10000*15e-6   + 1000*75e-6   + 20000*1.50e-6) * 0.3 = (0.15  + 0.075  + 0.03)   * 0.3 = 0.07650 USD
	// Saved:                        0.07650 - 0.00096 = 0.07554 USD (98.7% saved!)
	uLog1 := &UsageLog{
		RequestID:       "req-claude-path-1",
		UserID:          10,
		APIKeyID:        5,
		Model:           "deepseek-v4.1-flash",
		RequestedModel:  "deepseek-v4.1-flash",
		InputTokens:     10000,
		OutputTokens:    1000,
		CacheReadTokens: 20000,
		RateMultiplier:  0.3,
		ActualCost:      0.00096,
		CreatedAt:       now,
	}
	gw.tkStampAutoRoutingUsageLog(ctx, uLog1)
	require.Equal(t, "tokenkey/auto", uLog1.RequestedModel)
	require.NotNil(t, uLog1.ModelMappingChain)
	require.Equal(t, "tokenkey/auto→deepseek-v4.1-flash", *uLog1.ModelMappingChain)

	gw.tkRecordAutoRoutingLedger(ctx, uLog1, now)
	require.Len(t, ledger.entries, 1)
	e1 := ledger.entries[0]
	require.Equal(t, "tokenkey/auto", e1.RequestedModel)
	require.Equal(t, "deepseek-v4.1-flash", e1.ActualRoutedModel)
	require.Equal(t, "claude-opus-5-5", e1.BaselineModel)
	require.True(t, e1.HealthAvoided)
	require.InDelta(t, 0.00096, e1.ActualCost, 1e-9)
	require.InDelta(t, 0.07650, e1.BaselineCost, 1e-9)
	require.InDelta(t, 0.07554, e1.SavedCost, 1e-9)
	require.Equal(t, TKAutoRoutingFeeModeZeroMarkup, e1.RoutingFeeMode)
	require.Equal(t, 0.0, e1.RoutingFeeCost)

	// Test OpenAIGatewayService path + future savings_share_pct commercial extension metadata.
	decisionShare := *decision
	decisionShare.RoutingFeeMode = TKAutoRoutingFeeModeSavingsSharePct
	decisionShare.RoutingFeePct = 10.0
	ctxShare := WithTKAutoRouteDecision(context.Background(), &decisionShare)
	existingChain := "deepseek-v4.1-flash→deepseek/deepseek-v4.1-flash"
	uLog2 := &UsageLog{
		RequestID:         "req-openai-path-2",
		UserID:            10,
		APIKeyID:          5,
		Model:             "deepseek-v4.1-flash",
		RequestedModel:    "deepseek-v4.1-flash",
		ModelMappingChain: &existingChain,
		InputTokens:       10000,
		OutputTokens:      1000,
		CacheReadTokens:   20000,
		RateMultiplier:    0.3,
		ActualCost:        0.00096,
		CreatedAt:         now,
	}
	openaiGw.tkStampAutoRoutingUsageLog(ctxShare, uLog2)
	require.Equal(t, "tokenkey/auto", uLog2.RequestedModel)
	require.Equal(t, "tokenkey/auto→deepseek-v4.1-flash→deepseek/deepseek-v4.1-flash", *uLog2.ModelMappingChain)

	openaiGw.tkRecordAutoRoutingLedger(ctxShare, uLog2, now)
	require.Len(t, ledger.entries, 2)
	e2 := ledger.entries[1]
	require.Equal(t, TKAutoRoutingFeeModeSavingsSharePct, e2.RoutingFeeMode)
	require.InDelta(t, 0.007554, e2.RoutingFeeCost, 1e-9)
}

func TestMergeObservatoryHealthIntoTKAutoRoutingConfig(t *testing.T) {
	initial := `{
		"enabled": true,
		"allowed_api_key_ids": [5],
		"modes": {"auto": {"simple": ["deepseek-v4.1-flash"]}},
		"health_overrides": {
			"claude-opus-5-5": {"score": 1.0, "ttft_ms": 3000, "disabled": false}
		}
	}`
	updated, err := MergeObservatoryHealthIntoTKAutoRoutingConfig(initial, map[string]TKAutoModelHealth{
		"gpt-6.2-astra":   {Score: tkAutoFloat64Ptr(0.55), TTFTMs: tkAutoFloat64Ptr(25000), Disabled: true},
		"deepseek-v4-pro": {Score: tkAutoFloat64Ptr(0.92), TTFTMs: tkAutoFloat64Ptr(1420), Disabled: false},
	})
	require.NoError(t, err)

	cfg, err := ParseTKAutoRoutingConfig(updated)
	require.NoError(t, err)
	require.True(t, cfg.Enabled)
	require.Equal(t, []int64{5}, cfg.AllowedAPIKeyIDs)
	require.Equal(t, []string{"deepseek-v4.1-flash"}, cfg.Modes[TKAutoRouteModeAuto].Simple)
	require.True(t, cfg.HealthOverrides["gpt-6.2-astra"].Disabled)
	require.InDelta(t, 0.92, *cfg.HealthOverrides["deepseek-v4-pro"].Score, 1e-6)
	require.InDelta(t, 1.0, *cfg.HealthOverrides["claude-opus-5-5"].Score, 1e-6)
}

type stubUnusableSubGate struct{}

func (stubUnusableSubGate) SubscriptionGroupUsable(_ context.Context, _ int64, g *Group) (bool, error) {
	return g == nil || !g.IsSubscriptionType(), nil
}

func TestTKAutoRouter_CompositeGroupChannelRestrictionAndSubscriptionSpan(t *testing.T) {
	ctx := context.Background()

	// 1. PlatformComposite single-group key WITH supportProvider=gw.UniversalGroupSupportsRequest wired
	// and only Anthropic accounts in the composite group -> must NOT false-deny, and must admit claude-* while rejecting deepseek-*.
	compGroup := grp(1813, PlatformComposite, 1, false)
	claudeAcc := Account{
		ID:          301,
		Platform:    PlatformAnthropic,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		Concurrency: 5,
		GroupIDs:    []int64{1813},
	}
	r, _, _ := globalCandidateFixture([]Group{compGroup}, []Account{claudeAcc})
	r.SetModelSupportProvider(r.candidateGateway.UniversalGroupSupportsRequest)
	router := NewTKAutoRouter(nil, nil, nil)
	router.SetStaticConfig(TKAutoRoutingConfig{Enabled: true})
	r.SetAutoRouter(router)

	compKey := &APIKey{ID: 701, UserID: 7, GroupID: &compGroup.ID, Group: &compGroup}
	admitComp := r.AutoRouteModelAdmitter(ctx, compKey, ShapeAnthropicMessages, "")
	require.NotNil(t, admitComp)
	require.False(t, admitComp("deepseek-v4.1-flash"))
	require.True(t, admitComp("claude-sonnet-5-5"))

	decComp, err := r.ResolveAutoRoute(ctx, TKAutoRouteInput{
		UserID:         compKey.UserID,
		APIKeyID:       compKey.ID,
		GroupID:        compKey.GroupID,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           []byte(`{"model":"tokenkey/auto","messages":[{"role":"user","content":"Translate hello to German"}]}`),
		ModelAdmitted:  admitComp,
	})
	require.NoError(t, err)
	require.Equal(t, "claude-sonnet-5-5", decComp.ResolvedModel)

	// 2. Channel-level RestrictModels=true on group 1813 permitting ONLY claude-opus-5-5 -> excludes claude-sonnet-5-5!
	ch := Channel{
		ID:             9,
		Status:         StatusActive,
		GroupIDs:       []int64{1813},
		RestrictModels: true,
		ModelPricing: []ChannelModelPricing{
			{Platform: PlatformAnthropic, Models: []string{"claude-opus-5-5"}},
		},
	}
	r.candidateGateway.channelService = newTestChannelService(makeStandardRepo(ch, map[int64]string{1813: PlatformComposite}))
	admitRestricted := r.AutoRouteModelAdmitter(ctx, compKey, ShapeAnthropicMessages, "")
	require.False(t, admitRestricted("claude-sonnet-5-5"))
	require.True(t, admitRestricted("claude-opus-5-5"))

	// 3. Universal key with expired subscription group + active OpenAI balance group -> skips expired Claude sub group!
	expiredClaudeSub := grp(50, PlatformAnthropic, 1, true)
	expiredClaudeSub.SubscriptionType = SubscriptionTypeSubscription
	activeOpenAIGrp := grp(60, PlatformOpenAI, 1, false)
	openaiAcc := globalCandidateAccount(401, 1, 60)
	rUniv, _, uKey := globalCandidateFixture([]Group{expiredClaudeSub, activeOpenAIGrp}, []Account{claudeAcc, openaiAcc})
	rUniv.SetSubscriptionUsability(stubUnusableSubGate{})
	rUniv.SetAutoRouter(router)

	admitUniv := rUniv.AutoRouteModelAdmitter(ctx, uKey, ShapeOpenAIChat, "")
	require.False(t, admitUniv("claude-sonnet-5-5"), "expired subscription group must not admit Anthropic models")
	require.True(t, admitUniv("gpt-6-luna"), "active OpenAI balance group must admit OpenAI models")

	// 4. Universal key with empty span fails closed cleanly.
	rEmpty := NewUniversalRoutingResolver(&stubSpanLister{groups: nil})
	rEmpty.SetAutoRouter(router)
	admitEmpty := rEmpty.AutoRouteModelAdmitter(ctx, uKey, ShapeOpenAIChat, "")
	require.NotNil(t, admitEmpty)
	require.False(t, admitEmpty("claude-sonnet-5-5"))
}

func TestTKAutoRouter_CodingHarness_NoStaticChromeInflationAndLayer2Penetration(t *testing.T) {
	ctx := context.Background()

	// Realistic coding-agent harness boilerplate (Pi / Claude Code / Codex / OpenCode):
	// >2KB static system prompt containing markdown code fences and architectural terms,
	// 5 static tool declarations, and a global client reasoning_effort="high" setting.
	harnessSysPrompt := "You are an expert coding assistant. Follow architecture best practices, " +
		"perform careful refactor and security audit when editing files.\n```bash\nls -la\n```\n" +
		strings.Repeat("Tool usage guidelines for read, bash, edit, web_search, subagent. ", 45)
	harnessTools := []map[string]any{
		{"type": "function", "function": map[string]any{"name": "read"}},
		{"type": "function", "function": map[string]any{"name": "bash"}},
		{"type": "function", "function": map[string]any{"name": "edit"}},
		{"type": "function", "function": map[string]any{"name": "web_search"}},
		{"type": "function", "function": map[string]any{"name": "subagent"}},
	}
	buildHarnessBody := func(model, userPrompt string) []byte {
		b, err := json.Marshal(map[string]any{
			"model":            model,
			"reasoning_effort": "high",
			"tools":            harnessTools,
			"messages": []map[string]any{
				{"role": "system", "content": harnessSysPrompt},
				{"role": "user", "content": userPrompt},
			},
		})
		require.NoError(t, err)
		return b
	}

	// 1. Feature extraction must isolate user conversation from static system prompt boilerplate.
	pongBody := buildHarnessBody(TKAutoRouteModelGeneral, "Reply with just PONG")
	f := ExtractTKAutoRouteFeatures(pongBody, "pi-coding-agent/0.83", false)
	require.True(t, f.isStaticHarnessShell())
	require.Equal(t, 2, f.MsgCount)
	require.Equal(t, 1, f.UserMsgCount)
	require.Less(t, f.UserPromptChars, 100)
	require.Greater(t, f.SystemPromptChars, 2000)
	require.False(t, f.HasCodeMarkers, "system prompt code fences must not pollute HasCodeMarkers")
	require.False(t, f.HasComplexReasoning, "system prompt architecture/refactor words must not pollute HasComplexReasoning")
	require.NotContains(t, f.BoundedPromptSlice, "expert coding assistant", "Layer-2 prompt slice must exclude system prompt")
	require.Contains(t, f.BoundedPromptSlice, "Reply with just PONG")

	router := NewTKAutoRouter(nil, nil, nil)
	router.SetStaticConfig(TKAutoRoutingConfig{Enabled: true})

	// 2. Short plain greeting/ping inside Pi harness -> offloads cleanly to simple in auto & auto-eco, medium in auto-code (never complex!).
	autoPong, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       845,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           pongBody,
	})
	require.NoError(t, err)
	require.Equal(t, TKAutoRouteTierSimple, autoPong.Tier)
	require.Equal(t, "deepseek-v4.1-flash", autoPong.ResolvedModel)

	ecoPong, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       845,
		RequestedModel: TKAutoRouteModelEco,
		Body:           buildHarnessBody(TKAutoRouteModelEco, "Reply with just PONG"),
	})
	require.NoError(t, err)
	require.Equal(t, TKAutoRouteTierSimple, ecoPong.Tier)
	require.Equal(t, "glm-5.3-flash", ecoPong.ResolvedModel)

	codePong, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       845,
		RequestedModel: TKAutoRouteModelCode,
		Body:           buildHarnessBody(TKAutoRouteModelCode, "Reply with just PONG"),
	})
	require.NoError(t, err)
	require.Equal(t, TKAutoRouteTierMedium, codePong.Tier)
	require.Equal(t, "claude-sonnet-5-5", codePong.ResolvedModel)

	// 3. Explicit simple translate/commit task inside Pi harness -> offloads to simple even on auto-code!
	codeTranslate, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       845,
		RequestedModel: TKAutoRouteModelCode,
		Body:           buildHarnessBody(TKAutoRouteModelCode, "帮我把这句话翻译成英文：今天下午三点开会"),
	})
	require.NoError(t, err)
	require.Equal(t, TKAutoRouteTierSimple, codeTranslate.Tier)
	require.Equal(t, "auto_code_lightweight_offload", codeTranslate.Reason)
	require.Equal(t, "deepseek-v4.1-flash", codeTranslate.ResolvedModel)

	// 4. Genuine complex architecture prompt inside Pi harness -> still promotes cleanly to complex (claude-opus-5-5)!
	archBody := buildHarnessBody(TKAutoRouteModelCode, "设计一个跨区域多活分布式 Raft 架构并做死锁根因分析")
	codeArch, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       845,
		RequestedModel: TKAutoRouteModelCode,
		Body:           archBody,
	})
	require.NoError(t, err)
	require.Equal(t, TKAutoRouteTierComplex, codeArch.Tier)
	require.Equal(t, "claude-opus-5-5", codeArch.ResolvedModel)

	// 5. Layer-2 Gemini Decision 2 penetration: fresh harness turn consults Layer-2 with clean user prompt,
	//    while active tool_result turns skip Layer-2 (0ms extra latency mid-loop).
	var l2Calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l2Calls.Add(1)
		var reqDoc map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&reqDoc))
		inStr, _ := reqDoc["input"].(string)
		require.Contains(t, inStr, "x^3 + y^3 + z^3 = 42")
		require.NotContains(t, inStr, "expert coding assistant")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"answers": map[string]any{
				"tier": map[string]any{
					"type":          "choice",
					"choice":        "complex",
					"confidence":    0.94,
					"probabilities": map[string]float64{"simple": 0.01, "medium": 0.05, "complex": 0.94},
				},
			},
		})
	}))
	defer srv.Close()

	router.SetStaticConfig(TKAutoRoutingConfig{
		Enabled: true,
		Layer2: &TKAutoLayer2Config{
			Enabled:   true,
			Provider:  TKAutoLayer2ProviderGeminiDecision2,
			Endpoint:  srv.URL,
			APIKey:    "test-key",
			TimeoutMs: 420,
		},
	})

	hardHarness, err := router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       845,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           buildHarnessBody(TKAutoRouteModelGeneral, "Find all integer solutions to x^3 + y^3 + z^3 = 42."),
	})
	require.NoError(t, err)
	require.Equal(t, int32(1), l2Calls.Load(), "fresh coding-harness turn must consult Layer-2")
	require.Equal(t, TKAutoRouteTierComplex, hardHarness.Tier)
	require.Equal(t, "claude-opus-5-5", hardHarness.ResolvedModel)
	require.Equal(t, TKAutoClassifierGeminiDecision2, hardHarness.ClassifierSource)

	activeToolChainBody, err := json.Marshal(map[string]any{
		"model":            TKAutoRouteModelGeneral,
		"reasoning_effort": "high",
		"tools":            harnessTools,
		"messages": []map[string]any{
			{"role": "system", "content": harnessSysPrompt},
			{"role": "user", "content": "Check main.go"},
			{"role": "assistant", "content": "reading"},
			{"role": "tool", "content": "package main"},
		},
	})
	require.NoError(t, err)
	_, err = router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       845,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           activeToolChainBody,
	})
	require.NoError(t, err)
	require.Equal(t, int32(1), l2Calls.Load(), "active tool-result turn must skip Layer-2 to avoid mid-chain latency")

	// 6. Multi-turn (>2 non-system msgs) harness session skips Layer-2 to avoid truncation/latency.
	multiTurnHarnessBody, err := json.Marshal(map[string]any{
		"model":            TKAutoRouteModelGeneral,
		"reasoning_effort": "high",
		"tools":            harnessTools,
		"messages": []map[string]any{
			{"role": "system", "content": harnessSysPrompt},
			{"role": "user", "content": "Step 1"},
			{"role": "assistant", "content": "Done 1"},
			{"role": "user", "content": "Step 2"},
		},
	})
	require.NoError(t, err)
	_, err = router.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       845,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           multiTurnHarnessBody,
	})
	require.NoError(t, err)
	require.Equal(t, int32(1), l2Calls.Load(), "multi-turn harness conversation must skip Layer-2")

	// 7. No 400-byte scoring cliff: >400B CJK translation & plain prompts inside coding harness do not jump to complex.
	routerL1 := NewTKAutoRouter(nil, nil, nil)
	routerL1.SetStaticConfig(TKAutoRoutingConfig{Enabled: true})
	longTranslatePrompt := "帮我把下面这段产品更新说明翻译成地道英文：" + strings.Repeat("本次更新优化了自动路由与缓存命中率。", 18)
	require.Greater(t, len(longTranslatePrompt), 450)
	longTransDec, err := routerL1.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       845,
		IsClaudeCode:   true,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           buildHarnessBody(TKAutoRouteModelGeneral, longTranslatePrompt),
	})
	require.NoError(t, err)
	require.Equal(t, TKAutoRouteTierSimple, longTransDec.Tier, ">400B simple translate in harness must not cliff-jump to complex")

	longPlainPrompt := "Please describe the general pros and cons of using SQLite versus PostgreSQL for local desktop apps. " +
		strings.Repeat("Keep the explanation concise and practical for an engineering manager. ", 6)
	require.Greater(t, len(longPlainPrompt), 450)
	longPlainDec, err := routerL1.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       845,
		IsClaudeCode:   true,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           buildHarnessBody(TKAutoRouteModelGeneral, longPlainPrompt),
	})
	require.NoError(t, err)
	require.Equal(t, TKAutoRouteTierMedium, longPlainDec.Tier, ">400B plain harness question stays medium, never complex")

	// 8. Anthropic Messages parity (top-level system + thinking.type=enabled) + image-only no system leakage + trailing system reminder preserves tool error.
	anthBody, err := json.Marshal(map[string]any{
		"model":    TKAutoRouteModelGeneral,
		"system":   harnessSysPrompt,
		"thinking": map[string]any{"type": "enabled", "budget_tokens": 8000},
		"tools":    harnessTools,
		"messages": []map[string]any{{"role": "user", "content": "Translate good morning to French"}},
	})
	require.NoError(t, err)
	anthDec, err := routerL1.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       845,
		IsClaudeCode:   true,
		RequestedModel: TKAutoRouteModelGeneral,
		Body:           anthBody,
	})
	require.NoError(t, err)
	require.Equal(t, TKAutoRouteTierSimple, anthDec.Tier)

	imgOnlyBody, err := json.Marshal(map[string]any{
		"model": TKAutoRouteModelGeneral,
		"messages": []map[string]any{
			{"role": "system", "content": harnessSysPrompt},
			{"role": "user", "content": []map[string]any{{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64,AAAA"}}}},
		},
	})
	require.NoError(t, err)
	imgFeat := ExtractTKAutoRouteFeatures(imgOnlyBody, "", false)
	require.Empty(t, imgFeat.BoundedPromptSlice, "image-only user turn must not leak system prompt into BoundedPromptSlice")
	require.False(t, imgFeat.HasComplexReasoning, "image-only user turn must not inherit system prompt complex keywords")

	trailingSysErrBody, err := json.Marshal(map[string]any{
		"model": TKAutoRouteModelCode,
		"messages": []map[string]any{
			{"role": "user", "content": "Run tests"},
			{"role": "assistant", "content": "running"},
			{"role": "tool", "content": "--- FAIL: TestAuth\nexit status 1"},
			{"role": "system", "content": "Be concise."},
		},
	})
	require.NoError(t, err)
	errFeat := ExtractTKAutoRouteFeatures(trailingSysErrBody, "", false)
	require.True(t, errFeat.LastTurnHasToolError, "trailing system reminder must not clear LastTurnHasToolError")

	// 9. OpenAI Chat single-turn [system, user] parity with Anthropic Messages on auto-code sticky guard.
	stickyCache := newMemoryAutoStickyCache()
	routerSticky := NewTKAutoRouter(nil, stickyCache, nil)
	routerSticky.SetStaticConfig(TKAutoRoutingConfig{Enabled: true})
	dOffload, err := routerSticky.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       845,
		SessionKey:     "pi-sess-parity",
		RequestedModel: TKAutoRouteModelCode,
		Body:           buildHarnessBody(TKAutoRouteModelCode, "帮我把这句话翻译成英文：早上好"),
	})
	require.NoError(t, err)
	require.Equal(t, "deepseek-v4.1-flash", dOffload.ResolvedModel)

	dFreshComplex, err := routerSticky.Resolve(ctx, TKAutoRouteInput{
		UserID:         1,
		APIKeyID:       845,
		SessionKey:     "pi-sess-parity",
		RequestedModel: TKAutoRouteModelCode,
		Body:           buildHarnessBody(TKAutoRouteModelCode, "设计一个跨区域多活分布式 Raft 架构并做死锁根因分析"),
	})
	require.NoError(t, err)
	require.False(t, dFreshComplex.StickyHit, "single-turn OpenAI Chat [system, user] must not sticky-lock onto prior simple offload")
	require.Equal(t, "claude-opus-5-5", dFreshComplex.ResolvedModel)
}
